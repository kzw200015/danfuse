package animeko

import (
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

// DescribeCollection 生成 Animeko 合集的展示链接和标签。
func (a *Adapter) DescribeCollection(r source.CollectionRef) (source.Display, error) {
	v, err := decodeCollectionRef(r)
	if err != nil {
		return source.Display{}, err
	}
	label := "Animeko 本篇"
	if v.Type == collectionTypeSpecial {
		label = "Animeko 特别篇"
	}
	return source.Display{
		URL:   "https://bgm.tv/subject/" + strconv.FormatInt(v.SubjectID, 10),
		Label: label,
	}, nil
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
	groups := splitEpisodes(sub.Episodes)
	order := candidateOrder(groups, preferredType)
	if len(order) == 0 {
		return nil, sourceError(source.Upstream, fmt.Errorf("animeko: subject %d has no MAIN or SPECIAL episodes", subjectID))
	}

	out := make([]source.CollectionCandidate, len(order))
	for i, typ := range order {
		cRef := collectionRef{SubjectID: subjectID, Type: typ}
		col := buildCollection(sub, subjectID, groups[typ])
		out[i] = source.CollectionCandidate{
			Kind:       typ,
			Ref:        cRef.encode(),
			Collection: &col,
		}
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
	eps := splitEpisodes(sub.Episodes)[v.Type]
	if len(eps) == 0 {
		// 仅元数据接口 404 时才返 NotFound；分组为空归为 Upstream 防止误标失效
		return source.Collection{}, sourceError(source.Upstream, fmt.Errorf("animeko: subject %d type %s empty", v.SubjectID, v.Type))
	}
	return buildCollection(sub, v.SubjectID, eps), nil
}

func splitEpisodes(all []episodeRecord) map[string][]episodeRecord {
	groups := make(map[string][]episodeRecord, 2)
	for _, ep := range all {
		if ep.EpisodeID <= 0 {
			continue
		}
		if ep.Type == collectionTypeMain || ep.Type == collectionTypeSpecial {
			groups[ep.Type] = append(groups[ep.Type], ep)
		}
	}
	return groups
}

func candidateOrder(groups map[string][]episodeRecord, preferred string) []string {
	hasMain := len(groups[collectionTypeMain]) > 0
	hasSpecial := len(groups[collectionTypeSpecial]) > 0
	switch {
	case hasMain && hasSpecial:
		if preferred == collectionTypeSpecial {
			return []string{collectionTypeSpecial, collectionTypeMain}
		}
		return []string{collectionTypeMain, collectionTypeSpecial}
	case hasMain:
		return []string{collectionTypeMain}
	case hasSpecial:
		return []string{collectionTypeSpecial}
	default:
		return nil
	}
}

func buildCollection(sub subjectResponse, fallbackSubjectID int64, eps []episodeRecord) source.Collection {
	title := subjectTitle(sub, fallbackSubjectID)
	items := make([]source.CollectionItem, 0, len(eps))
	for _, ep := range eps {
		numStr := strings.TrimSpace(ep.Ep)
		if numStr == "" {
			numStr = strings.TrimSpace(ep.Sort)
		}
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
	if s := strings.TrimSpace(sub.NameCn); s != "" {
		return s
	}
	if s := strings.TrimSpace(sub.Name); s != "" {
		return s
	}
	id := sub.ID
	if id <= 0 {
		id = fallbackID
	}
	return "subject" + strconv.FormatInt(id, 10)
}

func collectionItemLabel(subjectTitle, numStr string, ep episodeRecord) string {
	epName := strings.TrimSpace(ep.NameCn)
	if epName == "" {
		epName = strings.TrimSpace(ep.Name)
	}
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
