package bilibili

import (
	"context"
	"fmt"
	"slices"

	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmaku/bilifmt"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

const segmentSeconds = 360 // 每段 6 分钟

// fetchDanmaku 并发拉取 cid 的 XML 和全部 protobuf 分段：段数为 ceil(时长 / 360)（至少 1 段），按段的顺序拼接。
// 同时进行的请求不超过 fetchConcurrency 个；任何一个最终失败都整体失败，不返回部分弹幕。
// 配置了 SESSDATA 也照样拉 XML：登录后的 protobuf 是否已经覆盖了它，还没有验证。
func (a *Adapter) fetchDanmaku(ctx context.Context, cid int64, duration int) (proto, xml []danmaku.Danmaku, err error) {
	parts := make([][]danmaku.Danmaku, max(1, (duration+segmentSeconds-1)/segmentSeconds))
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(a.fetchConcurrency)
	g.Go(func() error {
		var err error
		xml, err = a.xmlDanmaku(ctx, cid)
		return err
	})
	for i := range parts {
		g.Go(func() error {
			var err error
			parts[i], err = a.segment(ctx, cid, i+1)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, nil, err
	}
	return slices.Concat(parts...), xml, nil
}

// xmlDanmaku 拉取 cid 的 XML 弹幕：实时弹幕池里最新的一批，与未登录时 protobuf 返回的高权重子集几乎不重叠，合并后覆盖面大得多。
// 响应是 JSON 时是 B 站的错误，见 binaryError。弹幕已关闭的视频返回没有弹幕的 XML，算成功。
func (a *Adapter) xmlDanmaku(ctx context.Context, cid int64) ([]danmaku.Danmaku, error) {
	target := fmt.Sprintf("%s/%d.xml", commentURL, cid)
	var items []danmaku.Danmaku
	err := a.client.getBinary(ctx, target, false, func(body []byte) error {
		decoded, err := bilifmt.Decode(body, danmaku.PlatformBilibili)
		if err != nil {
			return sourceError(source.Upstream, fmt.Errorf("GET %s: decode XML: %w", target, err))
		}
		items = decoded
		return nil
	})
	return items, err
}

// mergeXML 把 XML 的弹幕并入 protobuf 的：按原始 ID 去重，两边都有的保留 protobuf 那条，XML 独有的接在后面。
// overlap 为 XML 里与 protobuf 重复的条数，即两者的交集。同一弹幕源内部的重复留给写入时的 ON CONFLICT DO NOTHING。
func mergeXML(proto, xml []danmaku.Danmaku) (merged []danmaku.Danmaku, overlap int) {
	inProto := make(map[string]bool, len(proto))
	for _, d := range proto {
		inProto[d.SourceID] = true
	}
	merged = proto
	for _, d := range xml {
		if inProto[d.SourceID] {
			overlap++
		} else {
			merged = append(merged, d)
		}
	}
	return merged, overlap
}

// segment 拉取 cid 的第 n 段（从 1 开始）。304 为空段；响应是 JSON 时是 B 站的错误，见 binaryError。
// 弹幕已关闭的视频返回只有 state=1 的响应，解码结果为空，算成功。
func (a *Adapter) segment(ctx context.Context, cid int64, n int) ([]danmaku.Danmaku, error) {
	target := fmt.Sprintf("%s/x/v2/dm/web/seg.so?type=1&oid=%d&segment_index=%d", apiURL, cid, n)
	var items []danmaku.Danmaku
	err := a.client.getBinary(ctx, target, true, func(body []byte) error {
		decoded, err := decodeSegment(body)
		if err != nil {
			return sourceError(source.Upstream, fmt.Errorf("GET %s: decode protobuf: %w", target, err))
		}
		items = decoded
		return nil
	})
	return items, err
}

// 分段 protobuf 响应与单条弹幕消息的字段号。只依赖线上协议字段号，不用生成代码：
// 生成代码对 string 字段做 UTF-8 强校验，一条坏弹幕就会让整段解码失败；proto 定义文件的许可也不允许拷进本仓库。
const (
	replyElems   protowire.Number = 1 // repeated elem
	elemID       protowire.Number = 1 // int64，原始弹幕 ID
	elemProgress protowire.Number = 2 // int32，毫秒；为 0 时不编码
	elemMode     protowire.Number = 3 // int32
	elemColor    protowire.Number = 5 // uint32，RGB888；黑色（0）时不编码
	elemContent  protowire.Number = 7 // string
)

// decodeSegment 解码一段分段弹幕响应，映射成内部格式；未知字段一律跳过。
func decodeSegment(b []byte) ([]danmaku.Danmaku, error) {
	var items []danmaku.Danmaku
	for len(b) > 0 {
		f, rest, err := nextField(b)
		if err != nil {
			return nil, err
		}
		b = rest
		if f.num != replyElems || f.typ != protowire.BytesType {
			continue
		}
		d, ok, err := decodeElem(f.bytes)
		if err != nil {
			return nil, err
		}
		if ok {
			items = append(items, d)
		}
	}
	return items, nil
}

// decodeElem 解码一条弹幕消息并映射成内部格式，映射规则见 bilifmt.NewDanmaku。
func decodeElem(b []byte) (d danmaku.Danmaku, ok bool, err error) {
	var id, mode int64
	var progress int32
	var color uint64
	var content []byte
	for len(b) > 0 {
		var f field
		if f, b, err = nextField(b); err != nil {
			return danmaku.Danmaku{}, false, err
		}
		switch {
		case f.typ == protowire.BytesType && f.num == elemContent:
			content = f.bytes
		case f.typ != protowire.VarintType:
			// 其余用到的字段都是 varint，类型不符的与未知字段一样跳过
		case f.num == elemID:
			id = int64(f.value)
		case f.num == elemProgress:
			progress = int32(f.value)
		case f.num == elemMode:
			mode = int64(int32(f.value)) // int32 的负数编码成 10 字节的 varint
		case f.num == elemColor:
			color = f.value
		}
	}
	d, ok = bilifmt.NewDanmaku(danmaku.PlatformBilibili, id, progress, mode, color, string(content))
	return d, ok, nil
}

// field 消息里的一个字段：varint 解出值，bytes 取出内容，其他类型只跳过。
type field struct {
	num   protowire.Number
	typ   protowire.Type
	value uint64
	bytes []byte
}

// nextField 读出 b 开头的一个字段，返回剩下的字节。
func nextField(b []byte) (field, []byte, error) {
	num, typ, n := protowire.ConsumeTag(b)
	if n < 0 {
		return field{}, nil, protowire.ParseError(n)
	}
	b = b[n:]
	f := field{num: num, typ: typ}
	switch typ {
	case protowire.VarintType:
		f.value, n = protowire.ConsumeVarint(b)
	case protowire.BytesType:
		f.bytes, n = protowire.ConsumeBytes(b)
	default:
		n = protowire.ConsumeFieldValue(num, typ, b)
	}
	if n < 0 {
		return field{}, nil, protowire.ParseError(n)
	}
	return f, b[n:], nil
}
