package service

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// ErrInvalidDanmakuFileMessage 面向用户的弹幕文件上传上限校验提示，供 handler 与 service 共用。
const ErrInvalidDanmakuFileMessage = "弹幕文件上传上限各项数值必须为大于等于 1 的有效整数"

// maxSafeUploadLimitMB 保证 mb<<20 + 1MiB 不溢出 int64。
const maxSafeUploadLimitMB = (math.MaxInt64 >> 20) - 1

// ValidateDanmakuFile 校验五项弹幕文件上传上限均为 >= 1 且不超出数据库列与字节换算安全范围。
func ValidateDanmakuFile(cfg config.DanmakuFile) error {
	if err := cfg.Validate(); err != nil {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidDanmakuFileMessage)
	}
	if cfg.MaxFiles > math.MaxInt32 || cfg.SeasonMaxFiles > math.MaxInt32 ||
		cfg.MaxFileMB > maxSafeUploadLimitMB || cfg.MaxUploadMB > maxSafeUploadLimitMB || cfg.SeasonMaxUploadMB > maxSafeUploadLimitMB {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidDanmakuFileMessage)
	}
	return nil
}

// UpdateDanmakuFile 校验并更新弹幕文件上传上限，落库成功后同步更新内存快照并通知订阅者。
func (s *Service) UpdateDanmakuFile(ctx context.Context, cfg config.DanmakuFile) error {
	if err := ValidateDanmakuFile(cfg); err != nil {
		return err
	}
	return s.updateLocked(func(next *Snapshot) error {
		if err := s.q.UpdateDanmakuFileSettings(ctx, dao.UpdateDanmakuFileSettingsParams{
			MaxFiles:          int32(cfg.MaxFiles),
			MaxFileMb:         cfg.MaxFileMB,
			MaxUploadMb:       cfg.MaxUploadMB,
			SeasonMaxFiles:    int32(cfg.SeasonMaxFiles),
			SeasonMaxUploadMb: cfg.SeasonMaxUploadMB,
			UpdatedAt:         time.Now(),
		}); err != nil {
			return fmt.Errorf("update danmaku_file_settings: %w", err)
		}
		next.DanmakuFile = cfg
		return nil
	})
}
