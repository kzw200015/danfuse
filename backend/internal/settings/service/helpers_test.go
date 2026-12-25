package service_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func newBootstrappedSettings(t *testing.T, pool *pgxpool.Pool, opts ...settingssvc.Option) *settingssvc.Service {
	t.Helper()
	defaults := config.Defaults()
	snap, err := settingssvc.Bootstrap(t.Context(), pool, &defaults, testenv.Logger(t))
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	return settingssvc.NewService(pool, nil, snap, testenv.Logger(t), opts...)
}
