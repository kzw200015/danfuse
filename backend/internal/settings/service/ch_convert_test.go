package service_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
)

func TestUpdateChConvert(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svc := newBootstrappedSettings(t, pool)

	for _, policy := range []chconvert.Policy{
		chconvert.PolicyNone,
		chconvert.PolicySimplified,
		chconvert.PolicyTraditional,
		chconvert.PolicyFollow,
	} {
		if err := svc.UpdateChConvert(t.Context(), policy); err != nil {
			t.Fatalf("UpdateChConvert(%q) = %v", policy, err)
		}
		if got := svc.Current().ChConvert; got != policy {
			t.Errorf("Current().ChConvert = %q, want %q", got, policy)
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
