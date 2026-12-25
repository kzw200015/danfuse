package service

import (
	"context"
	"fmt"
	"slices"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// ChConvert 无锁同步读取当前简繁转换默认策略。
func (s *Service) ChConvert() chconvert.Policy {
	return s.cache.Load().ChConvert
}

// DandanplayToken 无锁同步读取当前弹弹 API 访问令牌（空串表示未启用令牌）。
func (s *Service) DandanplayToken() string {
	return s.cache.Load().Dandanplay.Token
}

// Sync 无锁同步读取当前定时同步设置。
func (s *Service) Sync() settings.Sync {
	return s.cache.Load().Sync
}

// Follow 无锁同步读取当前季绑定追更设置。
func (s *Service) Follow() settings.Follow {
	return s.cache.Load().Follow
}

// ScheduledFetch 无锁同步读取当前定时拉取设置。
func (s *Service) ScheduledFetch() settings.ScheduledFetch {
	return s.cache.Load().ScheduledFetch
}

// DanmakuFile 无锁同步读取当前弹幕文件上传上限设置。
func (s *Service) DanmakuFile() settings.DanmakuFile {
	return s.cache.Load().DanmakuFile
}

// Refresh 重读数据库并按组 diff 更新内存快照、锁外同步触发变化组通知。
// 查库失败时保留上次成功快照不动并返回错误。
func (s *Service) Refresh(ctx context.Context) error {
	_, err := s.Snapshot(ctx)
	return err
}

// Snapshot 在锁外通过单条 SQL 直接从数据库读取全部 12 张系统设置表（供 GET /api/settings 返回最新真值），
// 再以 writeGen 乐观校验将最新快照同步进本机内存缓存并在锁外对变化组触发通知。
// 若读库期间正好有本机写完成（writeGen 递增），自动重读一次以确保不以旧快照覆盖新写入。
func (s *Service) Snapshot(ctx context.Context) (Snapshot, error) {
	for range 2 {
		gen := s.writeGen.Load()
		next, err := loadSnapshot(ctx, s.q)
		if err != nil {
			return Snapshot{}, err
		}

		s.cacheMu.Lock()
		if s.writeGen.Load() != gen {
			s.cacheMu.Unlock()
			continue
		}
		changed := s.storeSnapshotLocked(next)
		s.cacheMu.Unlock()

		s.notifyGroups(changed)
		return next, nil
	}
	// 连续两次都遇到并发本机写入：保留更新后的内存缓存，直接返回当前已生效快照。
	return s.Current(), nil
}

func loadSnapshot(ctx context.Context, q *dao.Queries) (Snapshot, error) {
	row, err := q.GetAllSettings(ctx)
	if err != nil {
		return Snapshot{}, fmt.Errorf("get all settings: %w", err)
	}
	policy, ok := chconvert.ParsePolicy(row.ChConvertMode)
	if !ok {
		return Snapshot{}, fmt.Errorf("invalid stored ch_convert mode: %q", row.ChConvertMode)
	}
	catalogSource, err := mapCatalogSource(row)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{
		ChConvert:     policy,
		Dandanplay:    settings.Dandanplay{Token: row.DandanplayToken},
		CatalogSource: catalogSource,
		Sync: settings.Sync{
			Interval: millisToDuration(row.SyncIntervalMs),
			KeepRuns: row.SyncKeepRuns,
		},
		Follow: settings.Follow{
			ScanInterval:  millisToDuration(row.FollowScanIntervalMs),
			CheckInterval: millisToDuration(row.FollowCheckIntervalMs),
		},
		ScheduledFetch: settings.ScheduledFetch{
			Interval: millisToDuration(row.ScheduledFetchIntervalMs),
			Window:   millisToDuration(row.ScheduledFetchWindowMs),
		},
		DanmakuFile: settings.DanmakuFile{
			MaxFiles:          int(row.DanmakuFileMaxFiles),
			MaxFileMB:         row.DanmakuFileMaxFileMb,
			MaxUploadMB:       row.DanmakuFileMaxUploadMb,
			SeasonMaxFiles:    int(row.DanmakuFileSeasonMaxFiles),
			SeasonMaxUploadMB: row.DanmakuFileSeasonMaxUploadMb,
		},
		Sources: settings.Sources{
			Bilibili: settings.Bilibili{
				Sessdata:          row.BilibiliSessdata,
				RequestsPerSecond: row.BilibiliRequestsPerSecond,
				Burst:             int(row.BilibiliBurst),
				FetchConcurrency:  int(row.BilibiliFetchConcurrency),
				RequestTimeout:    millisToDuration(row.BilibiliRequestTimeoutMs),
			},
			Bahamut: settings.Bahamut{
				RequestsPerSecond: row.BahamutRequestsPerSecond,
				Burst:             int(row.BahamutBurst),
				RequestTimeout:    millisToDuration(row.BahamutRequestTimeoutMs),
				Proxy:             row.BahamutProxy,
			},
			Animeko: settings.Animeko{
				BaseURL:   row.AnimekoBaseUrl,
				RateLimit: millisToDuration(row.AnimekoRateLimitMs),
				Proxy:     row.AnimekoProxy,
			},
			Dandanplay: settings.DandanplaySource{
				AppID:       row.DandanplaySourceAppID,
				AppSecret:   row.DandanplaySourceAppSecret,
				WithRelated: row.DandanplaySourceWithRelated,
				BaseURL:     row.DandanplaySourceBaseUrl,
				RateLimit:   millisToDuration(row.DandanplaySourceRateLimitMs),
				Proxy:       row.DandanplaySourceProxy,
			},
		},
	}, nil
}

func mapCatalogSource(row dao.GetAllSettingsRow) (settings.CatalogSource, error) {
	switch row.CatalogSourceKind {
	case "":
		return settings.CatalogSource{}, nil
	case settings.KindJellyfin:
		if row.JellyfinUrl == nil || row.JellyfinPublicUrl == nil || row.JellyfinApiKey == nil || row.JellyfinListTimeoutMs == nil || row.JellyfinPosterTimeoutMs == nil {
			return settings.CatalogSource{}, fmt.Errorf("catalog_source_jellyfin_settings row missing for kind %q", row.CatalogSourceKind)
		}
		libs := slices.Clone(row.JellyfinLibraries)
		if libs == nil {
			libs = []string{}
		}
		return settings.CatalogSource{
			Kind: row.CatalogSourceKind,
			Jellyfin: settings.Jellyfin{
				URL:           *row.JellyfinUrl,
				PublicURL:     *row.JellyfinPublicUrl,
				APIKey:        *row.JellyfinApiKey,
				Libraries:     libs,
				ListTimeout:   millisToDuration(*row.JellyfinListTimeoutMs),
				PosterTimeout: millisToDuration(*row.JellyfinPosterTimeoutMs),
			},
		}, nil
	default:
		return settings.CatalogSource{}, fmt.Errorf("unsupported stored catalog_source kind: %q", row.CatalogSourceKind)
	}
}
