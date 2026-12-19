package logger

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"
)

// emptyAttrs 供无字段日志共享的非 nil 空切片，保证 JSON 序列化稳定输出 [] 而非 null。
var emptyAttrs = []Attr{}

// Attr 单条日志中的一个结构化字段（保留写入顺序，嵌套分组按点号展开）。
type Attr struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Entry 内存日志缓冲中的一条结构化日志。
type Entry struct {
	Seq     int64     `json:"seq"`
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`
	Message string    `json:"message"`
	Attrs   []Attr    `json:"attrs"`
}

// Snapshot 某一时刻内存日志缓冲的只读快照，Entries 按时间从旧到新排列。
type Snapshot struct {
	Capacity int     `json:"capacity"`
	Level    string  `json:"level"`
	Dropped  int64   `json:"dropped"`
	Entries  []Entry `json:"entries"`
}

// Buffer 固定容量的线程安全环形内存日志缓冲；写满后覆盖最早的日志。
type Buffer struct {
	level   slog.Level
	mu      sync.RWMutex
	entries []Entry
	head    int   // 下一次写入位置
	count   int   // 当前有效条数
	nextSeq int64 // 下一条日志的单调递增序号（从 1 开始，Clear 不重置）
	dropped int64 // 自启动或上次 Clear 以来因达上限被淘汰的条数
}

// NewBuffer 创建固定容量的环形日志缓冲；capacity 必须至少为 1。
func NewBuffer(capacity int, level slog.Level) *Buffer {
	if capacity < 1 {
		panic("logger: buffer capacity must be at least 1")
	}
	return &Buffer{
		level:   level,
		entries: make([]Entry, capacity),
		nextSeq: 1,
	}
}

// Handler 返回向当前缓冲写入日志的 slog.Handler，仅接收不低于缓冲配置级别的记录。
func (b *Buffer) Handler() slog.Handler {
	return &bufferHandler{buf: b}
}

// Snapshot 返回当前缓冲中全部日志的快照（从旧到新）。
// 读锁内只拷贝 Entry 切片头，Attrs 的隔离克隆在锁外完成以尽量缩短读锁持有时间。
func (b *Buffer) Snapshot() Snapshot {
	b.mu.RLock()
	capacity := len(b.entries)
	dropped := b.dropped
	entries := make([]Entry, b.count)
	if b.count > 0 {
		if b.count == capacity {
			n := copy(entries, b.entries[b.head:])
			copy(entries[n:], b.entries[:b.head])
		} else {
			copy(entries, b.entries[:b.count])
		}
	}
	b.mu.RUnlock()

	for i := range entries {
		if len(entries[i].Attrs) == 0 {
			entries[i].Attrs = emptyAttrs
		} else {
			entries[i].Attrs = slices.Clone(entries[i].Attrs)
		}
	}
	return Snapshot{
		Capacity: capacity,
		Level:    levelString(b.level),
		Dropped:  dropped,
		Entries:  entries,
	}
}

// Clear 清空当前内存中的日志并归零淘汰计数，同时释放底层条目引用；Seq 继续单调递增。
func (b *Buffer) Clear() {
	b.mu.Lock()
	defer b.mu.Unlock()

	clear(b.entries)
	b.head = 0
	b.count = 0
	b.dropped = 0
}

func (b *Buffer) append(e Entry) {
	b.mu.Lock()
	defer b.mu.Unlock()

	e.Seq = b.nextSeq
	b.nextSeq++
	b.entries[b.head] = e
	b.head = (b.head + 1) % len(b.entries)
	if b.count < len(b.entries) {
		b.count++
	} else {
		b.dropped++
	}
}

type bufferHandler struct {
	buf         *Buffer
	groupPrefix string
	preAttrs    []Attr // 构造后只读，子 handler 可安全共享引用
}

var _ slog.Handler = (*bufferHandler)(nil)

func (h *bufferHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.buf.level
}

func (h *bufferHandler) Handle(_ context.Context, r slog.Record) error {
	attrs := make([]Attr, 0, len(h.preAttrs)+r.NumAttrs())
	attrs = append(attrs, h.preAttrs...)

	r.Attrs(func(a slog.Attr) bool {
		attrs = appendAttr(attrs, h.groupPrefix, a)
		return true
	})

	ts := r.Time
	if !ts.IsZero() {
		ts = ts.UTC()
	}
	h.buf.append(Entry{
		Time:    ts,
		Level:   levelString(r.Level),
		Message: r.Message,
		Attrs:   attrs,
	})
	return nil
}

func (h *bufferHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	next := make([]Attr, len(h.preAttrs), len(h.preAttrs)+len(attrs))
	copy(next, h.preAttrs)
	for _, a := range attrs {
		next = appendAttr(next, h.groupPrefix, a)
	}
	return &bufferHandler{
		buf:         h.buf,
		groupPrefix: h.groupPrefix,
		preAttrs:    next,
	}
}

func (h *bufferHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return &bufferHandler{
		buf:         h.buf,
		groupPrefix: joinAttrKey(h.groupPrefix, name),
		preAttrs:    h.preAttrs,
	}
}

func appendAttr(dst []Attr, prefix string, a slog.Attr) []Attr {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return dst
	}
	if a.Value.Kind() == slog.KindGroup {
		groupAttrs := a.Value.Group()
		if len(groupAttrs) == 0 {
			return dst
		}
		nextPrefix := prefix
		if a.Key != "" {
			nextPrefix = joinAttrKey(prefix, a.Key)
		}
		for _, ga := range groupAttrs {
			dst = appendAttr(dst, nextPrefix, ga)
		}
		return dst
	}
	return append(dst, Attr{
		Key:   joinAttrKey(prefix, a.Key),
		Value: formatAttrValue(a.Value),
	})
}

func joinAttrKey(prefix, key string) string {
	if prefix == "" {
		return key
	}
	if key == "" {
		return prefix
	}
	return prefix + "." + key
}

func formatAttrValue(v slog.Value) string {
	if v.Kind() == slog.KindTime {
		return v.Time().UTC().Format(time.RFC3339Nano)
	}
	return v.String()
}

func levelString(level slog.Level) string {
	switch {
	case level < slog.LevelInfo:
		return "debug"
	case level < slog.LevelWarn:
		return "info"
	case level < slog.LevelError:
		return "warn"
	default:
		return "error"
	}
}
