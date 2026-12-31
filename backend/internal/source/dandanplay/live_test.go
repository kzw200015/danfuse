package dandanplay

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/settings"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

var (
	live   = flag.Bool("live", false, "请求真实的弹弹play Open API 进行验证")
	update = flag.Bool("update", false, "配合 -live 使用：清空并重新录制 testdata/ 脱敏样本")
)

// TestLive 请求真实弹弹play Open API 验证签名鉴权、搜索、Bangumi 反查、合集拆分与弹幕拉取；
// 加 -update 时脱敏后写入 testdata/。运行前需通过环境变量提供凭据：
//
//	DANFUSE_SOURCES_DANDANPLAY_APP_ID=... DANFUSE_SOURCES_DANDANPLAY_APP_SECRET=... \
//	  go test -v ./internal/source/dandanplay -run TestLive -args -live -update
func TestLive(t *testing.T) {
	if !*live {
		t.Skip("pass -live to run against real dandanplay Open API")
	}
	appID := strings.TrimSpace(os.Getenv("DANFUSE_SOURCES_DANDANPLAY_APP_ID"))
	appSecret := strings.TrimSpace(os.Getenv("DANFUSE_SOURCES_DANDANPLAY_APP_SECRET"))
	if appID == "" || appSecret == "" {
		t.Skip("set DANFUSE_SOURCES_DANDANPLAY_APP_ID and DANFUSE_SOURCES_DANDANPLAY_APP_SECRET to run -live")
	}

	cfg := settings.Defaults().Sources.Dandanplay
	cfg.AppID = appID
	cfg.AppSecret = appSecret
	a := New(cfg, slog.New(slog.DiscardHandler))

	if *update {
		if err := os.RemoveAll("testdata"); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
	}

	record := func(name, apiPath string, query url.Values, sanitize func([]byte) ([]byte, error)) []byte {
		t.Helper()
		raw, err := a.client.get(t.Context(), apiPath, query)
		if err != nil {
			t.Fatalf("GET %s: %v", apiPath, err)
		}
		out := raw
		if sanitize != nil {
			out, err = sanitize(raw)
			if err != nil {
				t.Fatalf("sanitize %s: %v", name, err)
			}
		}
		if *update {
			if err := os.WriteFile(filepath.Join("testdata", name), out, 0o644); err != nil {
				t.Fatalf("write %s: %v", name, err)
			}
		}
		return raw
	}

	// 1. 凭据检测
	status, err := a.CheckAuth(t.Context())
	if err != nil {
		t.Fatalf("CheckAuth: %v", err)
	}
	if status == nil || !status.Configured || status.Health != source.AuthHealthValid {
		t.Fatalf("CheckAuth status = %+v, want configured + valid", status)
	}
	record("adv-config.json", "/api/v2/search/adv/config", nil, sanitizeAdvConfigFixture)

	// 2. 搜索《葬送的芙莉莲》
	record("search-frieren.json", "/api/v2/search/anime", url.Values{"keyword": {"葬送的芙莉莲"}}, sanitizeSearchFixture)
	works, err := a.SearchWorks(t.Context(), "葬送的芙莉莲")
	if err != nil {
		t.Fatalf("SearchWorks: %v", err)
	}
	if len(works) == 0 {
		t.Fatal("SearchWorks returned empty")
	}

	// 3. 按 Bangumi Subject ID=400602（葬送的芙莉莲）反查作品并确定真实 animeId / episodeId
	bgmtvRaw := record("bangumi-bgmtv-400602.json", "/api/v2/bangumi/bgmtv/400602", nil, sanitizeBangumiFixture)
	var bgmtvResp bangumiResponse
	if err := json.Unmarshal(bgmtvRaw, &bgmtvResp); err != nil || bgmtvResp.Bangumi == nil {
		t.Fatalf("decode bgmtv response failed: err=%v resp=%+v", err, bgmtvResp)
	}
	animeID := bgmtvResp.Bangumi.AnimeID
	mainEps, _ := classifyEpisodes(bgmtvResp.Bangumi.Episodes)
	if len(mainEps) == 0 {
		t.Fatalf("bgmtv 400602 has no MAIN episodes")
	}
	firstEpisodeID := mainEps[0].ep.EpisodeID

	// 4. 录制按 animeId 查询的作品详情与首集弹幕
	record(
		fmt.Sprintf("bangumi-%d.json", animeID),
		fmt.Sprintf("/api/v2/bangumi/%d", animeID),
		nil,
		sanitizeBangumiFixture,
	)
	record(
		fmt.Sprintf("comment-%d.json", firstEpisodeID),
		fmt.Sprintf("/api/v2/comment/%d", firstEpisodeID),
		url.Values{"chConvert": {"0"}, "withRelated": {"true"}},
		sanitizeCommentFixture,
	)
	record("bangumi-not-found.json", "/api/v2/bangumi/999999999", nil, sanitizeNotFoundFixture)

	// 5. 端到端验证公开接口契约
	cands, err := a.ParseCollectionLink(t.Context(), "https://bgm.tv/subject/400602")
	if err != nil {
		t.Fatalf("ParseCollectionLink(400602): %v", err)
	}
	if len(cands) == 0 || cands[0].Kind != collectionTypeMain {
		t.Errorf("cands = %+v, want MAIN first", cands)
	}

	fetched, err := a.Fetch(t.Context(), ref{AnimeID: animeID, EpisodeID: firstEpisodeID}.encode())
	if err != nil {
		t.Fatalf("Fetch(%d/%d): %v", animeID, firstEpisodeID, err)
	}
	if fetched.Title == "" || fetched.Duration != nil || len(fetched.Danmaku) == 0 {
		t.Errorf("Fetch = {Title:%q Duration:%v len:%d}", fetched.Title, fetched.Duration, len(fetched.Danmaku))
	}

	if _, err := a.Fetch(t.Context(), ref{AnimeID: 999999999, EpisodeID: 9999999990001}.encode()); !isNotFound(err) {
		t.Errorf("Fetch(999999999) err = %v, want NotFound", err)
	}
	if _, err := a.ParseCollectionLink(t.Context(), "https://bgm.tv/subject/999999999"); !isNotFound(err) {
		t.Errorf("ParseCollectionLink(999999999) err = %v, want NotFound", err)
	}

	t.Logf("verified live dandanplay: animeId=%d episodeId=%d works=%d danmaku=%d", animeID, firstEpisodeID, len(works), len(fetched.Danmaku))
}

func isNotFound(err error) bool {
	srcErr, ok := errors.AsType[*source.Error](err)
	return ok && srcErr.Kind == source.NotFound
}

func sanitizeAdvConfigFixture(raw []byte) ([]byte, error) {
	var env apiEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	return json.MarshalIndent(env, "", "  ")
}

func sanitizeSearchFixture(raw []byte) ([]byte, error) {
	var resp searchAnimeResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	if len(resp.Animes) > 5 {
		resp.Animes = resp.Animes[:5]
	}
	return json.MarshalIndent(resp, "", "  ")
}

func sanitizeBangumiFixture(raw []byte) ([]byte, error) {
	var resp bangumiResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	if resp.Bangumi != nil {
		var mainCount, specialCount, otherCount int
		trimmed := make([]bangumiEpisode, 0, 10)
		for _, ep := range resp.Bangumi.Episodes {
			group, _, _, keep := classifyEpisodeNumber(ep.EpisodeNumber)
			switch {
			case !keep:
				if otherCount >= 2 {
					continue
				}
				otherCount++
			case group == collectionTypeMain:
				if mainCount >= 4 {
					continue
				}
				mainCount++
			case group == collectionTypeSpecial:
				if specialCount >= 4 {
					continue
				}
				specialCount++
			}
			trimmed = append(trimmed, ep)
		}
		resp.Bangumi.Episodes = trimmed
	}
	return json.MarshalIndent(resp, "", "  ")
}

func sanitizeNotFoundFixture(raw []byte) ([]byte, error) {
	var resp bangumiResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return json.MarshalIndent(resp, "", "  ")
}

// sanitizeCommentFixture 保留前 20 条弹幕，抹去用户段并替换正文为占位文本。
func sanitizeCommentFixture(raw []byte) ([]byte, error) {
	var resp struct {
		Count    int `json:"count"`
		Comments []struct {
			CID int64  `json:"cid"`
			P   string `json:"p"`
			M   string `json:"m"`
		} `json:"comments"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	if len(resp.Comments) > 20 {
		resp.Comments = resp.Comments[:20]
	}
	resp.Count = len(resp.Comments)
	for i := range resp.Comments {
		parts := strings.Split(resp.Comments[i].P, ",")
		if len(parts) >= 3 {
			resp.Comments[i].P = strings.Join(parts[:3], ",") + ",anon"
		}
		resp.Comments[i].M = fmt.Sprintf("弹幕%d", i+1)
	}
	return json.MarshalIndent(resp, "", "  ")
}
