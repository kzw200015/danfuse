package service

import (
	"context"

	"github.com/kzw200015/danfuse/backend/internal/infra/background"
)

var (
	ErrSyncRunning     = errSyncRunning
	ErrNoCatalogSource = errNoCatalogSource
)

// StartScheduled 请 Run 的循环开始一次定时同步（见 startScheduled），等它返回。
func (s *SyncService) StartScheduled(ctx context.Context) error {
	return s.loop.Start(ctx, func(ctx context.Context) (background.Task, error) {
		return s.startScheduled(ctx), nil
	})
}
