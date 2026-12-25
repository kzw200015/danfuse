package service

import (
	"context"
	"fmt"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// 面向用户的常规与调度设置校验提示，供 handler 与 service 共用。
const (
	ErrInvalidDandanplayTokenMessage        = "访问令牌只能包含字母、数字和 - . _ ~，且不能为 . 或 .."
	ErrInvalidChConvertModeMessage          = "简繁转换模式必须是 follow、none、simplified 或 traditional"
	ErrInvalidSyncIntervalMessage           = "定时同步间隔必须为 0 或大于等于 1 毫秒"
	ErrInvalidSyncKeepRunsMessage           = "同步记录保留次数必须为大于等于 1 的整数"
	ErrInvalidFollowScanIntervalMessage     = "后台扫描间隔必须大于 0（至少 1 毫秒）"
	ErrInvalidFollowCheckIntervalMessage    = "合集检查周期必须大于 0（至少 1 毫秒）"
	ErrInvalidScheduledFetchIntervalMessage = "定时拉取间隔必须大于 0（至少 1 毫秒）"
	ErrInvalidScheduledFetchWindowMessage   = "定时拉取有效窗口不能为负数（设为 0 关闭，否则至少 1 毫秒）"
	ErrInvalidDanmakuFileMessage            = "弹幕文件上传上限各项数值必须为大于等于 1 的有效整数"
)

// UpdateDandanplay 校验并更新弹弹 API 访问令牌（空串表示清空令牌），落库后同步更新内存快照并通知订阅者。
func (s *Service) UpdateDandanplay(ctx context.Context, token string) error {
	if err := settings.ValidateDandanplayToken(token); err != nil {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidDandanplayTokenMessage)
	}
	return s.updateLocked(func() (func(*Snapshot), error) {
		if err := s.q.UpdateDandanplaySettings(ctx, dao.UpdateDandanplaySettingsParams{
			Token:     token,
			UpdatedAt: time.Now(),
		}); err != nil {
			return nil, fmt.Errorf("update dandanplay_settings: %w", err)
		}
		return func(next *Snapshot) { next.Dandanplay.Token = token }, nil
	})
}

// UpdateChConvert 校验并更新弹弹 API 默认简繁转换策略，落库后同步更新内存快照并通知订阅者。
func (s *Service) UpdateChConvert(ctx context.Context, policy chconvert.Policy) error {
	if !policy.Valid() {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidChConvertModeMessage)
	}
	return s.updateLocked(func() (func(*Snapshot), error) {
		if err := s.q.UpdateChConvertSettings(ctx, dao.UpdateChConvertSettingsParams{
			Mode:      string(policy),
			UpdatedAt: time.Now(),
		}); err != nil {
			return nil, fmt.Errorf("update ch_convert_settings: %w", err)
		}
		return func(next *Snapshot) { next.ChConvert = policy }, nil
	})
}

// UpdateSync 独立保存定时同步间隔与同步记录保留次数，落库成功后同步更新内存快照并按 GroupSync 触发订阅通知。
func (s *Service) UpdateSync(ctx context.Context, cfg settings.Sync) error {
	if err := settings.ValidateNonNegativeDuration("sync.interval", cfg.Interval); err != nil {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidSyncIntervalMessage)
	}
	if cfg.KeepRuns < 1 {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidSyncKeepRunsMessage)
	}
	return s.updateLocked(func() (func(*Snapshot), error) {
		if err := s.q.UpdateSyncSettings(ctx, dao.UpdateSyncSettingsParams{
			IntervalMs: cfg.Interval.Milliseconds(),
			KeepRuns:   cfg.KeepRuns,
			UpdatedAt:  time.Now(),
		}); err != nil {
			return nil, fmt.Errorf("update sync_settings: %w", err)
		}
		return func(next *Snapshot) { next.Sync = cfg }, nil
	})
}

// UpdateFollow 校验并更新季绑定追更设置，落库成功后同步更新内存快照并按 GroupFollow 触发订阅通知。
func (s *Service) UpdateFollow(ctx context.Context, cfg settings.Follow) error {
	if err := settings.ValidatePositiveDuration("follow.scan_interval", cfg.ScanInterval); err != nil {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidFollowScanIntervalMessage)
	}
	if err := settings.ValidatePositiveDuration("follow.check_interval", cfg.CheckInterval); err != nil {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidFollowCheckIntervalMessage)
	}
	return s.updateLocked(func() (func(*Snapshot), error) {
		if err := s.q.UpdateFollowSettings(ctx, dao.UpdateFollowSettingsParams{
			ScanIntervalMs:  cfg.ScanInterval.Milliseconds(),
			CheckIntervalMs: cfg.CheckInterval.Milliseconds(),
			UpdatedAt:       time.Now(),
		}); err != nil {
			return nil, fmt.Errorf("update follow_settings: %w", err)
		}
		return func(next *Snapshot) { next.Follow = cfg }, nil
	})
}

// UpdateScheduledFetch 校验并更新定时拉取设置，落库成功后同步更新内存快照并按 GroupScheduledFetch 触发订阅通知。
func (s *Service) UpdateScheduledFetch(ctx context.Context, cfg settings.ScheduledFetch) error {
	if err := settings.ValidateScheduledFetchInterval(cfg.Interval); err != nil {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidScheduledFetchIntervalMessage)
	}
	if err := settings.ValidateNonNegativeDuration("scheduled_fetch.window", cfg.Window); err != nil {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidScheduledFetchWindowMessage)
	}
	return s.updateLocked(func() (func(*Snapshot), error) {
		if err := s.q.UpdateScheduledFetchSettings(ctx, dao.UpdateScheduledFetchSettingsParams{
			IntervalMs: cfg.Interval.Milliseconds(),
			WindowMs:   cfg.Window.Milliseconds(),
			UpdatedAt:  time.Now(),
		}); err != nil {
			return nil, fmt.Errorf("update scheduled_fetch_settings: %w", err)
		}
		return func(next *Snapshot) { next.ScheduledFetch = cfg }, nil
	})
}

// UpdateDanmakuFile 校验并更新弹幕文件上传上限，落库成功后同步更新内存快照并通知订阅者。
func (s *Service) UpdateDanmakuFile(ctx context.Context, cfg settings.DanmakuFile) error {
	if err := cfg.Validate(); err != nil {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidDanmakuFileMessage)
	}
	return s.updateLocked(func() (func(*Snapshot), error) {
		if err := s.q.UpdateDanmakuFileSettings(ctx, dao.UpdateDanmakuFileSettingsParams{
			MaxFiles:          int32(cfg.MaxFiles),
			MaxFileMb:         cfg.MaxFileMB,
			MaxUploadMb:       cfg.MaxUploadMB,
			SeasonMaxFiles:    int32(cfg.SeasonMaxFiles),
			SeasonMaxUploadMb: cfg.SeasonMaxUploadMB,
			UpdatedAt:         time.Now(),
		}); err != nil {
			return nil, fmt.Errorf("update danmaku_file_settings: %w", err)
		}
		return func(next *Snapshot) { next.DanmakuFile = cfg }, nil
	})
}
