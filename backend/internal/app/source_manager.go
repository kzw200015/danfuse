package app

import (
	"log/slog"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/source/animeko"
	"github.com/kzw200015/danfuse/backend/internal/source/bahamut"
	"github.com/kzw200015/danfuse/backend/internal/source/bilibili"
	"github.com/kzw200015/danfuse/backend/internal/source/dandanplay"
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

// sourceAdapterFactory 四个远端弹幕源适配器的构造工厂；测试可替换任一字段以注入带构造计数的假适配器。
type sourceAdapterFactory struct {
	NewBilibili   func(config.Bilibili, *slog.Logger) source.Adapter
	NewBahamut    func(config.Bahamut, *slog.Logger) source.Adapter
	NewAnimeko    func(config.Animeko, *slog.Logger) source.Adapter
	NewDandanplay func(config.DandanplaySource, *slog.Logger) source.Adapter
}

func defaultSourceAdapterFactory() sourceAdapterFactory {
	return sourceAdapterFactory{
		NewBilibili:   func(cfg config.Bilibili, log *slog.Logger) source.Adapter { return bilibili.New(cfg, log) },
		NewBahamut:    func(cfg config.Bahamut, log *slog.Logger) source.Adapter { return bahamut.New(cfg, log) },
		NewAnimeko:    func(cfg config.Animeko, log *slog.Logger) source.Adapter { return animeko.New(cfg, log) },
		NewDandanplay: func(cfg config.DandanplaySource, log *slog.Logger) source.Adapter { return dandanplay.New(cfg, log) },
	}
}

func (f sourceAdapterFactory) withDefaults() sourceAdapterFactory {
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

// newSourceRegistry 使用初始内存快照构造全部 4 个远端弹幕源并注册进 source.Registry（零数据库/网络 IO），
// 订阅各自配置组的变更通知原地原子替换对应源（重置 AuthTracker 与限流器）并释放旧实例空闲连接，在途请求持旧引用平稳完成。
func newSourceRegistry(settings *settingssvc.Service, log *slog.Logger, factory sourceAdapterFactory) *source.Registry {
	f := factory.withDefaults()
	init := settings.Current().Sources

	reg := source.NewRegistry(
		f.NewBilibili(init.Bilibili, log),
		f.NewBahamut(init.Bahamut, log),
		f.NewAnimeko(init.Animeko, log),
		f.NewDandanplay(init.Dandanplay, log),
	)

	replace := func(next source.Adapter) {
		if old := reg.Replace(next); old != nil {
			if closer, ok := old.(idleConnectionCloser); ok {
				closer.CloseIdleConnections()
			}
		}
	}

	settings.Subscribe(settingssvc.GroupSourceBilibili, func(snap settingssvc.Snapshot) {
		replace(f.NewBilibili(snap.Sources.Bilibili, log))
	})
	settings.Subscribe(settingssvc.GroupSourceBahamut, func(snap settingssvc.Snapshot) {
		replace(f.NewBahamut(snap.Sources.Bahamut, log))
	})
	settings.Subscribe(settingssvc.GroupSourceAnimeko, func(snap settingssvc.Snapshot) {
		replace(f.NewAnimeko(snap.Sources.Animeko, log))
	})
	settings.Subscribe(settingssvc.GroupSourceDandanplay, func(snap settingssvc.Snapshot) {
		replace(f.NewDandanplay(snap.Sources.Dandanplay, log))
	})
	return reg
}
