package danmaku_test

import (
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
)

func TestCleanText(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"保留普通中文与空白", "吉伊卡哇\t\n\r!", "吉伊卡哇\t\n\r!"},
		{"去掉非法 UTF-8 与 NUL", "abc\xff\x00def", "abcdef"},
		{"去掉 XML 1.0 不允许的控制字符与非字符", "a\x01\x08\x0b\x0c\x0e\x1f\ufffe\uffffb", "ab"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := danmaku.CleanText(tt.in); got != tt.want {
				t.Errorf("CleanText(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
