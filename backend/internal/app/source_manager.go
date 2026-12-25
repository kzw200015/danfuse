package app

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/source/animeko"
	"github.com/kzw200015/danfuse/backend/internal/source/bahamut"
	"github.com/kzw200015/danfuse/backend/internal/source/bilibili"
	"github.com/kzw200015/danfuse/backend/internal/source/dandanplay"
)

const (
	sourceIDBilibili   = "bilibili"
	sourceIDBahamut    = "bahamut"
	sourceIDAnimeko    = "animeko"
	sourceIDDandanplay = "dandanplay"
)

// sourceSettingsReader 动态源适配器管理器按源读取实时配置所需的最小接口（*settingssvc.Service 直接满足）。
type sourceSettingsReader interface {
	SourceBilibili(ctx context.Context) (config.Bilibili, error)
	SourceBahamut(ctx context.Context) (config.Bahamut, error)
	SourceAnimeko(ctx context.Context) (config.Animeko, error)
	SourceDandanplay(ctx context.Context) (config.DandanplaySource, error)
}

// idleConnectionCloser 支持释放旧 HTTP 连接池空闲连接的源适配器（不影响在途请求）。
type idleConnectionCloser interface {
	CloseIdleConnections()
}

var (
	_ idleConnectionCloser = (*bilibili.Adapter)(nil)
	_ idleConnectionCloser = (*bahamut.Adapter)(nil)
	_ idleConnectionCloser = (*animeko.Adapter)(nil)
	_ idleConnectionCloser = (*dandanplay.Adapter)(nil)
)

// SourceAdapterFactory 四个远端弹幕源适配器的构造工厂；测试可替换任一字段以注入带构造计数的假适配器。
type SourceAdapterFactory struct {
	NewBilibili   func(config.Bilibili, *slog.Logger) source.Adapter
	NewBahamut    func(config.Bahamut, *slog.Logger) source.Adapter
	NewAnimeko    func(config.Animeko, *slog.Logger) source.Adapter
	NewDandanplay func(config.DandanplaySource, *slog.Logger) source.Adapter
}

func defaultSourceAdapterFactory() SourceAdapterFactory {
	return SourceAdapterFactory{
		NewBilibili:   func(cfg config.Bilibili, log *slog.Logger) source.Adapter { return bilibili.New(cfg, log) },
		NewBahamut:    func(cfg config.Bahamut, log *slog.Logger) source.Adapter { return bahamut.New(cfg, log) },
		NewAnimeko:    func(cfg config.Animeko, log *slog.Logger) source.Adapter { return animeko.New(cfg, log) },
		NewDandanplay: func(cfg config.DandanplaySource, log *slog.Logger) source.Adapter { return dandanplay.New(cfg, log) },
	}
}

func (f SourceAdapterFactory) withDefaults() SourceAdapterFactory {
	defaults := defaultSourceAdapterFactory()
	if f.NewBilibili == nil {
		f.NewBilibili = defaults.NewBilibili
	}
	if f.NewBahamut == nil {
		f.NewBahamut = defaults.NewBahamut
	}
	if f.NewAnimeko == nil {
		f.NewAnimeko = defaults.NewAnimeko
	}
	if f.NewDandanplay == nil {
		f.NewDandanplay = defaults.NewDandanplay
	}
	return f
}

// managedSourceSlot 单个远端弹幕源的惰性重建槽位：
// 每次使用时在锁外实时查库并与上次构造配置结构体值比较；配置未变复用原实例（保留令牌桶、连接池与 AuthTracker），
// 配置变更时在写锁下原子重建并替换，锁外调用旧实例的 CloseIdleConnections() 释放空闲连接，在途请求持旧引用平稳完成。
type managedSourceSlot[C comparable] struct {
	mu      sync.RWMutex
	ready   bool
	gen     uint64
	cfg     C
	adapter source.Adapter
	load    func(context.Context) (C, error)
	build   func(C) source.Adapter
}

func (s *managedSourceSlot[C]) get(ctx context.Context) (source.Adapter, error) {
	for {
		s.mu.RLock()
		seenGen := s.gen
		s.mu.RUnlock()

		cfg, err := s.load(ctx)
		if err != nil {
			return nil, err
		}

		s.mu.RLock()
		if s.ready && s.cfg == cfg {
			a := s.adapter
			s.mu.RUnlock()
			return a, nil
		}
		s.mu.RUnlock()

		s.mu.Lock()
		if s.ready && s.cfg == cfg {
			a := s.adapter
			s.mu.Unlock()
			return a, nil
		}
		if s.gen != seenGen {
			// 查库期间其他 goroutine 已完成一次重建，放弃本次可能陈旧的快照，重新读库比对
			s.mu.Unlock()
			continue
		}
		next := s.build(cfg)
		old := s.adapter
		s.cfg = cfg
		s.adapter = next
		s.ready = true
		s.gen++
		s.mu.Unlock()

		if old != nil {
			if closer, ok := old.(idleConnectionCloser); ok {
				closer.CloseIdleConnections()
			}
		}
		return next, nil
	}
}

// sourceManager 按源独立管理四个远端弹幕源适配器的生命周期，实现 source.Provider 供 source.Registry 使用。
// 构造时不执行任何数据库或网络 IO，首次访问时按需初始化。
type sourceManager struct {
	bilibili   managedSourceSlot[config.Bilibili]
	bahamut    managedSourceSlot[config.Bahamut]
	animeko    managedSourceSlot[config.Animeko]
	dandanplay managedSourceSlot[config.DandanplaySource]
}

var _ source.Provider = (*sourceManager)(nil)

func newSourceManager(reader sourceSettingsReader, log *slog.Logger, factory SourceAdapterFactory) *sourceManager {
	f := factory.withDefaults()
	return &sourceManager{
		bilibili: managedSourceSlot[config.Bilibili]{
			load:  reader.SourceBilibili,
			build: func(cfg config.Bilibili) source.Adapter { return f.NewBilibili(cfg, log) },
		},
		bahamut: managedSourceSlot[config.Bahamut]{
			load:  reader.SourceBahamut,
			build: func(cfg config.Bahamut) source.Adapter { return f.NewBahamut(cfg, log) },
		},
		animeko: managedSourceSlot[config.Animeko]{
			load:  reader.SourceAnimeko,
			build: func(cfg config.Animeko) source.Adapter { return f.NewAnimeko(cfg, log) },
		},
		dandanplay: managedSourceSlot[config.DandanplaySource]{
			load:  reader.SourceDandanplay,
			build: func(cfg config.DandanplaySource) source.Adapter { return f.NewDandanplay(cfg, log) },
		},
	}
}

func (m *sourceManager) Get(ctx context.Context, id string) (source.Adapter, error) {
	switch id {
	case sourceIDBilibili:
		return m.bilibili.get(ctx)
	case sourceIDBahamut:
		return m.bahamut.get(ctx)
	case sourceIDAnimeko:
		return m.animeko.get(ctx)
	case sourceIDDandanplay:
		return m.dandanplay.get(ctx)
	default:
		return nil, fmt.Errorf("%w: %q", source.ErrAdapterNotFound, id)
	}
}

func (m *sourceManager) All(ctx context.Context) ([]source.Adapter, error) {
	bili, err := m.bilibili.get(ctx)
	if err != nil {
		return nil, err
	}
	baha, err := m.bahamut.get(ctx)
	if err != nil {
		return nil, err
	}
	ani, err := m.animeko.get(ctx)
	if err != nil {
		return nil, err
	}
	dd, err := m.dandanplay.get(ctx)
	if err != nil {
		return nil, err
	}
	return []source.Adapter{bili, baha, ani, dd}, nil
}
