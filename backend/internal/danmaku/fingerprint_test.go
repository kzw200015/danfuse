package danmaku

import (
	"strings"
	"testing"
)

func TestFingerprint(t *testing.T) {
	t.Run("带 fp: 前缀且确定性", func(t *testing.T) {
		got1 := Fingerprint(1500, ModeScroll, 0xFFFFFF, "弹幕", 0)
		got2 := Fingerprint(1500, ModeScroll, 0xFFFFFF, "弹幕", 0)
		if got1 != got2 {
			t.Fatalf("Fingerprint() not deterministic: %q != %q", got1, got2)
		}
		if !strings.HasPrefix(got1, "fp:") || len(got1) != 3+64 {
			t.Fatalf("Fingerprint() = %q, want fp: + 64 hex chars", got1)
		}
	})

	t.Run("各字段（含 seq、text 边界与 NUL 字符）均不发生碰撞", func(t *testing.T) {
		cases := []string{
			Fingerprint(1500, ModeScroll, 0xFFFFFF, "abc", 0),
			Fingerprint(1500, ModeScroll, 0xFFFFFF, "abc", 1),
			Fingerprint(1501, ModeScroll, 0xFFFFFF, "abc", 0),
			Fingerprint(1500, ModeTop, 0xFFFFFF, "abc", 0),
			Fingerprint(1500, ModeScroll, 0x123456, "abc", 0),
			Fingerprint(1500, ModeScroll, 0xFFFFFF, "abc\x00", 0),
			Fingerprint(1500, ModeScroll, 0xFFFFFF, "abc\x00\x00\x00\x00\x00\x00\x00\x00", 0),
			Fingerprint(1500, ModeScroll, 0xFFFFFF, "", 0),
			Fingerprint(-1, ModeScroll, 0, "neg", 0),
		}
		seen := make(map[string]int, len(cases))
		for i, fp := range cases {
			if prev, dup := seen[fp]; dup {
				t.Fatalf("collision between case %d and %d: %q", prev, i, fp)
			}
			seen[fp] = i
		}
	})
}

func TestFingerprinter(t *testing.T) {
	var f1 Fingerprinter
	a0 := f1.Next(1000, ModeScroll, 0xFFFFFF, "草")
	a1 := f1.Next(1000, ModeScroll, 0xFFFFFF, "草")
	b0 := f1.Next(2000, ModeScroll, 0xFFFFFF, "其他")

	if a0 == a1 {
		t.Fatalf("same-position duplicate got identical fingerprint %q", a0)
	}
	if a0 != Fingerprint(1000, ModeScroll, 0xFFFFFF, "草", 0) {
		t.Errorf("first occurrence = %q, want seq 0", a0)
	}
	if a1 != Fingerprint(1000, ModeScroll, 0xFFFFFF, "草", 1) {
		t.Errorf("second occurrence = %q, want seq 1", a1)
	}

	// 前面插入无关弹幕不影响同一 (timeMs, mode, color, text) 的序号与指纹（不依赖行号）
	var f2 Fingerprinter
	_ = f2.Next(500, ModeBottom, 0, "无关")
	_ = f2.Next(2000, ModeScroll, 0xFFFFFF, "其他")
	if got := f2.Next(1000, ModeScroll, 0xFFFFFF, "草"); got != a0 {
		t.Errorf("with preceding unrelated danmaku: got %q, want %q", got, a0)
	}
	if got := f2.Next(1000, ModeScroll, 0xFFFFFF, "草"); got != a1 {
		t.Errorf("second with preceding unrelated danmaku: got %q, want %q", got, a1)
	}
	if b0 != Fingerprint(2000, ModeScroll, 0xFFFFFF, "其他", 0) {
		t.Errorf("other danmaku = %q, want seq 0", b0)
	}
}
