package handler

import (
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
)

func TestCID(t *testing.T) {
	// 算法一经发布不能再改：固定几个已知值，改了实现这里就会失败
	tests := []struct {
		platform danmaku.Platform
		sourceID int64
		want     int64
	}{
		{danmaku.PlatformBilibili, 1, 5639575707988448},
		{danmaku.PlatformBilibili, 1983745621937266688, 1881586332506557},
		{danmaku.PlatformNone, 1, 494350949496718},
		{danmaku.PlatformNone, 1983745621937266688, 6662812546087605},
	}
	for _, tt := range tests {
		if got := cid(tt.platform, tt.sourceID); got != tt.want {
			t.Errorf("cid(%q, %d) = %d, want %d", tt.platform, tt.sourceID, got, tt.want)
		}
	}

	// 弹弹play 的 cid 在 JavaScript 里按 number 读，不能超过 2^53−1；也不能为 0
	const maxSafeInteger = 1<<53 - 1
	for _, p := range []danmaku.Platform{danmaku.PlatformBilibili, danmaku.PlatformNone} {
		for id := range int64(10000) {
			for _, sourceID := range []int64{id + 1, 1<<62 + id} {
				if got := cid(p, sourceID); got <= 0 || got > maxSafeInteger {
					t.Fatalf("cid(%q, %d) = %d, want 1～2^53−1", p, sourceID, got)
				}
			}
		}
	}
}
