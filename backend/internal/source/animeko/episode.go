package animeko

import (
	"cmp"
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
	if s := cmp.Or(strings.TrimSpace(ep.NameCn), strings.TrimSpace(ep.Name)); s != "" {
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
	if len(parts) != 2 && len(parts) != 3 {
		return nil
	}
	var vals [3]uint64 // [h, m, sec]
	offset := 3 - len(parts)
	for i, p := range parts {
		// ParseUint 拒绝空串、正负号、空白与非数字字符
		v, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return nil
		}
		vals[offset+i] = v
	}
	h, m, sec := vals[0], vals[1], vals[2]
	if sec >= 60 || (len(parts) == 3 && m >= 60) {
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
