package service_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestUpdateChConvert(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := settingssvc.NewService(pool, testenv.Logger(t))
	defaults := config.Defaults()
	if err := svc.Bootstrap(t.Context(), &defaults); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	for _, policy := range []chconvert.Policy{
		chconvert.PolicyNone,
		chconvert.PolicySimplified,
		chconvert.PolicyTraditional,
		chconvert.PolicyFollow,
	} {
		if err := svc.UpdateChConvert(t.Context(), policy); err != nil {
			t.Fatalf("UpdateChConvert(%q) = %v", policy, err)
		}
		got, err := svc.ChConvertPolicy(t.Context())
		if err != nil {
			t.Fatalf("ChConvertPolicy: %v", err)
		}
		if got != policy {
			t.Errorf("ChConvertPolicy() = %q, want %q", got, policy)
		}
	}

	for _, invalid := range []chconvert.Policy{"", "invalid", "FOLLOW"} {
		err := svc.UpdateChConvert(t.Context(), invalid)
		appErr, ok := errors.AsType[*apierr.Error](err)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest {
			t.Errorf("UpdateChConvert(%q) err = %v, want 400 apierr", invalid, err)
		}
	}
}
