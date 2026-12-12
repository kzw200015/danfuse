package chconvert_test

import (
	"sync"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
)

func TestParseQuery(t *testing.T) {
	tests := []struct {
		raw    string
		want   chconvert.Mode
		wantOK bool
	}{
		{"0", chconvert.ModeNone, true},
		{"1", chconvert.ModeSimplified, true},
		{"2", chconvert.ModeTraditional, true},
		{"", chconvert.ModeNone, false},
		{"3", chconvert.ModeNone, false},
		{"-1", chconvert.ModeNone, false},
		{"abc", chconvert.ModeNone, false},
		{" 1 ", chconvert.ModeNone, false},
	}
	for _, tt := range tests {
		got, ok := chconvert.ParseQuery(tt.raw)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("ParseQuery(%q) = (%v, %v), want (%v, %v)", tt.raw, got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestConvertCharacterOnlyAndConcurrentSafe(t *testing.T) {
	// t2s 只转字形，不做地区词汇替换（例如「滑鼠」「影片」保留原词只转字形）
	if got := chconvert.Convert(chconvert.ModeNone, "動畫瘋影片"); got != "動畫瘋影片" {
		t.Errorf("ModeNone = %q, want unchanged", got)
	}
	if got := chconvert.Convert(chconvert.ModeSimplified, "動畫瘋與滑鼠影片"); got != "动画疯与滑鼠影片" {
		t.Errorf("ModeSimplified = %q, want 动画疯与滑鼠影片", got)
	}
	if got := chconvert.Convert(chconvert.ModeTraditional, "动画疯与视频鼠标"); got != "動畫瘋與視頻鼠標" {
		t.Errorf("ModeTraditional = %q, want 動畫瘋與視頻鼠標", got)
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 20 {
				if got := chconvert.Convert(chconvert.ModeSimplified, "感謝動畫瘋"); got != "感谢动画疯" {
					t.Errorf("concurrent t2s = %q", got)
				}
				if got := chconvert.Convert(chconvert.ModeTraditional, "感谢动画疯"); got != "感謝動畫瘋" {
					t.Errorf("concurrent s2t = %q", got)
				}
			}
		})
	}
	wg.Wait()
}
