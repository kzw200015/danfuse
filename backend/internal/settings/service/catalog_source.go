package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kzw200015/gokit/database"
	"github.com/kzw200015/gokit/httpx/apierr"

	"github.com/kzw200015/danfuse/backend/internal/catalog"
	"github.com/kzw200015/danfuse/backend/internal/locks"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// JellyfinTester 探测 Jellyfin 连通性并返回媒体库清单；由 internal/app 注入真实适配器，
// 保持 settings/service 不直接依赖 catalog/jellyfin。
type JellyfinTester func(ctx context.Context, cfg settings.Jellyfin) ([]catalog.Library, error)

// UpdateCatalogSourceInput 保存目录源设置的入参：
// Kind 为空串表示停用目录源；Kind 为 "jellyfin" 时必须提供 Jellyfin。
type UpdateCatalogSourceInput struct {
	Kind     string
	Jellyfin *UpdateJellyfinInput
}

// UpdateJellyfinInput 保存 Jellyfin 目录源设置的入参。
// APIKey 为三态：nil 保持数据库原值（首次启用或停用后重启用时为 nil 返回 400）；
// 空串或纯空白返回 400；非空字符串覆盖原值。
type UpdateJellyfinInput struct {
	URL           string
	PublicURL     string
	APIKey        *string
	Libraries     []string
	ListTimeout   time.Duration
	PosterTimeout time.Duration
}

// UpdateCatalogSource 在目录源事务级咨询锁下原子保存目录源配置（停用或启用/更新 Jellyfin），
// 落库成功后同步更新内存快照并按 GroupCatalogSource 触发订阅通知。
func (s *Service) UpdateCatalogSource(ctx context.Context, input UpdateCatalogSourceInput) error {
	kind := strings.TrimSpace(input.Kind)
	switch kind {
	case "":
		return s.updateLocked(func() (func(*Snapshot), error) {
			if err := s.disableCatalogSource(ctx); err != nil {
				return nil, err
			}
			return func(next *Snapshot) { next.CatalogSource = settings.CatalogSource{} }, nil
		})
	case settings.KindJellyfin:
		if input.Jellyfin == nil {
			return apierr.ErrBadRequest.WithMessage("启用 Jellyfin 目录源时必须提供配置信息")
		}
		in := *input.Jellyfin
		jf := settings.Jellyfin{
			URL:           in.URL,
			PublicURL:     in.PublicURL,
			APIKey:        derefString(in.APIKey),
			Libraries:     in.Libraries,
			ListTimeout:   in.ListTimeout,
			PosterTimeout: in.PosterTimeout,
		}
		jf.Normalize()
		if err := validationAPIError(jf.ValidateFields(in.APIKey != nil)); err != nil {
			return err
		}
		var apiKeyInput *string
		if in.APIKey != nil {
			apiKeyInput = &jf.APIKey
		}
		return s.updateLocked(func() (func(*Snapshot), error) {
			saved, err := s.saveJellyfinCatalogSource(ctx, jf, apiKeyInput)
			if err != nil {
				return nil, err
			}
			return func(next *Snapshot) { next.CatalogSource = saved }, nil
		})
	default:
		return validationAPIError((settings.CatalogSource{Kind: kind}).Validate())
	}
}

func (s *Service) disableCatalogSource(ctx context.Context) error {
	now := time.Now()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := database.AdvisoryLock(ctx, tx, database.LockExclusive, database.NewLockKey(locks.LockCatalogSource)); err != nil {
			return err
		}
		q := s.q.WithTx(tx)
		// 先删子表再将主表 kind 置空，避免违反 (catalog_source_id, kind) 复合外键约束。
		if err := q.DeleteCatalogSourceJellyfin(ctx); err != nil {
			return fmt.Errorf("delete catalog_source_jellyfin_settings: %w", err)
		}
		if err := q.UpdateCatalogSourceKind(ctx, dao.UpdateCatalogSourceKindParams{
			Kind:      "",
			UpdatedAt: now,
		}); err != nil {
			return fmt.Errorf("disable catalog_source_settings: %w", err)
		}
		return nil
	})
}

func (s *Service) saveJellyfinCatalogSource(ctx context.Context, jf settings.Jellyfin, apiKeyInput *string) (settings.CatalogSource, error) {
	now := time.Now()
	var saved settings.CatalogSource
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := database.AdvisoryLock(ctx, tx, database.LockExclusive, database.NewLockKey(locks.LockCatalogSource)); err != nil {
			return err
		}
		q := s.q.WithTx(tx)

		resolved := jf
		if apiKeyInput != nil {
			resolved.APIKey = *apiKeyInput
		} else {
			current, err := q.GetCatalogSourceAPIKey(ctx)
			if err != nil {
				return fmt.Errorf("get current catalog_source api_key: %w", err)
			}
			if current.Kind != settings.KindJellyfin || current.JellyfinApiKey == nil || *current.JellyfinApiKey == "" {
				return apierr.ErrBadRequest.WithMessage("首次启用 Jellyfin 时必须填写 API Key")
			}
			resolved.APIKey = *current.JellyfinApiKey
		}

		candidate := settings.CatalogSource{Kind: settings.KindJellyfin, Jellyfin: resolved}

		// 先确保主表 kind = 'jellyfin'，再 upsert 子表行，满足 (catalog_source_id, kind) 复合外键约束。
		if err := q.UpdateCatalogSourceKind(ctx, dao.UpdateCatalogSourceKindParams{
			Kind:      settings.KindJellyfin,
			UpdatedAt: now,
		}); err != nil {
			return fmt.Errorf("update catalog_source_settings kind: %w", err)
		}
		if err := q.UpsertCatalogSourceJellyfin(ctx, dao.UpsertCatalogSourceJellyfinParams{
			Url:             resolved.URL,
			PublicUrl:       resolved.PublicURL,
			ApiKey:          resolved.APIKey,
			Libraries:       resolved.Libraries,
			ListTimeoutMs:   resolved.ListTimeout.Milliseconds(),
			PosterTimeoutMs: resolved.PosterTimeout.Milliseconds(),
			UpdatedAt:       now,
		}); err != nil {
			return fmt.Errorf("upsert catalog_source_jellyfin_settings: %w", err)
		}
		saved = candidate
		return nil
	})
	return saved, err
}

// TestCatalogSourceInput 连接测试入参：支持使用未保存表单地址与 API Key，或在省略 apiKey 时复用库内已保存密钥。
type TestCatalogSourceInput struct {
	Kind        string
	URL         string
	APIKey      *string
	ListTimeout *time.Duration
}

// TestCatalogSource 测试目录源连通性并返回媒体库清单（网络请求在事务外执行，不持有数据库锁）。
func (s *Service) TestCatalogSource(ctx context.Context, input TestCatalogSourceInput) ([]catalog.Library, error) {
	kind := strings.TrimSpace(input.Kind)
	if kind == "" {
		kind = settings.KindJellyfin
	}
	if kind != settings.KindJellyfin {
		return nil, validationAPIError((settings.CatalogSource{Kind: kind}).Validate())
	}

	listTimeout := settings.Defaults().CatalogSource.Jellyfin.ListTimeout
	if input.ListTimeout != nil {
		listTimeout = *input.ListTimeout
	}
	target := settings.Jellyfin{
		URL:         input.URL,
		ListTimeout: listTimeout,
	}
	target.Normalize()
	if err := validationAPIError(target.ValidateTestTarget()); err != nil {
		return nil, err
	}

	var apiKey string
	if input.APIKey != nil {
		apiKey = strings.TrimSpace(*input.APIKey)
		if apiKey == "" {
			return nil, apierr.ErrBadRequest.WithMessage("请填写 Jellyfin API Key")
		}
	} else {
		saved, err := s.q.GetCatalogSourceAPIKey(ctx)
		if err != nil {
			return nil, fmt.Errorf("get catalog_source api_key: %w", err)
		}
		if saved.Kind != settings.KindJellyfin || saved.JellyfinApiKey == nil || *saved.JellyfinApiKey == "" {
			return nil, apierr.ErrBadRequest.WithMessage("请填写 Jellyfin API Key")
		}
		apiKey = *saved.JellyfinApiKey
	}

	if s.jellyfinTester == nil {
		return nil, errors.New("jellyfin tester is not configured")
	}

	target.APIKey = apiKey
	libs, err := s.jellyfinTester(ctx, target)
	if err != nil {
		if catalogErr, ok := errors.AsType[*catalog.Error](err); ok {
			if errors.Is(catalogErr, catalog.ErrUnauthorized) {
				return nil, apierr.ErrBadRequest.WithMessage(catalogErr.Message)
			}
			return nil, apierr.ErrBadGateway.WithMessage(catalogErr.Message).Wrap(catalogErr.Err)
		}
		if ctx.Err() != nil {
			return nil, err
		}
		return nil, fmt.Errorf("test jellyfin catalog source: %w", err)
	}
	if libs == nil {
		libs = []catalog.Library{}
	}
	return libs, nil
}
