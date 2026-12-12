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

func TestPolicyResolve(t *testing.T) {
	m0 := chconvert.ModeNone
	m1 := chconvert.ModeSimplified
	m2 := chconvert.ModeTraditional

	tests := []struct {
		name      string
		policy    chconvert.Policy
		requested *chconvert.Mode
		want      chconvert.Mode
	}{
		{"follow + 未传", chconvert.PolicyFollow, nil, chconvert.ModeNone},
		{"follow + 0", chconvert.PolicyFollow, &m0, chconvert.ModeNone},
		{"follow + 1", chconvert.PolicyFollow, &m1, chconvert.ModeSimplified},
		{"follow + 2", chconvert.PolicyFollow, &m2, chconvert.ModeTraditional},
		{"强制不转换覆盖 1", chconvert.PolicyNone, &m1, chconvert.ModeNone},
		{"强制不转换覆盖 2", chconvert.PolicyNone, &m2, chconvert.ModeNone},
		{"强制转简体覆盖未传", chconvert.PolicySimplified, nil, chconvert.ModeSimplified},
		{"强制转简体覆盖 0", chconvert.PolicySimplified, &m0, chconvert.ModeSimplified},
		{"强制转简体覆盖 2", chconvert.PolicySimplified, &m2, chconvert.ModeSimplified},
		{"强制转繁体覆盖 0", chconvert.PolicyTraditional, &m0, chconvert.ModeTraditional},
		{"强制转繁体覆盖 1", chconvert.PolicyTraditional, &m1, chconvert.ModeTraditional},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.policy.Resolve(tt.requested); got != tt.want {
				t.Errorf("%s.Resolve(%v) = %v, want %v", tt.policy, tt.requested, got, tt.want)
			}
		})
	}
}

func TestConvertCharacterOnlyAndConcurrentSafe(t *testing.T) {
	// t2s 只转字形，不做地区词汇替换（例如「滑鼠」「影片」保留原词只转字形）
	if got := chconvert.Convert(chconvert.ModeNone, "動畫瘋影片"); got != "動畫瘋影片" {
		t.Errorf("ModeNone = %q, want unchanged", got)
	}
	if got := chconvert.Convert(chconvert.ModeSimplified, "動畫瘋與滑鼠影片簽到"); got != "动画疯与滑鼠影片签到" {
		t.Errorf("ModeSimplified = %q, want 动画疯与滑鼠影片签到", got)
	}
	if got := chconvert.Convert(chconvert.ModeTraditional, "动画疯与视频鼠标 签到"); got != "動畫瘋與視頻鼠標 簽到" {
		t.Errorf("ModeTraditional = %q, want 動畫瘋與視頻鼠標 簽到", got)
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
