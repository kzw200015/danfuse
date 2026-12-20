package animeko

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

var (
	live   = flag.Bool("live", false, "请求真实的 Animeko 接口进行验证")
	update = flag.Bool("update", false, "配合 -live 使用：清空并重新录制 testdata/ 脱敏样本")
)

// TestLive 请求真实 Animeko 公开中性番剧验证接口契约；加 -update 时脱敏后写入 testdata/。
// 样本说明：
//   - subjectId=400602：《葬送的芙莉莲》（同时含 MAIN、SPECIAL、OP、ED）
//   - episodeId=1227087：第 1 话（MAIN，含 Animeko 自有弹幕与 color=-1，duration="00:26:00"）
//   - episodeId=1555467：特别篇（SPECIAL，duration="30:00"）
//   - subjectId=118335：《进击的巨人 第二季》（续季：ep 从 1 起算而 sort 从 26 起算，仅 MAIN）
//   - episodeId=999999999 / subjectId=999999999：验证真实 404 归类为 NotFound
func TestLive(t *testing.T) {
	if !*live {
		t.Skip("pass -live to run against real Animeko API")
	}

	cfg := config.Defaults().Sources.Animeko
	a := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if *update {
		if err := os.RemoveAll("testdata"); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
	}

	record := func(name, path string, sanitize func([]byte) ([]byte, error)) {
		t.Helper()
		raw, err := a.client.get(t.Context(), a.client.baseURL+path, true)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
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

	record("subject-400602.json", "/v2/subjects/400602", sanitizeSubjectFixture)
	record("episode-1227087.json", "/v2/episodes/1227087", sanitizeEpisodeFixture)
	record("episode-1555467.json", "/v2/episodes/1555467", sanitizeEpisodeFixture)
	record("danmaku-1227087.json", "/v2/danmaku/episodes/1227087/ani", sanitizeDanmakuFixture)
	record("subject-118335.json", "/v2/subjects/118335", sanitizeSubjectFixture)

	// 校验真实 404 归类为 NotFound（不落盘错误响应）
	if _, err := a.Fetch(t.Context(), ref{EpisodeID: 999999999}.encode()); !isNotFound(err) {
		t.Errorf("Fetch(999999999) err = %v, want NotFound", err)
	}
	if _, err := a.ParseCollectionLink(t.Context(), "https://bgm.tv/subject/999999999"); !isNotFound(err) {
		t.Errorf("ParseCollectionLink(999999999) err = %v, want NotFound", err)
	}

	// 端到端通过公开接口校验真实数据可完整解析
	fetched, err := a.Fetch(t.Context(), ref{EpisodeID: 1227087}.encode())
	if err != nil {
		t.Fatalf("Fetch(1227087): %v", err)
	}
	if fetched.Title == "" || len(fetched.Danmaku) == 0 || fetched.Duration == nil || *fetched.Duration <= 0 {
		t.Errorf("Fetch(1227087) = {Title:%q Duration:%v len:%d}", fetched.Title, fetched.Duration, len(fetched.Danmaku))
	}

	cands, err := a.ParseCollectionLink(t.Context(), "https://bgm.tv/ep/1555467")
	if err != nil {
		t.Fatalf("ParseCollectionLink(1555467): %v", err)
	}
	if len(cands) != 2 || cands[0].Kind != collectionTypeSpecial || cands[1].Kind != collectionTypeMain {
		t.Errorf("cands = %+v, want [SPECIAL, MAIN]", cands)
	}
}

func isNotFound(err error) bool {
	srcErr, ok := errors.AsType[*source.Error](err)
	return ok && srcErr.Kind == source.NotFound
}

// sanitizeEpisodeFixture 仅保留适配器消费的元数据字段，去掉简介与图片地址。
func sanitizeEpisodeFixture(raw []byte) ([]byte, error) {
	var ep episodeRecord
	if err := json.Unmarshal(raw, &ep); err != nil {
		return nil, err
	}
	return json.MarshalIndent(ep, "", "  ")
}

// sanitizeSubjectFixture 仅保留作品标识、名称与精简后的分集列表（每种 type 最多保留 4 条）。
func sanitizeSubjectFixture(raw []byte) ([]byte, error) {
	var sub subjectResponse
	if err := json.Unmarshal(raw, &sub); err != nil {
		return nil, err
	}
	counts := make(map[string]int)
	trimmed := make([]episodeRecord, 0, len(sub.Episodes))
	for _, ep := range sub.Episodes {
		if counts[ep.Type] >= 4 {
			continue
		}
		counts[ep.Type]++
		trimmed = append(trimmed, ep)
	}
	sub.Episodes = trimmed
	return json.MarshalIndent(sub, "", "  ")
}

// sanitizeDanmakuFixture 去掉 senderId 与 origin，将真实弹幕正文替换为脱敏占位文本，保留前 20 条样本。
func sanitizeDanmakuFixture(raw []byte) ([]byte, error) {
	var resp danmakuResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	if len(resp.Items) > 20 {
		resp.Items = resp.Items[:20]
	}
	for i := range resp.Items {
		resp.Items[i].Text = fmt.Sprintf("弹幕%d", i+1)
	}
	return json.MarshalIndent(resp, "", "  ")
}
