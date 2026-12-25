package handler

import (
	"net/http"
	"strings"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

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
		listTimeout, ok := parseSecondsDuration(r.ListTimeout, false)
		if !ok {
			return request.InvalidParam("列表超时必须大于 0")
		}
		posterTimeout, ok := parseSecondsDuration(r.PosterTimeout, false)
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
		d, ok := parseSecondsDuration(*r.ListTimeout, false)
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
