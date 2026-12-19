package catalog_test

import (
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/catalog"
)

func TestNormalizeSearchText(t *testing.T) {
	tests := []struct {
		in          string
		wantWords   string
		wantCompact string
		wantCJK     bool
	}{
		{"", "", "", false},
		{"！？・", "", "", false},
		{"Steins;Gate 0", "steins gate 0", "steinsgate0", false},
		{"ＯＶＥＲＬＯＲＤ２", "overlord 2", "overlord2", false},
		{"進擊的巨人", "进击的巨人", "进击的巨人", true},
		{"剣と桜の黒戦竜", "剑と樱の黑战龙", "剑と樱の黑战龙", true},
		{"オーバーロード2", "オーバーロード 2", "オーバーロード2", true},
		{"名侦探 柯南", "名侦探 柯南", "名侦探柯南", true},
	}
	for _, tt := range tests {
		got := catalog.NormalizeSearchText(tt.in)
		if got.Words != tt.wantWords || got.Compact != tt.wantCompact || got.HasCJK != tt.wantCJK {
			t.Errorf("NormalizeSearchText(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tt.in, got.Words, got.Compact, got.HasCJK, tt.wantWords, tt.wantCompact, tt.wantCJK)
		}
		if w := catalog.SearchTextWords(tt.in); w != tt.wantWords {
			t.Errorf("SearchTextWords(%q) = %q, want %q", tt.in, w, tt.wantWords)
		}
	}
}
