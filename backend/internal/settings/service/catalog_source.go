package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kzw200015/danfuse/backend/internal/catalog"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// CatalogLibrary 探测目录源返回的一个媒体库及其同步适用性。
type CatalogLibrary struct {
	Name           string `json:"name"`
	CollectionType string `json:"collectionType"`
	Supported      bool   `json:"supported"`
}

// JellyfinTester 探测 Jellyfin 连通性并返回媒体库清单；由 internal/app 注入真实适配器，
// 保持 settings/service 不直接依赖 catalog/jellyfin。
type JellyfinTester func(ctx context.Context, cfg config.Jellyfin) ([]CatalogLibrary, error)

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
		return s.updateLocked(func(next *Snapshot) error {
			if err := s.disableCatalogSource(ctx); err != nil {
				return err
			}
			next.CatalogSource = config.CatalogSource{}
			return nil
		})
	case config.KindJellyfin:
		if input.Jellyfin == nil {
			return apierr.ErrBadRequest.WithMessage("启用 Jellyfin 目录源时必须提供配置信息")
		}
		normalized, apiKeyInput, err := normalizeAndValidateJellyfinInput(*input.Jellyfin)
		if err != nil {
			return err
		}
		return s.updateLocked(func(next *Snapshot) error {
			saved, err := s.saveJellyfinCatalogSource(ctx, normalized, apiKeyInput)
			if err != nil {
				return err
			}
			next.CatalogSource = saved
			return nil
		})
	default:
		return apierr.ErrBadRequest.WithMessage("不支持的目录源种类")
	}
}

func (s *Service) disableCatalogSource(ctx context.Context) error {
	now := time.Now()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := database.AdvisoryLock(ctx, tx, database.LockExclusive, database.NewLockKey(database.LockCatalogSource)); err != nil {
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

func (s *Service) saveJellyfinCatalogSource(ctx context.Context, jf config.Jellyfin, apiKeyInput *string) (config.CatalogSource, error) {
	now := time.Now()
	var saved config.CatalogSource
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := database.AdvisoryLock(ctx, tx, database.LockExclusive, database.NewLockKey(database.LockCatalogSource)); err != nil {
			return err
		}
		q := s.q.WithTx(tx)

		resolved := jf
		if apiKeyInput != nil {
			resolved.APIKey = *apiKeyInput
		} else {
			current, err := q.GetCatalogSourceSettings(ctx)
			if err != nil {
				return fmt.Errorf("get current catalog_source_settings: %w", err)
			}
			if current.Kind != config.KindJellyfin || current.JellyfinApiKey == nil || *current.JellyfinApiKey == "" {
				return apierr.ErrBadRequest.WithMessage("首次启用 Jellyfin 时必须填写 API Key")
			}
			resolved.APIKey = *current.JellyfinApiKey
		}

		// 最终再通过 config.CatalogSource.Validate 兜底，确保与启动期迁移规则完全一致。
		candidate := config.CatalogSource{Kind: config.KindJellyfin, Jellyfin: resolved}
		if err := candidate.Validate(); err != nil {
			return apierr.ErrBadRequest.WithMessage("目录源配置不合法")
		}

		// 先确保主表 kind = 'jellyfin'，再 upsert 子表行，满足 (catalog_source_id, kind) 复合外键约束。
		if err := q.UpdateCatalogSourceKind(ctx, dao.UpdateCatalogSourceKindParams{
			Kind:      config.KindJellyfin,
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

// CatalogSourceTestResult 目录源连接测试结果：可用媒体库列表（保证非 nil）。
type CatalogSourceTestResult struct {
	Libraries []CatalogLibrary `json:"libraries"`
}

// TestCatalogSource 测试目录源连通性并返回媒体库清单（网络请求在事务外执行，不持有数据库锁）。
func (s *Service) TestCatalogSource(ctx context.Context, input TestCatalogSourceInput) (CatalogSourceTestResult, error) {
	kind := strings.TrimSpace(input.Kind)
	if kind == "" {
		kind = config.KindJellyfin
	}
	if kind != config.KindJellyfin {
		return CatalogSourceTestResult{}, apierr.ErrBadRequest.WithMessage("不支持的目录源种类")
	}

	urlStr := strings.TrimRight(strings.TrimSpace(input.URL), "/")
	if !isValidCatalogHTTPURL(urlStr) {
		return CatalogSourceTestResult{}, apierr.ErrBadRequest.WithMessage("接口地址必须是有效的 http:// 或 https:// 地址，且不能包含查询参数或锚点")
	}

	listTimeout := config.Defaults().CatalogSource.Jellyfin.ListTimeout
	if input.ListTimeout != nil {
		if *input.ListTimeout < time.Millisecond {
			return CatalogSourceTestResult{}, apierr.ErrBadRequest.WithMessage("列表超时必须大于 0")
		}
		listTimeout = *input.ListTimeout
	}

	var apiKey string
	if input.APIKey != nil {
		apiKey = strings.TrimSpace(*input.APIKey)
		if apiKey == "" {
			return CatalogSourceTestResult{}, apierr.ErrBadRequest.WithMessage("请填写 Jellyfin API Key")
		}
	} else {
		saved, err := loadCatalogSource(ctx, s.q)
		if err != nil {
			return CatalogSourceTestResult{}, err
		}
		if saved.Kind != config.KindJellyfin || saved.Jellyfin.APIKey == "" {
			return CatalogSourceTestResult{}, apierr.ErrBadRequest.WithMessage("请填写 Jellyfin API Key")
		}
		apiKey = saved.Jellyfin.APIKey
	}

	if s.jellyfinTester == nil {
		return CatalogSourceTestResult{}, errors.New("jellyfin tester is not configured")
	}

	libs, err := s.jellyfinTester(ctx, config.Jellyfin{
		URL:         urlStr,
		APIKey:      apiKey,
		ListTimeout: listTimeout,
	})
	if err != nil {
		if catalogErr, ok := errors.AsType[*catalog.Error](err); ok {
			if errors.Is(catalogErr, catalog.ErrUnauthorized) {
				return CatalogSourceTestResult{}, apierr.ErrBadRequest.WithMessage(catalogErr.Message)
			}
			return CatalogSourceTestResult{}, apierr.ErrBadGateway.WithMessage(catalogErr.Message).Wrap(catalogErr.Err)
		}
		if ctx.Err() != nil {
			return CatalogSourceTestResult{}, err
		}
		return CatalogSourceTestResult{}, fmt.Errorf("test jellyfin catalog source: %w", err)
	}
	if libs == nil {
		libs = []CatalogLibrary{}
	}
	return CatalogSourceTestResult{Libraries: libs}, nil
}

func normalizeAndValidateJellyfinInput(in UpdateJellyfinInput) (config.Jellyfin, *string, error) {
	urlStr := strings.TrimRight(strings.TrimSpace(in.URL), "/")
	if !isValidCatalogHTTPURL(urlStr) {
		return config.Jellyfin{}, nil, apierr.ErrBadRequest.WithMessage("接口地址必须是有效的 http:// 或 https:// 地址，且不能包含查询参数或锚点")
	}
	publicURL := strings.TrimRight(strings.TrimSpace(in.PublicURL), "/")
	if publicURL != "" && !isValidCatalogHTTPURL(publicURL) {
		return config.Jellyfin{}, nil, apierr.ErrBadRequest.WithMessage("公网地址必须是有效的 http:// 或 https:// 地址，且不能包含查询参数或锚点")
	}

	var apiKeyInput *string
	if in.APIKey != nil {
		trimmed := strings.TrimSpace(*in.APIKey)
		if trimmed == "" {
			return config.Jellyfin{}, nil, apierr.ErrBadRequest.WithMessage("请填写 Jellyfin API Key")
		}
		apiKeyInput = &trimmed
	}

	libraries := normalizeLibraries(in.Libraries)
	if len(libraries) == 0 {
		return config.Jellyfin{}, nil, apierr.ErrBadRequest.WithMessage("请至少配置一个媒体库")
	}
	if in.ListTimeout < time.Millisecond {
		return config.Jellyfin{}, nil, apierr.ErrBadRequest.WithMessage("列表超时必须大于 0")
	}
	if in.PosterTimeout < time.Millisecond {
		return config.Jellyfin{}, nil, apierr.ErrBadRequest.WithMessage("海报超时必须大于 0")
	}

	return config.Jellyfin{
		URL:           urlStr,
		PublicURL:     publicURL,
		Libraries:     libraries,
		ListTimeout:   in.ListTimeout,
		PosterTimeout: in.PosterTimeout,
	}, apiKeyInput, nil
}

func normalizeLibraries(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, name := range raw {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

func isValidCatalogHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return false
	}
	return true
}
