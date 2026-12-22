package source

import (
	"context"
	"fmt"
	"strings"
)

// CollectionAdapter 支持合集季绑定的源适配器。
type CollectionAdapter interface {
	Adapter
	// ParseCollectionLink 识别季面板贴的链接，返回一个或多个候选合集，按适配器认为合适的顺序排列。
	// 同一个合集不论链接怎么写，候选的 ref 都相同。不是本平台的链接返回 ErrUnrecognized；
	// 是本平台的但不能作为合集绑定的，返回 Kind 为 InvalidLink 的 *Error，提示由适配器写。可能联网。
	ParseCollectionLink(ctx context.Context, link string) ([]CollectionCandidate, error)
	// ListCollection 按合集 ref 列出合集的标题、是否完结（取不到时为否）和全部条目，条目按合集里的顺序排列。
	// 合集不存在时返回 Kind 为 NotFound 的 *Error。重复的 ref 由 seasonbinding.ParseItems 处理，重号由季绑定派生第 3 层处理。
	ListCollection(ctx context.Context, ref CollectionRef) (Collection, error)
	// DescribeCollection 由合集 ref 生成展示用的链接和标签，纯计算，不联网。Display.URL 允许为空串。
	DescribeCollection(ref CollectionRef) (Display, error)
}

// CollectionLinkMatcher 支持无网络本地判定合集链接归属的可选能力接口（伴随 CollectionAdapter 使用）。
// 当多个适配器共享同一链接模式（如 bgm.tv/subject/{id}）时，Registry 先在本地收集全部认领该链接的可用适配器，
// 命中多个时直接返回候选适配器清单而不发上游网络请求。
type CollectionLinkMatcher interface {
	CollectionAdapter
	MatchCollectionLink(link string) bool
}

// CollectionRef 合集在平台内的引用，是适配器自己定义的 JSON，存入 season_binding_collections.ref（jsonb）；
// 保存表单时按它判断换没换合集。合集是平台上按顺序排列的一组弹幕源（例如 B 站番剧的一季、投稿合集、多 P 投稿）。
// 与弹幕源的 Ref 分开，编译期不会混用；适配器之外的代码不解析它。
type CollectionRef []byte

// CollectionGroup 候选合集的作品内语义分组，供季绑定预览在多分组候选间自动决定默认选中项；
// 留空（CollectionGroupNone）表示非分组类多候选（如 B 站稿件的多 P 与投稿合集），不自动默认选中。
type CollectionGroup string

const (
	CollectionGroupNone    CollectionGroup = ""        // 非分组候选，不自动默认选中
	CollectionGroupMain    CollectionGroup = "main"    // 本篇
	CollectionGroupSpecial CollectionGroup = "special" // 特别篇
	CollectionGroupOther   CollectionGroup = "other"   // 其他分组（如电影、中文配音等）
)

// CollectionCandidate 链接或作品识别出的一个候选合集。
type CollectionCandidate struct {
	Kind string // 适配器自己定义的种类标识，例如 B 站的番剧、投稿合集、多 P 投稿；创建季绑定时用它选候选
	Ref  CollectionRef
	// Group 可选：作品内多分组的语义归类（本篇/特别篇/其他），由 seasonbinding 结合季号计算默认选中项；
	// 留空表示非分组候选，多候选时不自动选中。
	Group CollectionGroup
	// Preferred 可选：用户通过单集链接明确定位到该候选所属分组时由适配器置 true，
	// 预览时优先默认选中该候选，压过季号默认偏好。
	Preferred bool
	// Collection 可选：当 ParseCollectionLink 在解析候选时已经拿到完整的合集条目（如动画疯多分组、B 站多 P / ep）时直接附带，
	// 供预览与保存复用，避免立刻重复请求同一远端接口。
	Collection *Collection
}

// Collection 列出的合集。
type Collection struct {
	Title    string
	Finished bool // 平台上已完结；取不到时为否
	// NumberedByRule 条目的序号由季绑定的集号规则从标签认出（见 seasonbinding.ParseItems），适配器不填 Number、Unmatched；
	// 为否时序号由适配器给出（例如番剧的集号）
	NumberedByRule bool
	Items          []CollectionItem
}

// CollectionItem 合集里的一个条目，即一个弹幕源。
type CollectionItem struct {
	Ref              Ref    // 弹幕源 ref，与单集绑定同一套格式，手动绑过的同一个弹幕源能被认出来
	Number           int    // 合集序号，Unmatched 为空时才有意义
	Unmatched        string // 非空表示对不上，内容是原因，例如"集号「SP」不是整数"
	Label            string // 展示标签，也是集号规则认集号的名称；条目有两级标题时为"上级 / 下级"（LabelSeparator），越靠后越具体
	BangumiEpisodeID int64  // 可选：条目在 Bangumi 上的剧集编号，0 表示无
}

const (
	notIntegerPrefix = "集号「"
	notIntegerSuffix = "」不是整数"
)

// NotInteger 认出的集号 s 不是整数时条目对不上的原因。
func NotInteger(s string) string {
	return fmt.Sprintf("%s%s%s", notIntegerPrefix, s, notIntegerSuffix)
}

// parseNotInteger 从 NotInteger 生成的提示文本中还原原始非整数集号，与 NotInteger 成对维护。
func parseNotInteger(reason string) (string, bool) {
	rest, ok := strings.CutPrefix(reason, notIntegerPrefix)
	if !ok {
		return "", false
	}
	raw, ok := strings.CutSuffix(rest, notIntegerSuffix)
	if !ok {
		return "", false
	}
	return strings.TrimSpace(raw), true
}

// LabelSeparator 条目标签里两级标题之间的分隔，如"稿件标题 / 分 P 标题"。默认集号规则认紧跟它、在结尾的数字（下级标题只写了集号）。
const LabelSeparator = " / "
