package handler

import (
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

const maxTimeoutSeconds = 365 * 24 * 3600 // 防止极端大数在浮点转 time.Duration 时溢出

type updateCatalogSourceRequest struct {
	Kind          string   `json:"kind"`
	URL           string   `json:"url"`
	PublicURL     string   `json:"publicUrl"`
	APIKey        *string  `json:"apiKey"`
	Libraries     []string `json:"libraries"`
	ListTimeout   float64  `json:"listTimeout"`
	PosterTimeout float64  `json:"posterTimeout"`

	input service.UpdateCatalogSourceInput
}

func (r *updateCatalogSourceRequest) Validate() error {
	kind := strings.TrimSpace(r.Kind)
	switch kind {
	case "":
		r.input = service.UpdateCatalogSourceInput{Kind: ""}
		return nil
	case config.KindJellyfin:
		listTimeout, ok := secondsToPositiveDuration(r.ListTimeout)
		if !ok {
			return request.InvalidParam("列表超时必须大于 0")
		}
		posterTimeout, ok := secondsToPositiveDuration(r.PosterTimeout)
		if !ok {
			return request.InvalidParam("海报超时必须大于 0")
		}
		r.input = service.UpdateCatalogSourceInput{
			Kind: config.KindJellyfin,
			Jellyfin: &service.UpdateJellyfinInput{
				URL:           r.URL,
				PublicURL:     r.PublicURL,
				APIKey:        r.APIKey,
				Libraries:     r.Libraries,
				ListTimeout:   listTimeout,
				PosterTimeout: posterTimeout,
			},
		}
		return nil
	default:
		return request.InvalidParam("不支持的目录源种类")
	}
}

type testCatalogSourceRequest struct {
	Kind        string   `json:"kind"`
	URL         string   `json:"url"`
	APIKey      *string  `json:"apiKey"`
	ListTimeout *float64 `json:"listTimeout"`

	input service.TestCatalogSourceInput
}

func (r *testCatalogSourceRequest) Validate() error {
	kind := strings.TrimSpace(r.Kind)
	if kind != "" && kind != config.KindJellyfin {
		return request.InvalidParam("不支持的目录源种类")
	}
	var listTimeout *time.Duration
	if r.ListTimeout != nil {
		d, ok := secondsToPositiveDuration(*r.ListTimeout)
		if !ok {
			return request.InvalidParam("列表超时必须大于 0")
		}
		listTimeout = &d
	}
	r.input = service.TestCatalogSourceInput{
		Kind:        kind,
		URL:         r.URL,
		APIKey:      r.APIKey,
		ListTimeout: listTimeout,
	}
	return nil
}

// UpdateCatalogSource PUT /api/settings/catalog-source
func (h *Handler) UpdateCatalogSource(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[updateCatalogSourceRequest](r)
	if err != nil {
		return err
	}
	if err := h.svc.UpdateCatalogSource(r.Context(), req.input); err != nil {
		return err
	}
	return h.respondSettings(w, r)
}

// TestCatalogSource POST /api/settings/catalog-source/test
func (h *Handler) TestCatalogSource(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[testCatalogSourceRequest](r)
	if err != nil {
		return err
	}
	res, err := h.svc.TestCatalogSource(r.Context(), req.input)
	if err != nil {
		return err
	}
	return response.OK(w, res)
}

// secondsToPositiveDuration 把 JSON 中的秒数转为至少 1ms 的 time.Duration，拒绝 NaN/Inf/非正/超范围值。
func secondsToPositiveDuration(sec float64) (time.Duration, bool) {
	if math.IsNaN(sec) || math.IsInf(sec, 0) || sec <= 0 || sec > maxTimeoutSeconds {
		return 0, false
	}
	ms := math.Round(sec * 1000)
	if ms < 1 {
		return 0, false
	}
	return time.Duration(int64(ms)) * time.Millisecond, true
}
