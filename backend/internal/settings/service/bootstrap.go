package service

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// Bootstrap 在服务正常启动且数据库迁移完成后执行：
//   - 逐组以目标表是否存在 id = 1 行作为判据；
//   - 对所有尚无行的组先完成规整与严格校验（任一组非法则 fail-fast 报错退出，不留下半迁移状态），再以并发幂等方式写入数据库；
//   - 表已有行时完全忽略遗留配置，若探测到外部显式传入的非空残留值，汇总输出一条不含任何敏感值的 WARN 日志提醒清理；
//   - 既有 ch_convert_settings 行原样保留，仅在表为空时兜底补齐默认值；
//   - 全部初始化完成后读取并返回初始完整 Snapshot，交由装配层零 IO 构造 Service 与下游组件。
func Bootstrap(ctx context.Context, pool *pgxpool.Pool, cfg *config.Config, log *slog.Logger) (Snapshot, error) {
	q := dao.New(pool)
	local := *cfg
	local.CatalogSource.Jellyfin.Libraries = slices.Clone(cfg.CatalogSource.Jellyfin.Libraries)

	type groupStep struct {
		group  config.LegacyGroup
		exists func() (bool, error)
		insert func(now time.Time) error
	}

	steps := []groupStep{
		{
			group:  config.LegacyGroupDandanplay,
			exists: func() (bool, error) { return q.HasDandanplaySettings(ctx) },
			insert: func(now time.Time) error {
				return q.InsertDandanplaySettingsIfMissing(ctx, dao.InsertDandanplaySettingsIfMissingParams{
					Token:     local.Dandanplay.Token,
					UpdatedAt: now,
				})
			},
		},
		{
			group:  config.LegacyGroupCatalogSource,
			exists: func() (bool, error) { return q.HasCatalogSourceSettings(ctx) },
			insert: func(now time.Time) error {
				return insertCatalogSourceIfMissing(ctx, pool, q, &local, now)
			},
		},
		{
			group:  config.LegacyGroupSync,
			exists: func() (bool, error) { return q.HasSyncSettings(ctx) },
			insert: func(now time.Time) error {
				return q.InsertSyncSettingsIfMissing(ctx, dao.InsertSyncSettingsIfMissingParams{
					IntervalMs: local.Sync.Interval.Milliseconds(),
					KeepRuns:   local.Sync.KeepRuns,
					UpdatedAt:  now,
				})
			},
		},
		{
			group:  config.LegacyGroupFollow,
			exists: func() (bool, error) { return q.HasFollowSettings(ctx) },
			insert: func(now time.Time) error {
				return q.InsertFollowSettingsIfMissing(ctx, dao.InsertFollowSettingsIfMissingParams{
					ScanIntervalMs:  local.Follow.ScanInterval.Milliseconds(),
					CheckIntervalMs: local.Follow.CheckInterval.Milliseconds(),
					UpdatedAt:       now,
				})
			},
		},
		{
			group:  config.LegacyGroupScheduledFetch,
			exists: func() (bool, error) { return q.HasScheduledFetchSettings(ctx) },
			insert: func(now time.Time) error {
				return q.InsertScheduledFetchSettingsIfMissing(ctx, dao.InsertScheduledFetchSettingsIfMissingParams{
					IntervalMs: local.ScheduledFetch.Interval.Milliseconds(),
					WindowMs:   local.ScheduledFetch.Window.Milliseconds(),
					UpdatedAt:  now,
				})
			},
		},
		{
			group:  config.LegacyGroupSourceBilibili,
			exists: func() (bool, error) { return q.HasSourceBilibiliSettings(ctx) },
			insert: func(now time.Time) error {
				b := local.Sources.Bilibili
				return q.InsertSourceBilibiliSettingsIfMissing(ctx, dao.InsertSourceBilibiliSettingsIfMissingParams{
					Sessdata:          b.Sessdata,
					RequestsPerSecond: b.RequestsPerSecond,
					Burst:             int32(b.Burst),
					FetchConcurrency:  int32(b.FetchConcurrency),
					RequestTimeoutMs:  b.RequestTimeout.Milliseconds(),
					UpdatedAt:         now,
				})
			},
		},
		{
			group:  config.LegacyGroupSourceBahamut,
			exists: func() (bool, error) { return q.HasSourceBahamutSettings(ctx) },
			insert: func(now time.Time) error {
				b := local.Sources.Bahamut
				return q.InsertSourceBahamutSettingsIfMissing(ctx, dao.InsertSourceBahamutSettingsIfMissingParams{
					RequestsPerSecond: b.RequestsPerSecond,
					Burst:             int32(b.Burst),
					RequestTimeoutMs:  b.RequestTimeout.Milliseconds(),
					Proxy:             b.Proxy,
					UpdatedAt:         now,
				})
			},
		},
		{
			group:  config.LegacyGroupSourceAnimeko,
			exists: func() (bool, error) { return q.HasSourceAnimekoSettings(ctx) },
			insert: func(now time.Time) error {
				a := local.Sources.Animeko
				return q.InsertSourceAnimekoSettingsIfMissing(ctx, dao.InsertSourceAnimekoSettingsIfMissingParams{
					BaseUrl:     a.BaseURL,
					RateLimitMs: a.RateLimit.Milliseconds(),
					Proxy:       a.Proxy,
					UpdatedAt:   now,
				})
			},
		},
		{
			group:  config.LegacyGroupSourceDandanplay,
			exists: func() (bool, error) { return q.HasSourceDandanplaySettings(ctx) },
			insert: func(now time.Time) error {
				d := local.Sources.Dandanplay
				return q.InsertSourceDandanplaySettingsIfMissing(ctx, dao.InsertSourceDandanplaySettingsIfMissingParams{
					AppID:       d.AppID,
					AppSecret:   d.AppSecret,
					WithRelated: d.WithRelated,
					BaseUrl:     d.BaseURL,
					RateLimitMs: d.RateLimit.Milliseconds(),
					Proxy:       d.Proxy,
					UpdatedAt:   now,
				})
			},
		},
		{
			group:  config.LegacyGroupDanmakuFile,
			exists: func() (bool, error) { return q.HasDanmakuFileSettings(ctx) },
			insert: func(now time.Time) error {
				df := local.DanmakuFile
				return q.InsertDanmakuFileSettingsIfMissing(ctx, dao.InsertDanmakuFileSettingsIfMissingParams{
					MaxFiles:          int32(df.MaxFiles),
					MaxFileMb:         df.MaxFileMB,
					MaxUploadMb:       df.MaxUploadMB,
					SeasonMaxFiles:    int32(df.SeasonMaxFiles),
					SeasonMaxUploadMb: df.SeasonMaxUploadMB,
					UpdatedAt:         now,
				})
			},
		},
	}

	// 先逐组检查存在性并对所有缺行组完成规整与校验，避免因靠后组的非法旧配置留下半迁移状态。
	pending := make([]groupStep, 0, len(steps))
	var residualGroups []string
	for _, step := range steps {
		has, err := step.exists()
		if err != nil {
			return Snapshot{}, fmt.Errorf("check %s settings existence: %w", step.group, err)
		}
		if has {
			if local.Legacy.HasResidual(step.group) {
				residualGroups = append(residualGroups, string(step.group))
			}
			continue
		}
		if err := local.ValidateLegacyGroup(step.group); err != nil {
			return Snapshot{}, fmt.Errorf("bootstrap %s settings: %w", step.group, err)
		}
		pending = append(pending, step)
	}

	now := time.Now()

	// 兜底确保 ch_convert_settings 存在默认行，已有策略原样保留。
	if err := q.InsertChConvertSettingsIfMissing(ctx, dao.InsertChConvertSettingsIfMissingParams{
		Mode:      string(chconvert.PolicyFollow),
		UpdatedAt: now,
	}); err != nil {
		return Snapshot{}, fmt.Errorf("bootstrap ch_convert_settings: %w", err)
	}

	for _, step := range pending {
		if err := step.insert(now); err != nil {
			return Snapshot{}, fmt.Errorf("bootstrap %s settings: %w", step.group, err)
		}
	}

	if len(residualGroups) > 0 && log != nil {
		log.Warn(
			"legacy business config ignored because settings already exist in database; remove them from config file or environment variables",
			"groups", residualGroups,
		)
	}

	snap, err := loadSnapshot(ctx, q)
	if err != nil {
		return Snapshot{}, fmt.Errorf("load initial settings snapshot: %w", err)
	}
	return cloneSnapshot(snap), nil
}

// insertCatalogSourceIfMissing 在目录源事务级咨询锁下原子初始化主表与子表，
// 确保多实例并发启动（即便各自携带不同目录源形态）也严格维持主子表 1:1 约束且零冲突。
func insertCatalogSourceIfMissing(ctx context.Context, pool *pgxpool.Pool, queries *dao.Queries, cfg *config.Config, now time.Time) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := database.AdvisoryLock(ctx, tx, database.LockExclusive, database.NewLockKey(database.LockCatalogSource)); err != nil {
			return err
		}
		q := queries.WithTx(tx)
		has, err := q.HasCatalogSourceSettings(ctx)
		if err != nil {
			return fmt.Errorf("check catalog_source settings existence: %w", err)
		}
		if has {
			return nil
		}
		if err := q.InsertCatalogSourceSettingsIfMissing(ctx, dao.InsertCatalogSourceSettingsIfMissingParams{
			Kind:      cfg.CatalogSource.Kind,
			UpdatedAt: now,
		}); err != nil {
			return fmt.Errorf("bootstrap catalog_source_settings: %w", err)
		}
		if cfg.CatalogSource.Kind == config.KindJellyfin {
			jf := cfg.CatalogSource.Jellyfin
			if err := q.InsertCatalogSourceJellyfinSettingsIfMissing(ctx, dao.InsertCatalogSourceJellyfinSettingsIfMissingParams{
				Url:             jf.URL,
				PublicUrl:       jf.PublicURL,
				ApiKey:          jf.APIKey,
				Libraries:       jf.Libraries,
				ListTimeoutMs:   jf.ListTimeout.Milliseconds(),
				PosterTimeoutMs: jf.PosterTimeout.Milliseconds(),
				UpdatedAt:       now,
			}); err != nil {
				return fmt.Errorf("bootstrap catalog_source_jellyfin_settings: %w", err)
			}
		}
		return nil
	})
}
