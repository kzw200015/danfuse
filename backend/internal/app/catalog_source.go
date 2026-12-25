package app

import (
	"sync/atomic"

	"github.com/kzw200015/danfuse/backend/internal/catalog"
	"github.com/kzw200015/danfuse/backend/internal/catalog/jellyfin"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
)

// NewCatalogSourceProvider 返回无锁同步的目录源提供器：
// 启动时按 settings 初始快照构造目录源，并订阅 GroupCatalogSource 变更通知原地原子重建或置空。
// 外部适配器仅在此装配层引用。
func NewCatalogSourceProvider(settings *settingssvc.Service) catalog.SourceProvider {
	var current atomic.Pointer[catalog.Source]
	store := func(src catalog.Source) {
		if src == nil {
			current.Store(nil)
			return
		}
		current.Store(&src)
	}
	store(newCatalogSource(settings.Current().CatalogSource))
	settings.Subscribe(settingssvc.GroupCatalogSource, func(snap settingssvc.Snapshot) {
		store(newCatalogSource(snap.CatalogSource))
	})
	return func() catalog.Source {
		p := current.Load()
		if p == nil {
			return nil
		}
		return *p
	}
}

// NewJellyfinTester 返回经 Jellyfin 适配器探测连通性与媒体库列表的测试函数，注入给 settings.Service。
func NewJellyfinTester() settingssvc.JellyfinTester {
	return jellyfin.ListLibraries
}

// newCatalogSource 按 kind 选择目录源适配；kind 为空时返回 nil，表示未配置目录源。
func newCatalogSource(cfg config.CatalogSource) catalog.Source {
	switch cfg.Kind {
	case config.KindJellyfin:
		return jellyfin.New(cfg.Jellyfin)
	default: // config 已校验，只能为空
		return nil
	}
}
