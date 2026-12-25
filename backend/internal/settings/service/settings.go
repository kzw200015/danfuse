package service

import (
	"context"
	"fmt"
	"slices"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
)

// ChConvertPolicy 实时读取当前简繁转换策略。
func (s *Service) ChConvertPolicy(ctx context.Context) (chconvert.Policy, error) {
	row, err := s.q.GetChConvertSettings(ctx)
	if err != nil {
		return "", fmt.Errorf("get ch_convert_settings: %w", err)
	}
	policy, ok := chconvert.ParsePolicy(row.Mode)
	if !ok {
		return "", fmt.Errorf("invalid stored ch_convert mode: %q", row.Mode)
	}
	return policy, nil
}

// DandanplayToken 实时读取当前弹弹 API 访问令牌（空串表示未启用令牌）。
func (s *Service) DandanplayToken(ctx context.Context) (string, error) {
	row, err := s.q.GetDandanplaySettings(ctx)
	if err != nil {
		return "", fmt.Errorf("get dandanplay_settings: %w", err)
	}
	return row.Token, nil
}

// CatalogSource 实时读取当前目录源配置（Kind 为空串表示未启用目录源）。
func (s *Service) CatalogSource(ctx context.Context) (config.CatalogSource, error) {
	row, err := s.q.GetCatalogSourceSettings(ctx)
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

// Sync 实时读取当前定时同步设置。
func (s *Service) Sync(ctx context.Context) (config.Sync, error) {
	row, err := s.q.GetSyncSettings(ctx)
	if err != nil {
		return config.Sync{}, fmt.Errorf("get sync_settings: %w", err)
	}
	return config.Sync{
		Interval: millisToDuration(row.IntervalMs),
		KeepRuns: row.KeepRuns,
	}, nil
}

// Follow 实时读取当前季绑定追更设置。
func (s *Service) Follow(ctx context.Context) (config.Follow, error) {
	row, err := s.q.GetFollowSettings(ctx)
	if err != nil {
		return config.Follow{}, fmt.Errorf("get follow_settings: %w", err)
	}
	return config.Follow{
		ScanInterval:  millisToDuration(row.ScanIntervalMs),
		CheckInterval: millisToDuration(row.CheckIntervalMs),
	}, nil
}

// ScheduledFetch 实时读取当前定时拉取设置。
func (s *Service) ScheduledFetch(ctx context.Context) (config.ScheduledFetch, error) {
	row, err := s.q.GetScheduledFetchSettings(ctx)
	if err != nil {
		return config.ScheduledFetch{}, fmt.Errorf("get scheduled_fetch_settings: %w", err)
	}
	return config.ScheduledFetch{
		Interval: millisToDuration(row.IntervalMs),
		Window:   millisToDuration(row.WindowMs),
	}, nil
}

// DanmakuFile 实时读取当前弹幕文件上传上限设置。
func (s *Service) DanmakuFile(ctx context.Context) (config.DanmakuFile, error) {
	row, err := s.q.GetDanmakuFileSettings(ctx)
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

// SourceBilibili 实时读取 B 站远端弹幕源设置。
func (s *Service) SourceBilibili(ctx context.Context) (config.Bilibili, error) {
	row, err := s.q.GetSourceBilibiliSettings(ctx)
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

// SourceBahamut 实时读取动画疯远端弹幕源设置。
func (s *Service) SourceBahamut(ctx context.Context) (config.Bahamut, error) {
	row, err := s.q.GetSourceBahamutSettings(ctx)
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

// SourceAnimeko 实时读取 Animeko 远端弹幕源设置。
func (s *Service) SourceAnimeko(ctx context.Context) (config.Animeko, error) {
	row, err := s.q.GetSourceAnimekoSettings(ctx)
	if err != nil {
		return config.Animeko{}, fmt.Errorf("get source_animeko_settings: %w", err)
	}
	return config.Animeko{
		BaseURL:   row.BaseUrl,
		RateLimit: millisToDuration(row.RateLimitMs),
		Proxy:     row.Proxy,
	}, nil
}

// SourceDandanplay 实时读取弹弹play 远端弹幕源设置。
func (s *Service) SourceDandanplay(ctx context.Context) (config.DandanplaySource, error) {
	row, err := s.q.GetSourceDandanplaySettings(ctx)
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

// Snapshot 实时读取全部 12 组系统设置。
func (s *Service) Snapshot(ctx context.Context) (Snapshot, error) {
	chConvert, err := s.ChConvertPolicy(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	token, err := s.DandanplayToken(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	catalogSource, err := s.CatalogSource(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	syncCfg, err := s.Sync(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	followCfg, err := s.Follow(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	scheduledFetchCfg, err := s.ScheduledFetch(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	danmakuFileCfg, err := s.DanmakuFile(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	bili, err := s.SourceBilibili(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	bahamut, err := s.SourceBahamut(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	animeko, err := s.SourceAnimeko(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	dandanplay, err := s.SourceDandanplay(ctx)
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
