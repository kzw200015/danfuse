package animeko

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type episodeRecord struct {
	EpisodeID int64  `json:"episodeId"`
	SubjectID int64  `json:"subjectId"`
	Sort      string `json:"sort"`
	Ep        string `json:"ep"`
	Type      string `json:"type"`
	Name      string `json:"name"`
	NameCn    string `json:"nameCn"`
	Duration  string `json:"duration"`
}

func (a *Adapter) fetchEpisode(ctx context.Context, episodeID int64) (episodeRecord, error) {
	var ep episodeRecord
	path := fmt.Sprintf("/v2/episodes/%d", episodeID)
	if err := a.client.getJSON(ctx, path, true, &ep); err != nil {
		return episodeRecord{}, err
	}
	return ep, nil
}

// episodeTitle 单集标题：nameCn 优先，空回退 name，再回退 "第 <sort> 话"，仍空回退 "ep<id>"。
func episodeTitle(ep episodeRecord, fallbackID int64) string {
	if s := strings.TrimSpace(ep.NameCn); s != "" {
		return s
	}
	if s := strings.TrimSpace(ep.Name); s != "" {
		return s
	}
	if s := strings.TrimSpace(ep.Sort); s != "" {
		return "第 " + s + " 话"
	}
	id := ep.EpisodeID
	if id <= 0 {
		id = fallbackID
	}
	return "ep" + strconv.FormatInt(id, 10)
}

// parseDuration 解析 Animeko 的 duration 字符串：支持 HH:MM:SS（允许小时超过 24）与 MM:SS，
// 非法格式、负值、秒/分越界或总时长不大于 0 时返回 nil。
func parseDuration(raw string) *int {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ":")
	var h, m, sec uint64
	var ok bool
	switch len(parts) {
	case 2:
		m, ok = parseUnsignedPart(parts[0])
		if !ok {
			return nil
		}
		sec, ok = parseUnsignedPart(parts[1])
		if !ok || sec >= 60 {
			return nil
		}
	case 3:
		h, ok = parseUnsignedPart(parts[0])
		if !ok {
			return nil
		}
		m, ok = parseUnsignedPart(parts[1])
		if !ok || m >= 60 {
			return nil
		}
		sec, ok = parseUnsignedPart(parts[2])
		if !ok || sec >= 60 {
			return nil
		}
	default:
		return nil
	}
	// 防溢出并排除 0 秒
	if h > uint64(math.MaxInt32)/3600 || m > uint64(math.MaxInt32)/60 {
		return nil
	}
	total := h*3600 + m*60 + sec
	if total == 0 || total > uint64(math.MaxInt32) {
		return nil
	}
	return new(int(total))
}

func parseUnsignedPart(s string) (uint64, bool) {
	if s == "" {
		return 0, false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseUint(s, 10, 64)
	return v, err == nil
}
