package service

import "context"

var (
	ErrSyncRunning     = errSyncRunning
	ErrNoCatalogSource = errNoCatalogSource
)

// StartScheduled 向后台任务管理器提交一次定时同步子任务（见 startScheduled），等准备完成后返回。
func (s *SyncService) StartScheduled() error {
	_, _, err := s.startScheduled(context.Background())
	return err
}
