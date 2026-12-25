package app

import (
	"log/slog"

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

// newSourceRegistry 使用初始内存快照构造全部 4 个远端弹幕源并注册进 source.Registry（零数据库/网络 IO），
// 订阅各自配置组的变更通知原地原子替换对应源（重置 AuthTracker 与限流器）并释放旧实例空闲连接，在途请求持旧引用平稳完成。
func newSourceRegistry(settings *settingssvc.Service, log *slog.Logger) *source.Registry {
	init := settings.Current().Sources
	reg := source.NewRegistry(
		bilibili.New(init.Bilibili, log),
		bahamut.New(init.Bahamut, log),
		animeko.New(init.Animeko, log),
		dandanplay.New(init.Dandanplay, log),
	)

	replace := func(next source.Adapter) {
		if old := reg.Replace(next); old != nil {
			if closer, ok := old.(idleConnectionCloser); ok {
				closer.CloseIdleConnections()
			}
		}
	}

	settings.Subscribe(settingssvc.GroupSourceBilibili, func(snap settingssvc.Snapshot) {
		replace(bilibili.New(snap.Sources.Bilibili, log))
	})
	settings.Subscribe(settingssvc.GroupSourceBahamut, func(snap settingssvc.Snapshot) {
		replace(bahamut.New(snap.Sources.Bahamut, log))
	})
	settings.Subscribe(settingssvc.GroupSourceAnimeko, func(snap settingssvc.Snapshot) {
		replace(animeko.New(snap.Sources.Animeko, log))
	})
	settings.Subscribe(settingssvc.GroupSourceDandanplay, func(snap settingssvc.Snapshot) {
		replace(dandanplay.New(snap.Sources.Dandanplay, log))
	})
	return reg
}
