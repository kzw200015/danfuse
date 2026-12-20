package dandanplay

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

// collectionRef season_binding_collections.ref 的结构：{"animeId":N,"type":"MAIN"|"SPECIAL"}。
type collectionRef struct {
	AnimeID int64  `json:"animeId"`
	Type    string `json:"type"`
}

func decodeCollectionRef(r source.CollectionRef) (collectionRef, error) {
	var v collectionRef
	if err := json.Unmarshal(r, &v); err != nil {
		return collectionRef{}, fmt.Errorf("dandanplay: decode collection ref %s: %w", r, err)
	}
	if v.AnimeID <= 0 || (v.Type != collectionTypeMain && v.Type != collectionTypeSpecial) {
		return collectionRef{}, fmt.Errorf("dandanplay: invalid collection ref %s", r)
	}
	return v, nil
}

func (v collectionRef) encode() source.CollectionRef {
	b, _ := json.Marshal(v)
	return b
}

// DescribeCollection 生成弹弹play 合集的纯文本展示标签；弹弹play 无作品网页，URL 留空（见 ADR 0016）。
func (a *Adapter) DescribeCollection(r source.CollectionRef) (source.Display, error) {
	v, err := decodeCollectionRef(r)
	if err != nil {
		return source.Display{}, err
	}
	label := "弹弹play 本篇"
	if v.Type == collectionTypeSpecial {
		label = "弹弹play 特别篇"
	}
	return source.Display{Label: label}, nil
}

// MatchCollectionLink 无网络判定链接是否为弹弹play 认领的 Bangumi 作品页（/subject/{id}）链接。
func (a *Adapter) MatchCollectionLink(link string) bool {
	_, err := parseSubjectLink(link)
	return err == nil
}

// ParseCollectionLink 仅认领 Bangumi 作品页链接（/subject/{subjectId}），经 /api/v2/bangumi/bgmtv/{subjectId} 拆出非空候选。
func (a *Adapter) ParseCollectionLink(ctx context.Context, link string) ([]source.CollectionCandidate, error) {
	subjectID, err := parseSubjectLink(link)
	if err != nil {
		return nil, err
	}
	b, err := a.fetchBangumiByBgmtv(ctx, subjectID)
	if err != nil {
		return nil, err
	}
	return buildCandidates(b)
}

// ListCollection 按合集 ref 列出该作品指定分组的全部条目。
func (a *Adapter) ListCollection(ctx context.Context, r source.CollectionRef) (source.Collection, error) {
	v, err := decodeCollectionRef(r)
	if err != nil {
		return source.Collection{}, err
	}
	b, err := a.fetchBangumi(ctx, v.AnimeID)
	if err != nil {
		return source.Collection{}, err
	}
	mainEps, specialEps := classifyEpisodes(b.Episodes)
	eps := mainEps
	if v.Type == collectionTypeSpecial {
		eps = specialEps
	}
	if len(eps) == 0 {
		return source.Collection{}, sourceError(source.Upstream, fmt.Errorf("dandanplay: anime %d type %s empty", v.AnimeID, v.Type))
	}
	return buildCollection(b, eps), nil
}
