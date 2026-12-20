package source

import "context"

// Searcher 支持按关键词搜索作品、展开候选合集与可选分集，并还原单集目标标识的可选能力接口。
type Searcher interface {
	Adapter
	// SearchWorks 按关键词搜索可绑定的作品列表（仅包含该适配器支持的主库条目）。
	SearchWorks(ctx context.Context, keyword string) ([]SearchWork, error)
	// ResolveCollectionByWork 按 SearchWork.WorkID 解析该作品的候选合集列表（供无链接季绑定复用）。
	// 作品标识非法返回 InvalidLink，作品不存在返回 NotFound。
	ResolveCollectionByWork(ctx context.Context, workID string) ([]CollectionCandidate, error)
	// ListWorkEpisodes 按 SearchWork.WorkID 列出可供单集绑定的分集列表（按分组有序）。
	// 作品标识非法返回 InvalidLink，作品不存在返回 NotFound。
	ListWorkEpisodes(ctx context.Context, workID string) ([]WorkEpisode, error)
	// ResolveTarget 校验并还原 WorkEpisode.Target（不透明单集目标标识）为规范化的单集 Ref。
	// 目标非法返回 InvalidLink。
	ResolveTarget(target string) (Ref, error)
}

// SearchWork 搜索返回的一部作品。
type SearchWork struct {
	WorkID       string // 不透明作品标识，由同一适配器的 ResolveCollectionByWork / ListWorkEpisodes 消费
	Title        string
	Type         string // 可选：类型描述（如 TV动画、剧场版）
	EpisodeCount int    // 可选：总集数，0 表示未知
	StartDate    string // 可选：首播日期（如 2023-09-29）
}

// WorkEpisode 按作品展开的单个可选分集。
type WorkEpisode struct {
	Group         string // 分组标识（如 MAIN、SPECIAL）
	GroupLabel    string // 分组展示名（如 本篇、特别篇）
	EpisodeNumber string // 平台给出的集号文本（如 1、S1）
	Title         string // 分集标题
	Target        string // 不透明单集目标标识，原样回传给 ResolveTarget 还原为 Ref
}
