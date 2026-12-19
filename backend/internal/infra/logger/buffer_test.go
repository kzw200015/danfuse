package logger

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

type sampleValuer struct{ label string }

var _ slog.LogValuer = sampleValuer{}

func (v sampleValuer) LogValue() slog.Value {
	return slog.GroupValue(slog.String("resolved", v.label))
}

type ptrErr struct{ msg string }

var _ error = (*ptrErr)(nil)

func (e *ptrErr) Error() string { return e.msg }

func TestBufferRingAndClear(t *testing.T) {
	t.Parallel()

	buf := NewBuffer(3, slog.LevelInfo)
	log := slog.New(NewContextHandler(buf.Handler()))

	// 低于最低级别的 debug 日志不进入缓冲
	log.Debug("ignored debug")
	if snap := buf.Snapshot(); len(snap.Entries) != 0 || snap.Capacity != 3 || snap.Level != "info" || snap.Dropped != 0 {
		t.Fatalf("empty snapshot = %+v, want empty with capacity 3 and level info", snap)
	}

	// 半满状态（0 < count < capacity）按写入顺序返回，无淘汰
	log.Info("msg-1", "n", 1)
	log.Info("msg-2", "n", 2)
	if half := buf.Snapshot(); len(half.Entries) != 2 || half.Dropped != 0 || half.Entries[0].Message != "msg-1" || half.Entries[1].Message != "msg-2" {
		t.Fatalf("half snapshot = %+v, want [msg-1, msg-2] with dropped=0", half)
	}

	for i := 3; i <= 5; i++ {
		log.Info(fmt.Sprintf("msg-%d", i), "n", i)
	}

	snap := buf.Snapshot()
	if snap.Capacity != 3 || snap.Dropped != 2 {
		t.Fatalf("capacity=%d dropped=%d, want 3 and 2", snap.Capacity, snap.Dropped)
	}
	if len(snap.Entries) != 3 {
		t.Fatalf("len(entries) = %d, want 3", len(snap.Entries))
	}
	wantSeqs := []int64{3, 4, 5}
	wantMsgs := []string{"msg-3", "msg-4", "msg-5"}
	for i, e := range snap.Entries {
		if e.Seq != wantSeqs[i] || e.Message != wantMsgs[i] {
			t.Errorf("entry[%d] = (seq=%d, msg=%q), want (%d, %q)", i, e.Seq, e.Message, wantSeqs[i], wantMsgs[i])
		}
	}

	// 修改快照返回的 attrs 不应污染缓冲内部状态
	snap.Entries[0].Attrs[0].Value = "mutated"
	if got := buf.Snapshot().Entries[0].Attrs[0].Value; got != "3" {
		t.Errorf("buffer attrs mutated via snapshot: got %q, want 3", got)
	}

	// Clear 清空条目并归零 dropped，但 seq 继续单调递增
	buf.Clear()
	if cleared := buf.Snapshot(); len(cleared.Entries) != 0 || cleared.Dropped != 0 {
		t.Fatalf("after Clear: %+v, want empty with dropped=0", cleared)
	}

	log.Warn("after clear")
	after := buf.Snapshot()
	if len(after.Entries) != 1 || after.Entries[0].Seq != 6 || after.Entries[0].Level != "warn" {
		t.Fatalf("after clear append = %+v, want seq=6 level=warn", after.Entries)
	}
	if after.Entries[0].Attrs == nil {
		t.Error("empty entry.Attrs should be non-nil slice so JSON encodes []")
	}

	// capacity=1 边界：每次写入覆盖唯一槽位并递增 seq 与 dropped
	single := NewBuffer(1, slog.LevelInfo)
	slog.New(single.Handler()).Info("one")
	slog.New(single.Handler()).Info("two")
	if s := single.Snapshot(); len(s.Entries) != 1 || s.Dropped != 1 || s.Entries[0].Seq != 2 || s.Entries[0].Message != "two" {
		t.Fatalf("capacity=1 snapshot = %+v, want seq=2 msg=two dropped=1", s)
	}
}

func TestBufferFormattingGroupsAndContextAttrs(t *testing.T) {
	t.Parallel()

	buf := NewBuffer(10, slog.LevelDebug)
	base := slog.New(NewContextHandler(buf.Handler()))
	grouped := base.With("component", "sync").WithGroup("http").With("method", "GET")

	ctx := WithAttrs(context.Background(), slog.String("request_id", "req-42"))
	when := time.Date(2026, 12, 20, 8, 30, 0, 0, time.FixedZone("CST", 8*3600))
	grouped.ErrorContext(ctx, "request failed",
		"error", errors.New("connection refused"),
		"latency", 1500*time.Millisecond,
		"at", when,
		"val", sampleValuer{label: "ok"},
		slog.Group("nested", slog.Int("code", 502), slog.Bool("retry", true)),
		slog.Group("", slog.String("inline", "yes")),
		slog.Group("empty"),
		slog.Attr{},
	)

	snap := buf.Snapshot()
	if len(snap.Entries) != 1 {
		t.Fatalf("len(entries) = %d, want 1", len(snap.Entries))
	}
	e := snap.Entries[0]
	if e.Level != "error" || e.Message != "request failed" {
		t.Fatalf("entry header = (%q, %q), want (error, request failed)", e.Level, e.Message)
	}
	if e.Time.Location() != time.UTC {
		t.Errorf("entry.Time location = %v, want UTC", e.Time.Location())
	}

	wantAttrs := []Attr{
		{Key: "component", Value: "sync"},
		{Key: "http.method", Value: "GET"},
		{Key: "http.error", Value: "connection refused"},
		{Key: "http.latency", Value: "1.5s"},
		{Key: "http.at", Value: "2026-12-20T00:30:00Z"},
		{Key: "http.val.resolved", Value: "ok"},
		{Key: "http.nested.code", Value: "502"},
		{Key: "http.nested.retry", Value: "true"},
		{Key: "http.inline", Value: "yes"},
		{Key: "http.request_id", Value: "req-42"},
	}
	if diff := cmp.Diff(wantAttrs, e.Attrs); diff != "" {
		t.Errorf("attrs (-want +got):\n%s", diff)
	}
}

func TestBufferTypedNilAttrsDoNotPanic(t *testing.T) {
	t.Parallel()

	buf := NewBuffer(4, slog.LevelInfo)
	log := slog.New(buf.Handler())

	var nilErr *ptrErr
	log.Info("typed nil", "err", nilErr, "plain_nil", nil)

	snap := buf.Snapshot()
	if len(snap.Entries) != 1 {
		t.Fatalf("len(entries) = %d, want 1", len(snap.Entries))
	}
	wantAttrs := []Attr{
		{Key: "err", Value: "<nil>"},
		{Key: "plain_nil", Value: "<nil>"},
	}
	if diff := cmp.Diff(wantAttrs, snap.Entries[0].Attrs); diff != "" {
		t.Errorf("attrs (-want +got):\n%s", diff)
	}
}

func TestBufferConcurrentAccess(t *testing.T) {
	t.Parallel()

	buf := NewBuffer(32, slog.LevelDebug)
	log := slog.New(NewContextHandler(buf.Handler()))

	var wg sync.WaitGroup
	for g := range 4 {
		wg.Go(func() {
			for i := range 50 {
				log.Info("concurrent", "g", g, "i", i)
				if i%10 == 0 {
					snap := buf.Snapshot()
					for j := 1; j < len(snap.Entries); j++ {
						if snap.Entries[j].Seq <= snap.Entries[j-1].Seq {
							t.Errorf("snapshot seq not strictly increasing: %d -> %d", snap.Entries[j-1].Seq, snap.Entries[j].Seq)
						}
					}
				}
			}
		})
	}
	wg.Go(func() {
		for range 5 {
			buf.Clear()
		}
	})
	wg.Wait()

	// 并发写入 + Clear 结束后，再补写一批验证环状态与 seq 连续性完好
	buf.Clear()
	for i := range 40 {
		log.Info("after-race", "i", i)
	}
	snap := buf.Snapshot()
	if len(snap.Entries) != 32 || snap.Dropped != 8 {
		t.Fatalf("len=%d dropped=%d, want 32 and 8", len(snap.Entries), snap.Dropped)
	}
	for i := 1; i < len(snap.Entries); i++ {
		if snap.Entries[i].Seq != snap.Entries[i-1].Seq+1 {
			t.Fatalf("seq not contiguous at %d: %d -> %d", i, snap.Entries[i-1].Seq, snap.Entries[i].Seq)
		}
	}
}
