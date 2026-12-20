package animeko

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

const (
	collectionTypeMain    = "MAIN"
	collectionTypeSpecial = "SPECIAL"
	subjectNotFound       = "Animeko 作品不存在"
)

// collectionRef season_binding_collections.ref 的结构：{"subjectId":N,"type":"MAIN"|"SPECIAL"}。
type collectionRef struct {
	SubjectID int64  `json:"subjectId"`
	Type      string `json:"type"`
}

func decodeCollectionRef(r source.CollectionRef) (collectionRef, error) {
	var v collectionRef
	if err := json.Unmarshal(r, &v); err != nil {
		return collectionRef{}, fmt.Errorf("animeko: decode collection ref %s: %w", r, err)
	}
	if v.SubjectID <= 0 || (v.Type != collectionTypeMain && v.Type != collectionTypeSpecial) {
		return collectionRef{}, fmt.Errorf("animeko: invalid collection ref %s", r)
	}
	return v, nil
}

func (v collectionRef) encode() source.CollectionRef {
	b, _ := json.Marshal(v)
	return b
}

type subjectResponse struct {
	ID       int64           `json:"id"`
	Name     string          `json:"name"`
	NameCn   string          `json:"nameCn"`
	Episodes []episodeRecord `json:"episodes"`
}

func (a *Adapter) fetchSubject(ctx context.Context, subjectID int64) (subjectResponse, error) {
	var sub subjectResponse
	path := fmt.Sprintf("/v2/subjects/%d", subjectID)
	if err := a.client.getJSON(ctx, path, true, &sub); err != nil {
		return subjectResponse{}, source.NotFoundAs(err, subjectNotFound)
	}
	return sub, nil
}

// DescribeCollection 生成 Animeko 合集的展示标签；Animeko 无独立作品网页，不附带外链（见 ADR 0016）。
func (a *Adapter) DescribeCollection(r source.CollectionRef) (source.Display, error) {
	v, err := decodeCollectionRef(r)
	if err != nil {
		return source.Display{}, err
	}
	label := "Animeko 本篇"
	if v.Type == collectionTypeSpecial {
		label = "Animeko 特别篇"
	}
	return source.Display{Label: label}, nil
}

// MatchCollectionLink 无网络判定链接是否为 Animeko 认领的 Bangumi 作品页或单集页链接。
func (a *Adapter) MatchCollectionLink(link string) bool {
	_, err := parseLink(link)
	return err == nil
}

// ParseCollectionLink 识别季面板粘贴的 Bangumi 作品页（/subject/{id}）或单集页（/ep/{id}）链接：
// 仅拆出非空的 MAIN（本篇）与 SPECIAL（特别篇）候选，忽略 OP/ED/MAD/OTHER；
// 粘贴单集链接且该集属于 SPECIAL 时将 SPECIAL 排在首位。
func (a *Adapter) ParseCollectionLink(ctx context.Context, link string) ([]source.CollectionCandidate, error) {
	t, err := parseLink(link)
	if err != nil {
		return nil, err
	}
	var subjectID int64
	var preferredType string
	switch t.kind {
	case targetSubject:
		subjectID = t.id
	case targetEpisode:
		ep, err := a.fetchEpisode(ctx, t.id)
		if err != nil {
			return nil, err
		}
		if ep.SubjectID <= 0 {
			return nil, sourceError(source.Upstream, fmt.Errorf("animeko: episode %d missing subjectId", t.id))
		}
		subjectID = ep.SubjectID
		preferredType = ep.Type
	default:
		return nil, source.ErrUnrecognized
	}

	sub, err := a.fetchSubject(ctx, subjectID)
	if err != nil {
		return nil, err
	}
	types := [2]string{collectionTypeMain, collectionTypeSpecial}
	if preferredType == collectionTypeSpecial {
		types = [2]string{collectionTypeSpecial, collectionTypeMain}
	}
	out := make([]source.CollectionCandidate, 0, 2)
	for _, typ := range types {
		eps := filterEpisodes(sub.Episodes, typ)
		if len(eps) == 0 {
			continue
		}
		group := source.CollectionGroupMain
		if typ == collectionTypeSpecial {
			group = source.CollectionGroupSpecial
		}
		col := buildCollection(sub, subjectID, eps)
		out = append(out, source.CollectionCandidate{
			Kind:       typ,
			Ref:        collectionRef{SubjectID: subjectID, Type: typ}.encode(),
			Group:      group,
			Preferred:  t.kind == targetEpisode && typ == preferredType,
			Collection: &col,
		})
	}
	if len(out) == 0 {
		return nil, sourceError(source.Upstream, fmt.Errorf("animeko: subject %d has no MAIN or SPECIAL episodes", subjectID))
	}
	return out, nil
}

// ListCollection 按合集 ref 列出该作品指定分组的全部条目，集号由平台直接给出（NumberedByRule: false）。
func (a *Adapter) ListCollection(ctx context.Context, r source.CollectionRef) (source.Collection, error) {
	v, err := decodeCollectionRef(r)
	if err != nil {
		return source.Collection{}, err
	}
	sub, err := a.fetchSubject(ctx, v.SubjectID)
	if err != nil {
		return source.Collection{}, err
	}
	eps := filterEpisodes(sub.Episodes, v.Type)
	if len(eps) == 0 {
		// 仅元数据接口 404 时才返 NotFound；分组为空归为 Upstream 防止误标失效
		return source.Collection{}, sourceError(source.Upstream, fmt.Errorf("animeko: subject %d type %s empty", v.SubjectID, v.Type))
	}
	return buildCollection(sub, v.SubjectID, eps), nil
}

func filterEpisodes(all []episodeRecord, typ string) []episodeRecord {
	var eps []episodeRecord
	for _, ep := range all {
		if ep.EpisodeID > 0 && ep.Type == typ {
			eps = append(eps, ep)
		}
	}
	return eps
}

func buildCollection(sub subjectResponse, fallbackSubjectID int64, eps []episodeRecord) source.Collection {
	title := subjectTitle(sub, fallbackSubjectID)
	items := make([]source.CollectionItem, 0, len(eps))
	for _, ep := range eps {
		numStr := cmp.Or(strings.TrimSpace(ep.Ep), strings.TrimSpace(ep.Sort))
		item := source.CollectionItem{
			Ref:              ref{EpisodeID: ep.EpisodeID}.encode(),
			Label:            collectionItemLabel(title, numStr, ep),
			BangumiEpisodeID: ep.EpisodeID,
		}
		if n, ok := parseEpisodeNumber(numStr); ok {
			item.Number = n
		} else {
			item.Unmatched = source.NotInteger(numStr)
		}
		items = append(items, item)
	}
	return source.Collection{
		Title:          title,
		Finished:       false, // Bangumi 条目接口无稳定完结状态标志，避免误关追更
		NumberedByRule: false,
		Items:          items,
	}
}

func subjectTitle(sub subjectResponse, fallbackID int64) string {
	if s := cmp.Or(strings.TrimSpace(sub.NameCn), strings.TrimSpace(sub.Name)); s != "" {
		return s
	}
	id := sub.ID
	if id <= 0 {
		id = fallbackID
	}
	return "subject" + strconv.FormatInt(id, 10)
}

func collectionItemLabel(subjectTitle, numStr string, ep episodeRecord) string {
	epName := cmp.Or(strings.TrimSpace(ep.NameCn), strings.TrimSpace(ep.Name))
	var suffix string
	switch {
	case numStr != "" && epName != "":
		suffix = "第" + numStr + "话 " + epName
	case numStr != "":
		suffix = "第" + numStr + "话"
	case epName != "":
		suffix = epName
	default:
		suffix = "ep" + strconv.FormatInt(ep.EpisodeID, 10)
	}
	return subjectTitle + source.LabelSeparator + suffix
}

func parseEpisodeNumber(s string) (int, bool) {
	// ParseUint(..., 10, 31) 不接受正负号且避免溢出 int32，支持含 0 的非负整数（如第 0 话）。
	n, err := strconv.ParseUint(s, 10, 31)
	return int(n), err == nil
}
