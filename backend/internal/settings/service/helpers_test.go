package service_test

import (
	"testing"

	"github.com/kzw200015/gokit/testutil"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/settings"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
)

func newBootstrappedSettings(t *testing.T, pool *pgxpool.Pool) *settingssvc.Service {
	t.Helper()
	defaults := settings.Defaults()
	snap, err := settingssvc.Bootstrap(t.Context(), pool, &defaults, testutil.Logger(t))
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	return settingssvc.NewService(pool, nil, snap, nil, testutil.Logger(t))
}
