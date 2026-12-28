package handler

import (
	"net/http"
	"strings"
	"time"

	"github.com/kzw200015/gokit/httpx/request"
	"github.com/kzw200015/gokit/httpx/response"

	"github.com/kzw200015/danfuse/backend/internal/settings"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

type updateCatalogSourceRequest struct {
	Kind            string   `json:"kind"`
	URL             string   `json:"url"`
	PublicURL       string   `json:"publicUrl"`
	APIKey          *string  `json:"apiKey"`
	Libraries       []string `json:"libraries"`
	ListTimeoutMs   int64    `json:"listTimeoutMs"`
	PosterTimeoutMs int64    `json:"posterTimeoutMs"`

	input service.UpdateCatalogSourceInput
}

func (r *updateCatalogSourceRequest) Validate() error {
	kind := strings.TrimSpace(r.Kind)
	r.input = service.UpdateCatalogSourceInput{Kind: kind}
	if kind == settings.KindJellyfin {
		r.input.Jellyfin = &service.UpdateJellyfinInput{
			URL:           r.URL,
			PublicURL:     r.PublicURL,
			APIKey:        r.APIKey,
			Libraries:     r.Libraries,
			ListTimeout:   parseMillisDuration(r.ListTimeoutMs),
			PosterTimeout: parseMillisDuration(r.PosterTimeoutMs),
		}
	}
	return nil
}

type testCatalogSourceRequest struct {
	Kind          string  `json:"kind"`
	URL           string  `json:"url"`
	APIKey        *string `json:"apiKey"`
	ListTimeoutMs *int64  `json:"listTimeoutMs"`

	input service.TestCatalogSourceInput
}

func (r *testCatalogSourceRequest) Validate() error {
	var listTimeout *time.Duration
	if r.ListTimeoutMs != nil {
		d := parseMillisDuration(*r.ListTimeoutMs)
		listTimeout = &d
	}
	r.input = service.TestCatalogSourceInput{
		Kind:        r.Kind,
		URL:         r.URL,
		APIKey:      r.APIKey,
		ListTimeout: listTimeout,
	}
	return nil
}

// UpdateCatalogSource PUT /api/settings/catalog-source
func (h *Handler) UpdateCatalogSource(w http.ResponseWriter, r *http.Request) error {
	return handleUpdate[updateCatalogSourceRequest](h, w, r, func(req *updateCatalogSourceRequest) error {
		return h.svc.UpdateCatalogSource(r.Context(), req.input)
	})
}

type catalogSourceLibraryItem struct {
	Name           string `json:"name"`
	CollectionType string `json:"collectionType"`
	Supported      bool   `json:"supported"`
}

type testCatalogSourceResponse struct {
	Libraries []catalogSourceLibraryItem `json:"libraries"`
}

// TestCatalogSource POST /api/settings/catalog-source/test
func (h *Handler) TestCatalogSource(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[testCatalogSourceRequest](r)
	if err != nil {
		return err
	}
	libs, err := h.svc.TestCatalogSource(r.Context(), req.input)
	if err != nil {
		return err
	}
	items := make([]catalogSourceLibraryItem, len(libs))
	for i, lib := range libs {
		items[i] = catalogSourceLibraryItem(lib)
	}
	return response.OK(w, testCatalogSourceResponse{Libraries: items})
}
