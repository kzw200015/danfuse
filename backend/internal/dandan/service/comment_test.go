package service_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// TestCommentsMultiPlatformInSingleBinding 单个绑定内可混有多平台与非整数 source_id 弹幕，Comments 按屏蔽词过滤并合并返回 []danmaku.Danmaku。
func TestCommentsMultiPlatformInSingleBinding(t *testing.T) {
	t.Parallel()
	env := testenv.New(t)
	testenv.SeedEpisodes(t, env.Pool)

	_, err := env.Pool.Exec(t.Context(), `
		INSERT INTO bindings (episode_id, kind, title, offset_ms, danmaku_count) VALUES
			(1, 'remote', '多平台聚合', 1000, 4);
		INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, duration, status, last_fetched_at, fetch_attempted_at) VALUES
			(1, 1, 'remote', 'multi', '{"id": 1}', 1420, 'active', now(), now());
		INSERT INTO danmaku (binding_id, platform, source_id, time_ms, mode, color, text) VALUES
			(1, 'bilibili', '101', 1000, 1, 16777215, 'B站弹幕'),
			(1, '', 'fp:abc-1', 1000, 4, 0, '无平台指纹'),
			(1, 'other', 'ext_弹幕', 2000, 5, 255, '其他平台'),
			(1, 'bilibili', '102', 3000, 1, 0, '包含屏蔽词');`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.BlockedWords.Create(t.Context(), danmaku.BlockedWord{Kind: danmaku.BlockedKeyword, Pattern: "屏蔽词"}); err != nil {
		t.Fatal(err)
	}

	got, err := env.Dandan.Comments(t.Context(), 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []danmaku.Danmaku{
		{Platform: danmaku.PlatformNone, SourceID: "fp:abc-1", TimeMs: 2000, Mode: danmaku.ModeBottom, Color: 0, Text: "无平台指纹"},
		{Platform: danmaku.PlatformBilibili, SourceID: "101", TimeMs: 2000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "B站弹幕"},
		{Platform: "other", SourceID: "ext_弹幕", TimeMs: 3000, Mode: danmaku.ModeTop, Color: 0xFF, Text: "其他平台"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Comments() (-want +got):\n%s", diff)
	}

	empty, err := env.Dandan.Comments(t.Context(), 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Errorf("未绑定的集 Comments() = %+v, want empty", empty)
	}
}
