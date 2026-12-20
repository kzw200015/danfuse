package bahamut

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

// videoResponse api.gamer.com.tw/anime/v1/video.php 的 data 结构。
type videoResponse struct {
	Video struct {
		VideoSN int64  `json:"videoSn"`
		AnimeSN int64  `json:"animeSn"`
		Type    int    `json:"type"`
		Title   string `json:"title"`
	} `json:"video"`
	Anime struct {
		AnimeSN   int64                      `json:"animeSn"`
		Title     string                     `json:"title"`
		SeasonEnd string                     `json:"seasonEnd"`
		Episodes  map[string][]episodeRecord `json:"episodes"`
	} `json:"anime"`
}

type episodeRecord struct {
	Episode episodeLabel `json:"episode"`
	VideoSN int64        `json:"videoSn"`
}

// episodeLabel 兼容 JSON 数字（1、12.5）和字符串（"01"、"OVA"、"電影"）形式的集号。
type episodeLabel string

var _ json.Unmarshaler = (*episodeLabel)(nil)

func (e *episodeLabel) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*e = ""
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		*e = episodeLabel(strings.TrimSpace(str))
		return nil
	}
	var num json.Number
	if err := json.Unmarshal(b, &num); err != nil {
		return fmt.Errorf("bahamut: invalid episode label %q: %w", s, err)
	}
	*e = episodeLabel(num)
	return nil
}

const animeNotFound = "动画疯作品不存在或授权已到期"

func (a *Adapter) fetchVideoByVideoSN(ctx context.Context, videoSN int64) (videoResponse, error) {
	return a.fetchVideo(ctx, fmt.Sprintf("%s/anime/v1/video.php?videoSn=%d", apiBaseURL, videoSN))
}

func (a *Adapter) fetchVideoByAnimeSN(ctx context.Context, animeSN int64) (videoResponse, error) {
	info, err := a.fetchVideo(ctx, fmt.Sprintf("%s/anime/v1/video.php?animeSn=%d", apiBaseURL, animeSN))
	if err != nil {
		return videoResponse{}, source.NotFoundAs(err, animeNotFound)
	}
	return info, nil
}

func (a *Adapter) fetchVideo(ctx context.Context, target string) (videoResponse, error) {
	var resp videoResponse
	if err := a.client.getJSON(ctx, target, true, &resp); err != nil {
		return videoResponse{}, err
	}
	if resp.Video.VideoSN <= 0 && resp.Anime.AnimeSN <= 0 {
		return videoResponse{}, sourceError(source.Upstream, fmt.Errorf("GET %s: missing video/anime metadata", target))
	}
	return resp, nil
}
