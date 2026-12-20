package bahamut

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

var (
	live   = flag.Bool("live", false, "请求真实的动画疯接口进行验证")
	update = flag.Bool("update", false, "配合 -live 使用：清空并重新录制 testdata/ 脱敏样本")
)

// TestLive 请求真实动画疯公开中性番剧验证接口契约；加 -update 时脱敏后写入 testdata/。
// 样本说明：
//   - videoSn=36632 (animeSn=113448)：《吉伊卡哇 第一、二季》（连载中，单分组）
//   - videoSn=35384 (animeSn=113360)：《某大叔的 VRMMO 活動記》（已完结，单分组）
//   - videoSn=29686 (animeSn=112904)：《烏龍派出所》（多分组："0" 本篇、"3" 中文配音）
//   - videoSn=999999999：不存在的视频（验证 NotFound 错误结构）
//   - search kw="葬送的芙莉蓮"：搜索样本（验证简体转繁与多季返回结构）
func TestLive(t *testing.T) {
	if !*live {
		t.Skip("pass -live to run against real Bahamut API")
	}

	cfg := config.Defaults().Sources.Bahamut
	a := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if *update {
		if err := os.RemoveAll("testdata"); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
	}

	record := func(name, path string, expectError bool, sanitize func([]byte) ([]byte, error)) {
		t.Helper()
		raw, err := a.client.get(t.Context(), apiBaseURL+path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		var env struct {
			Error *apiError `json:"error"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatalf("GET %s returned non-JSON: %v", path, err)
		}
		if !expectError && env.Error != nil {
			t.Fatalf("GET %s returned API error %d %q; refusing to record", path, env.Error.Code, env.Error.Message)
		}
		if expectError && (env.Error == nil || !isNotFoundMessage(env.Error.Message)) {
			t.Fatalf("GET %s did not return expected NotFound error: %s", path, raw)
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
	}

	record("video-36632.json", "/anime/v1/video.php?videoSn=36632", false, sanitizeVideoFixture)
	record("anime-113448.json", "/anime/v1/video.php?animeSn=113448", false, sanitizeVideoFixture)
	record("danmu-36632.json", "/anime/v1/danmu.php?videoSn=36632&geo=TW%2CHK", false, sanitizeDanmuFixture)
	record("video-35384.json", "/anime/v1/video.php?videoSn=35384", false, sanitizeVideoFixture)
	record("anime-113360.json", "/anime/v1/video.php?animeSn=113360", false, sanitizeVideoFixture)
	record("video-29686.json", "/anime/v1/video.php?videoSn=29686", false, sanitizeVideoFixture)
	record("anime-112904.json", "/anime/v1/video.php?animeSn=112904", false, sanitizeVideoFixture)
	record("video-not-found.json", "/anime/v1/video.php?videoSn=999999999", true, nil)
	record("search-frieren.json", "/anime/v1/search.php?kw="+url.QueryEscape("葬送的芙莉蓮"), false, sanitizeSearchFixture)

	// 端到端通过公开接口校验真实数据可完整解析
	fetched, err := a.Fetch(t.Context(), ref{VideoSN: 36632}.encode())
	if err != nil {
		t.Fatalf("Fetch(36632): %v", err)
	}
	if fetched.Title == "" || len(fetched.Danmaku) == 0 || fetched.Duration != nil {
		t.Errorf("Fetch(36632) = {Title:%q Duration:%v len:%d}", fetched.Title, fetched.Duration, len(fetched.Danmaku))
	}

	cands, err := a.ParseCollectionLink(t.Context(), "https://ani.gamer.com.tw/animeVideo.php?sn=29686")
	if err != nil {
		t.Fatalf("ParseCollectionLink(29686): %v", err)
	}
	if len(cands) < 2 {
		t.Errorf("len(cands) = %d, want >= 2", len(cands))
	}

	// 验证简体自动转繁搜索、按作品展开合集/分集与目标还原
	works, err := a.SearchWorks(t.Context(), "葬送的芙莉莲")
	if err != nil {
		t.Fatalf("SearchWorks(葬送的芙莉莲): %v", err)
	}
	if len(works) == 0 {
		t.Fatal("SearchWorks(葬送的芙莉莲) returned empty")
	}
	workCands, err := a.ResolveCollectionByWork(t.Context(), works[0].WorkID)
	if err != nil {
		t.Fatalf("ResolveCollectionByWork(%s): %v", works[0].WorkID, err)
	}
	if len(workCands) == 0 || workCands[0].Collection == nil || len(workCands[0].Collection.Items) == 0 {
		t.Fatalf("ResolveCollectionByWork(%s) = %+v", works[0].WorkID, workCands)
	}
	eps, err := a.ListWorkEpisodes(t.Context(), works[0].WorkID)
	if err != nil {
		t.Fatalf("ListWorkEpisodes(%s): %v", works[0].WorkID, err)
	}
	if len(eps) == 0 {
		t.Fatalf("ListWorkEpisodes(%s) returned empty", works[0].WorkID)
	}
	resolvedRef, err := a.ResolveTarget(eps[0].Target)
	if err != nil {
		t.Fatalf("ResolveTarget(%q): %v", eps[0].Target, err)
	}
	if got, want := source.CanonicalRef(resolvedRef), source.CanonicalRef(workCands[0].Collection.Items[0].Ref); got != want {
		t.Errorf("CanonicalRef = %s, want %s", got, want)
	}
}

func sanitizeSearchFixture(raw []byte) ([]byte, error) {
	var env struct {
		Data searchResponse `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	if len(env.Data.AnimeList) > 5 {
		env.Data.AnimeList = env.Data.AnimeList[:5]
	}
	return json.MarshalIndent(env, "", "  ")
}

// sanitizeVideoFixture 精简封面地址并每组最多保留 5 集（确保包含当前 videoSn），保留原始集号 JSON 类型。
func sanitizeVideoFixture(raw []byte) ([]byte, error) {
	type rawEp struct {
		Episode json.RawMessage `json:"episode"`
		VideoSN int64           `json:"videoSn"`
	}
	var env struct {
		Data struct {
			Video struct {
				VideoSN int64  `json:"videoSn"`
				AnimeSN int64  `json:"animeSn"`
				Type    int    `json:"type"`
				Title   string `json:"title"`
			} `json:"video"`
			Anime struct {
				AnimeSN   int64              `json:"animeSn"`
				Title     string             `json:"title"`
				SeasonEnd string             `json:"seasonEnd"`
				Episodes  map[string][]rawEp `json:"episodes"`
			} `json:"anime"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	for k, eps := range env.Data.Anime.Episodes {
		if len(eps) <= 5 {
			continue
		}
		trimmed := append([]rawEp(nil), eps[:4]...)
		found := false
		for _, ep := range trimmed {
			if ep.VideoSN == env.Data.Video.VideoSN {
				found = true
				break
			}
		}
		if !found {
			for _, ep := range eps[4:] {
				if ep.VideoSN == env.Data.Video.VideoSN {
					trimmed = append(trimmed, ep)
					found = true
					break
				}
			}
		}
		if !found {
			trimmed = append(trimmed, eps[4])
		}
		env.Data.Anime.Episodes[k] = trimmed
	}
	return json.MarshalIndent(env, "", "  ")
}

// sanitizeDanmuFixture 去掉 userid，将真实弹幕正文替换为脱敏占位文本（彈幕1、彈幕2……），保留前 20 条样本。
func sanitizeDanmuFixture(raw []byte) ([]byte, error) {
	var env struct {
		Data struct {
			Danmu []rawDanmu `json:"danmu"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	if len(env.Data.Danmu) > 20 {
		env.Data.Danmu = env.Data.Danmu[:20]
	}
	for i := range env.Data.Danmu {
		env.Data.Danmu[i].Text = fmt.Sprintf("彈幕%d", i+1)
	}
	return json.MarshalIndent(env, "", "  ")
}
