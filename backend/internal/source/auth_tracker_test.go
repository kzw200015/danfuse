package source

import (
	"testing"
	"time"
)

func TestAuthTracker(t *testing.T) {
	t.Parallel()

	var tracker AuthTracker

	if st := tracker.Status(false, "未配置"); st.Configured || st.Detail != "未配置" || st.Health != "" || st.CheckedAt != nil {
		t.Fatalf("unconfigured status = %+v", st)
	}
	if st := tracker.Status(true, "未配置"); !st.Configured || st.Health != "" || st.CheckedAt != nil {
		t.Fatalf("initial configured status = %+v", st)
	}

	s1 := tracker.NextSeq()
	s2 := tracker.NextSeq()
	if s2 <= s1 {
		t.Fatalf("NextSeq not monotonic: s1=%d s2=%d", s1, s2)
	}

	// 新序号写入生效
	got := tracker.Update(s2, AuthHealthValid, "有效")
	if got.Health != AuthHealthValid || got.Detail != "有效" || got.CheckedAt == nil {
		t.Fatalf("Update(s2) = %+v", got)
	}

	// 乱序旧序号不得覆盖新状态
	stale := tracker.Update(s1, AuthHealthInvalid, "旧失败")
	if stale.Health != AuthHealthValid || stale.Detail != "有效" {
		t.Fatalf("stale Update(s1) overwrote state: %+v", stale)
	}

	// 返回的 CheckedAt 必须是副本，外部修改不影响内部状态
	orig := *got.CheckedAt
	*got.CheckedAt = time.Time{}
	cur := tracker.Status(true, "")
	if cur.CheckedAt == nil || !cur.CheckedAt.Equal(orig) {
		t.Fatalf("CheckedAt mutated via returned pointer: got %v, want %v", cur.CheckedAt, orig)
	}
}
