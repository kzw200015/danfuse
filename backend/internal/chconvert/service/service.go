// Package service 弹弹 API 简繁转换策略的业务层。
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
	Mode chconvert.Policy `json:"mode"`
}

// Service 管理弹弹 API 简繁转换策略的读写。
type Service struct {
	q *dao.Queries
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{q: dao.New(pool)}
}

// Policy 读取当前简繁转换策略（每次直查单行表，多实例立即生效）。
func (s *Service) Policy(ctx context.Context) (chconvert.Policy, error) {
	v, err := s.q.GetChConvertMode(ctx)
	if err != nil {
		return "", fmt.Errorf("get ch_convert mode: %w", err)
	}
	policy, ok := chconvert.ParsePolicy(v)
	if !ok {
		return "", fmt.Errorf("invalid stored ch_convert mode: %q", v)
	}
	return policy, nil
}

// Get 返回当前设置视图。
func (s *Service) Get(ctx context.Context) (Settings, error) {
	policy, err := s.Policy(ctx)
	if err != nil {
		return Settings{}, err
	}
	return Settings{Mode: policy}, nil
}

// SetPolicy 更新简繁转换策略并返回最新设置视图。
func (s *Service) SetPolicy(ctx context.Context, policy chconvert.Policy) (Settings, error) {
	if !policy.Valid() {
		return Settings{}, apierr.ErrBadRequest.WithMessage("简繁转换模式必须是 follow、none、simplified 或 traditional")
	}
	v, err := s.q.SetChConvertMode(ctx, dao.SetChConvertModeParams{
		Mode:      string(policy),
		UpdatedAt: time.Now(),
	})
	if err != nil {
		return Settings{}, fmt.Errorf("set ch_convert mode %q: %w", policy, err)
	}
	return Settings{Mode: chconvert.Policy(v)}, nil
}
