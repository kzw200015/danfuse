package service

import (
	"context"
	"fmt"
	"slices"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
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
func (s *Service) Sync() config.Sync {
	return s.cache.Load().Sync
}

// Follow 无锁同步读取当前季绑定追更设置。
func (s *Service) Follow() config.Follow {
	return s.cache.Load().Follow
}

// ScheduledFetch 无锁同步读取当前定时拉取设置。
func (s *Service) ScheduledFetch() config.ScheduledFetch {
	return s.cache.Load().ScheduledFetch
}

// DanmakuFile 无锁同步读取当前弹幕文件上传上限设置。
func (s *Service) DanmakuFile() config.DanmakuFile {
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
	for attempt := range 2 {
		gen := s.writeGen.Load()
		next, err := loadSnapshot(ctx, s.q)
		if err != nil {
			return Snapshot{}, err
		}

		s.cacheMu.Lock()
		if s.writeGen.Load() != gen {
			s.cacheMu.Unlock()
			if attempt == 0 {
				continue
			}
			// 连续两次都遇到并发本机写入：保留更新后的内存缓存，直接返回当前已生效快照。
			return s.Current(), nil
		}
		changed := s.storeSnapshotLocked(next)
		s.cacheMu.Unlock()

		s.notifyGroups(changed)
		return cloneSnapshot(next), nil
	}
	return s.Current(), nil
}

func loadCatalogSource(ctx context.Context, q *dao.Queries) (config.CatalogSource, error) {
	row, err := q.GetCatalogSourceSettings(ctx)
	if err != nil {
		return config.CatalogSource{}, fmt.Errorf("get catalog_source_settings: %w", err)
	}
	return mapCatalogSource(
		row.Kind,
		row.JellyfinUrl,
		row.JellyfinPublicUrl,
		row.JellyfinApiKey,
		row.JellyfinLibraries,
		row.JellyfinListTimeoutMs,
		row.JellyfinPosterTimeoutMs,
	)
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
	catalogSource, err := mapCatalogSource(
		row.CatalogSourceKind,
		row.JellyfinUrl,
		row.JellyfinPublicUrl,
		row.JellyfinApiKey,
		row.JellyfinLibraries,
		row.JellyfinListTimeoutMs,
		row.JellyfinPosterTimeoutMs,
	)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{
		ChConvert:     policy,
		Dandanplay:    config.Dandanplay{Token: row.DandanplayToken},
		CatalogSource: catalogSource,
		Sync: config.Sync{
			Interval: millisToDuration(row.SyncIntervalMs),
			KeepRuns: row.SyncKeepRuns,
		},
		Follow: config.Follow{
			ScanInterval:  millisToDuration(row.FollowScanIntervalMs),
			CheckInterval: millisToDuration(row.FollowCheckIntervalMs),
		},
		ScheduledFetch: config.ScheduledFetch{
			Interval: millisToDuration(row.ScheduledFetchIntervalMs),
			Window:   millisToDuration(row.ScheduledFetchWindowMs),
		},
		DanmakuFile: config.DanmakuFile{
			MaxFiles:          int(row.DanmakuFileMaxFiles),
			MaxFileMB:         row.DanmakuFileMaxFileMb,
			MaxUploadMB:       row.DanmakuFileMaxUploadMb,
			SeasonMaxFiles:    int(row.DanmakuFileSeasonMaxFiles),
			SeasonMaxUploadMB: row.DanmakuFileSeasonMaxUploadMb,
		},
		Sources: config.Sources{
			Bilibili: config.Bilibili{
				Sessdata:          row.BilibiliSessdata,
				RequestsPerSecond: row.BilibiliRequestsPerSecond,
				Burst:             int(row.BilibiliBurst),
				FetchConcurrency:  int(row.BilibiliFetchConcurrency),
				RequestTimeout:    millisToDuration(row.BilibiliRequestTimeoutMs),
			},
			Bahamut: config.Bahamut{
				RequestsPerSecond: row.BahamutRequestsPerSecond,
				Burst:             int(row.BahamutBurst),
				RequestTimeout:    millisToDuration(row.BahamutRequestTimeoutMs),
				Proxy:             row.BahamutProxy,
			},
			Animeko: config.Animeko{
				BaseURL:   row.AnimekoBaseUrl,
				RateLimit: millisToDuration(row.AnimekoRateLimitMs),
				Proxy:     row.AnimekoProxy,
			},
			Dandanplay: config.DandanplaySource{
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

func mapCatalogSource(
	kind string,
	url, publicURL, apiKey *string,
	libraries []string,
	listTimeoutMs, posterTimeoutMs *int64,
) (config.CatalogSource, error) {
	switch kind {
	case "":
		return config.CatalogSource{}, nil
	case config.KindJellyfin:
		if url == nil || publicURL == nil || apiKey == nil || listTimeoutMs == nil || posterTimeoutMs == nil {
			return config.CatalogSource{}, fmt.Errorf("catalog_source_jellyfin_settings row missing for kind %q", kind)
		}
		libs := slices.Clone(libraries)
		if libs == nil {
			libs = []string{}
		}
		return config.CatalogSource{
			Kind: kind,
			Jellyfin: config.Jellyfin{
				URL:           *url,
				PublicURL:     *publicURL,
				APIKey:        *apiKey,
				Libraries:     libs,
				ListTimeout:   millisToDuration(*listTimeoutMs),
				PosterTimeout: millisToDuration(*posterTimeoutMs),
			},
		}, nil
	default:
		return config.CatalogSource{}, fmt.Errorf("unsupported stored catalog_source kind: %q", kind)
	}
}
