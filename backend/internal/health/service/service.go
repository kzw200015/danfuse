// Package service 健康检查（GET /api/readyz）：服务能连上数据库即为就绪。
package service

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// pingTimeout 健康检查等数据库应答的上限。
const pingTimeout = 2 * time.Second

// Service 探针的数据库检查。
type Service struct {
	pool *pgxpool.Pool
}

// NewService 只组装对象。
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// Check ping 一次数据库，不通时返回错误。
func (s *Service) Check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()

	if err := s.pool.Ping(ctx); err != nil {
		return fmt.Errorf("ping database: %w", err)
	}
	return nil
}
