package app

import (
	"fmt"
	"log/slog"
	"sync/atomic"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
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

// managedSourceSlot 单个远端弹幕源的无锁槽位：
// 启动时由初始快照构造，配置变更通知到来时原地原子替换新实例（重置 AuthTracker 与限流器），
// 并对旧实例调用 CloseIdleConnections() 释放空闲连接，在途请求持旧引用平稳完成。
type managedSourceSlot struct {
	current atomic.Pointer[source.Adapter]
}

func (s *managedSourceSlot) get() source.Adapter {
	return *s.current.Load()
}

func (s *managedSourceSlot) swap(next source.Adapter) {
	old := s.current.Swap(&next)
	if old != nil && *old != nil {
		if closer, ok := (*old).(idleConnectionCloser); ok {
			closer.CloseIdleConnections()
		}
	}
}

// sourceManager 按源独立管理四个远端弹幕源适配器的生命周期，实现 source.Provider 供 source.Registry 使用。
// 启动时用初始内存快照构造全部 4 个适配器（零数据库/网络 IO），并订阅各自配置组的变更通知原地原子重建。
type sourceManager struct {
	bilibili   managedSourceSlot
	bahamut    managedSourceSlot
	animeko    managedSourceSlot
	dandanplay managedSourceSlot
}

var _ source.Provider = (*sourceManager)(nil)

func newSourceManager(settings *settingssvc.Service, log *slog.Logger, factory SourceAdapterFactory) *sourceManager {
	f := factory.withDefaults()
	init := settings.Current().Sources

	m := &sourceManager{}
	m.bilibili.swap(f.NewBilibili(init.Bilibili, log))
	m.bahamut.swap(f.NewBahamut(init.Bahamut, log))
	m.animeko.swap(f.NewAnimeko(init.Animeko, log))
	m.dandanplay.swap(f.NewDandanplay(init.Dandanplay, log))

	settings.Subscribe(settingssvc.GroupSourceBilibili, func(snap settingssvc.Snapshot) {
		m.bilibili.swap(f.NewBilibili(snap.Sources.Bilibili, log))
	})
	settings.Subscribe(settingssvc.GroupSourceBahamut, func(snap settingssvc.Snapshot) {
		m.bahamut.swap(f.NewBahamut(snap.Sources.Bahamut, log))
	})
	settings.Subscribe(settingssvc.GroupSourceAnimeko, func(snap settingssvc.Snapshot) {
		m.animeko.swap(f.NewAnimeko(snap.Sources.Animeko, log))
	})
	settings.Subscribe(settingssvc.GroupSourceDandanplay, func(snap settingssvc.Snapshot) {
		m.dandanplay.swap(f.NewDandanplay(snap.Sources.Dandanplay, log))
	})
	return m
}

func (m *sourceManager) Get(id string) (source.Adapter, error) {
	switch id {
	case sourceIDBilibili:
		return m.bilibili.get(), nil
	case sourceIDBahamut:
		return m.bahamut.get(), nil
	case sourceIDAnimeko:
		return m.animeko.get(), nil
	case sourceIDDandanplay:
		return m.dandanplay.get(), nil
	default:
		return nil, fmt.Errorf("%w: %q", source.ErrAdapterNotFound, id)
	}
}

func (m *sourceManager) All() []source.Adapter {
	return []source.Adapter{
		m.bilibili.get(),
		m.bahamut.get(),
		m.animeko.get(),
		m.dandanplay.get(),
	}
}
