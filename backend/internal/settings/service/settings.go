package service

import (
	"context"
	"fmt"
	"slices"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// ChConvertPolicy 无锁同步读取当前简繁转换策略。
func (s *Service) ChConvertPolicy() chconvert.Policy {
	return s.cache.Load().ChConvert
}

// DandanplayToken 无锁同步读取当前弹弹 API 访问令牌（空串表示未启用令牌）。
func (s *Service) DandanplayToken() string {
	return s.cache.Load().Dandanplay.Token
}

// CatalogSource 无锁同步读取当前目录源配置（Kind 为空串表示未启用目录源）。
func (s *Service) CatalogSource() config.CatalogSource {
	cs := s.cache.Load().CatalogSource
	if cs.Kind == config.KindJellyfin {
		cs.Jellyfin.Libraries = slices.Clone(cs.Jellyfin.Libraries)
	}
	return cs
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

// SourceBilibili 无锁同步读取 B 站远端弹幕源设置。
func (s *Service) SourceBilibili() config.Bilibili {
	return s.cache.Load().Sources.Bilibili
}

// SourceBahamut 无锁同步读取动画疯远端弹幕源设置。
func (s *Service) SourceBahamut() config.Bahamut {
	return s.cache.Load().Sources.Bahamut
}

// SourceAnimeko 无锁同步读取 Animeko 远端弹幕源设置。
func (s *Service) SourceAnimeko() config.Animeko {
	return s.cache.Load().Sources.Animeko
}

// SourceDandanplay 无锁同步读取弹弹play 远端弹幕源设置。
func (s *Service) SourceDandanplay() config.DandanplaySource {
	return s.cache.Load().Sources.Dandanplay
}

// Refresh 重读数据库并按组 diff 更新内存快照、同步触发变化组通知。
// 查库失败时保留上次成功快照不动并返回错误。
func (s *Service) Refresh(ctx context.Context) error {
	_, err := s.Snapshot(ctx)
	return err
}

// Snapshot 直接从数据库读取全部 12 张系统设置表（供 GET /api/settings 永远返回真值），
// 同时将最新快照同步进本机内存缓存并对真正发生变化的组触发订阅通知。
func (s *Service) Snapshot(ctx context.Context) (Snapshot, error) {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()

	next, err := loadSnapshot(ctx, s.q)
	if err != nil {
		return Snapshot{}, err
	}
	s.applySnapshotLocked(next)
	return cloneSnapshot(next), nil
}

func loadChConvertPolicy(ctx context.Context, q *dao.Queries) (chconvert.Policy, error) {
	row, err := q.GetChConvertSettings(ctx)
	if err != nil {
		return "", fmt.Errorf("get ch_convert_settings: %w", err)
	}
	policy, ok := chconvert.ParsePolicy(row.Mode)
	if !ok {
		return "", fmt.Errorf("invalid stored ch_convert mode: %q", row.Mode)
	}
	return policy, nil
}

func loadDandanplayToken(ctx context.Context, q *dao.Queries) (string, error) {
	row, err := q.GetDandanplaySettings(ctx)
	if err != nil {
		return "", fmt.Errorf("get dandanplay_settings: %w", err)
	}
	return row.Token, nil
}

func loadCatalogSource(ctx context.Context, q *dao.Queries) (config.CatalogSource, error) {
	row, err := q.GetCatalogSourceSettings(ctx)
	if err != nil {
		return config.CatalogSource{}, fmt.Errorf("get catalog_source_settings: %w", err)
	}
	switch row.Kind {
	case "":
		return config.CatalogSource{}, nil
	case config.KindJellyfin:
		if row.JellyfinUrl == nil || row.JellyfinPublicUrl == nil || row.JellyfinApiKey == nil ||
			row.JellyfinListTimeoutMs == nil || row.JellyfinPosterTimeoutMs == nil {
			return config.CatalogSource{}, fmt.Errorf("catalog_source_jellyfin_settings row missing for kind %q", row.Kind)
		}
		libraries := slices.Clone(row.JellyfinLibraries)
		if libraries == nil {
			libraries = []string{}
		}
		return config.CatalogSource{
			Kind: row.Kind,
			Jellyfin: config.Jellyfin{
				URL:           *row.JellyfinUrl,
				PublicURL:     *row.JellyfinPublicUrl,
				APIKey:        *row.JellyfinApiKey,
				Libraries:     libraries,
				ListTimeout:   millisToDuration(*row.JellyfinListTimeoutMs),
				PosterTimeout: millisToDuration(*row.JellyfinPosterTimeoutMs),
			},
		}, nil
	default:
		return config.CatalogSource{}, fmt.Errorf("unsupported stored catalog_source kind: %q", row.Kind)
	}
}

func loadSync(ctx context.Context, q *dao.Queries) (config.Sync, error) {
	row, err := q.GetSyncSettings(ctx)
	if err != nil {
		return config.Sync{}, fmt.Errorf("get sync_settings: %w", err)
	}
	return config.Sync{
		Interval: millisToDuration(row.IntervalMs),
		KeepRuns: row.KeepRuns,
	}, nil
}

func loadFollow(ctx context.Context, q *dao.Queries) (config.Follow, error) {
	row, err := q.GetFollowSettings(ctx)
	if err != nil {
		return config.Follow{}, fmt.Errorf("get follow_settings: %w", err)
	}
	return config.Follow{
		ScanInterval:  millisToDuration(row.ScanIntervalMs),
		CheckInterval: millisToDuration(row.CheckIntervalMs),
	}, nil
}

func loadScheduledFetch(ctx context.Context, q *dao.Queries) (config.ScheduledFetch, error) {
	row, err := q.GetScheduledFetchSettings(ctx)
	if err != nil {
		return config.ScheduledFetch{}, fmt.Errorf("get scheduled_fetch_settings: %w", err)
	}
	return config.ScheduledFetch{
		Interval: millisToDuration(row.IntervalMs),
		Window:   millisToDuration(row.WindowMs),
	}, nil
}

func loadDanmakuFile(ctx context.Context, q *dao.Queries) (config.DanmakuFile, error) {
	row, err := q.GetDanmakuFileSettings(ctx)
	if err != nil {
		return config.DanmakuFile{}, fmt.Errorf("get danmaku_file_settings: %w", err)
	}
	return config.DanmakuFile{
		MaxFiles:          int(row.MaxFiles),
		MaxFileMB:         row.MaxFileMb,
		MaxUploadMB:       row.MaxUploadMb,
		SeasonMaxFiles:    int(row.SeasonMaxFiles),
		SeasonMaxUploadMB: row.SeasonMaxUploadMb,
	}, nil
}

func loadSourceBilibili(ctx context.Context, q *dao.Queries) (config.Bilibili, error) {
	row, err := q.GetSourceBilibiliSettings(ctx)
	if err != nil {
		return config.Bilibili{}, fmt.Errorf("get source_bilibili_settings: %w", err)
	}
	return config.Bilibili{
		Sessdata:          row.Sessdata,
		RequestsPerSecond: row.RequestsPerSecond,
		Burst:             int(row.Burst),
		FetchConcurrency:  int(row.FetchConcurrency),
		RequestTimeout:    millisToDuration(row.RequestTimeoutMs),
	}, nil
}

func loadSourceBahamut(ctx context.Context, q *dao.Queries) (config.Bahamut, error) {
	row, err := q.GetSourceBahamutSettings(ctx)
	if err != nil {
		return config.Bahamut{}, fmt.Errorf("get source_bahamut_settings: %w", err)
	}
	return config.Bahamut{
		RequestsPerSecond: row.RequestsPerSecond,
		Burst:             int(row.Burst),
		RequestTimeout:    millisToDuration(row.RequestTimeoutMs),
		Proxy:             row.Proxy,
	}, nil
}

func loadSourceAnimeko(ctx context.Context, q *dao.Queries) (config.Animeko, error) {
	row, err := q.GetSourceAnimekoSettings(ctx)
	if err != nil {
		return config.Animeko{}, fmt.Errorf("get source_animeko_settings: %w", err)
	}
	return config.Animeko{
		BaseURL:   row.BaseUrl,
		RateLimit: millisToDuration(row.RateLimitMs),
		Proxy:     row.Proxy,
	}, nil
}

func loadSourceDandanplay(ctx context.Context, q *dao.Queries) (config.DandanplaySource, error) {
	row, err := q.GetSourceDandanplaySettings(ctx)
	if err != nil {
		return config.DandanplaySource{}, fmt.Errorf("get source_dandanplay_settings: %w", err)
	}
	return config.DandanplaySource{
		AppID:       row.AppID,
		AppSecret:   row.AppSecret,
		WithRelated: row.WithRelated,
		BaseURL:     row.BaseUrl,
		RateLimit:   millisToDuration(row.RateLimitMs),
		Proxy:       row.Proxy,
	}, nil
}

func loadSnapshot(ctx context.Context, q *dao.Queries) (Snapshot, error) {
	chConvert, err := loadChConvertPolicy(ctx, q)
	if err != nil {
		return Snapshot{}, err
	}
	token, err := loadDandanplayToken(ctx, q)
	if err != nil {
		return Snapshot{}, err
	}
	catalogSource, err := loadCatalogSource(ctx, q)
	if err != nil {
		return Snapshot{}, err
	}
	syncCfg, err := loadSync(ctx, q)
	if err != nil {
		return Snapshot{}, err
	}
	followCfg, err := loadFollow(ctx, q)
	if err != nil {
		return Snapshot{}, err
	}
	scheduledFetchCfg, err := loadScheduledFetch(ctx, q)
	if err != nil {
		return Snapshot{}, err
	}
	danmakuFileCfg, err := loadDanmakuFile(ctx, q)
	if err != nil {
		return Snapshot{}, err
	}
	bili, err := loadSourceBilibili(ctx, q)
	if err != nil {
		return Snapshot{}, err
	}
	bahamut, err := loadSourceBahamut(ctx, q)
	if err != nil {
		return Snapshot{}, err
	}
	animeko, err := loadSourceAnimeko(ctx, q)
	if err != nil {
		return Snapshot{}, err
	}
	dandanplay, err := loadSourceDandanplay(ctx, q)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{
		ChConvert:      chConvert,
		Dandanplay:     config.Dandanplay{Token: token},
		CatalogSource:  catalogSource,
		Sync:           syncCfg,
		Follow:         followCfg,
		ScheduledFetch: scheduledFetchCfg,
		DanmakuFile:    danmakuFileCfg,
		Sources: config.Sources{
			Bilibili:   bili,
			Bahamut:    bahamut,
			Animeko:    animeko,
			Dandanplay: dandanplay,
		},
	}, nil
}
