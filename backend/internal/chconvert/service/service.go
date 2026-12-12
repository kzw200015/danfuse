// Package service 弹弹 API 默认简繁转换策略的业务层。
// 策略存在 ch_convert_settings 单行表中，多实例改完即生效，无需重启。
package service

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/chconvert/dao"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
)

// Settings 管理界面读写的简繁转换设置视图。
type Settings struct {
	Default chconvert.Mode `json:"default"`
}

// Service 管理弹弹 API 默认简繁转换策略的读写。
type Service struct {
	q *dao.Queries
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{q: dao.New(pool)}
}

// Default 读取当前默认的简繁转换模式（每次直查单行表，多实例立即生效）。
func (s *Service) Default(ctx context.Context) (chconvert.Mode, error) {
	v, err := s.q.GetDefaultChConvert(ctx)
	if err != nil {
		return chconvert.ModeNone, fmt.Errorf("get default ch_convert: %w", err)
	}
	mode, ok := chconvert.ParseMode(int(v))
	if !ok {
		return chconvert.ModeNone, fmt.Errorf("invalid stored ch_convert mode: %d", v)
	}
	return mode, nil
}

// Get 返回当前设置视图。
func (s *Service) Get(ctx context.Context) (Settings, error) {
	mode, err := s.Default(ctx)
	if err != nil {
		return Settings{}, err
	}
	return Settings{Default: mode}, nil
}

// SetDefault 更新默认的简繁转换模式并返回最新设置视图。
func (s *Service) SetDefault(ctx context.Context, mode chconvert.Mode) (Settings, error) {
	if _, ok := chconvert.ParseMode(int(mode)); !ok {
		return Settings{}, apierr.ErrBadRequest.WithMessage("简繁转换模式必须是 0、1 或 2")
	}
	v, err := s.q.SetDefaultChConvert(ctx, dao.SetDefaultChConvertParams{
		DefaultMode: int16(mode),
		UpdatedAt:   time.Now(),
	})
	if err != nil {
		return Settings{}, fmt.Errorf("set default ch_convert %d: %w", mode, err)
	}
	return Settings{Default: chconvert.Mode(v)}, nil
}
