package internal_test

import (
	"strings"
	"testing"

	"github.com/kzw200015/gokit/archtest"
)

// TestArchitectureBoundaries 通过 gokit/archtest 守护 danfuse 的包依赖边界：
//   - 禁止在 internal/infra 下自建基础设施副本（通用能力统一沉淀至 gokit）
//   - dandan（含测试）不依赖 gokit/httpx/apierr（弹弹 API 按官方协议自行输出错误）
//   - 外部适配器（catalog/jellyfin、source/<adapter>）只允许 internal/app 与自身引用
//   - 领域三层（handler → service → dao）、纯计算包及 db/migrations 依赖边界自动守护
func TestArchitectureBoundaries(t *testing.T) {
	archtest.Check(t, archtest.Options{
		PlatformDirs:     []string{"config", "locks", "testpg"},
		ForbidLocalInfra: true,
		ExternalAdapter:  externalAdapter,
		ExtraRule: func(ctx archtest.ImportContext) string {
			if (ctx.RelDir == "dandan" || strings.HasPrefix(ctx.RelDir, "dandan/")) &&
				(ctx.ImportPath == ctx.KitModule+"/httpx/apierr" || strings.HasPrefix(ctx.ImportPath, ctx.KitModule+"/httpx/apierr/")) {
				return "弹弹 API 按官方协议自行输出错误，不依赖 apierr"
			}
			return ""
		},
	})
}

func externalAdapter(rel string) (string, bool) {
	if rel == "catalog/jellyfin" || strings.HasPrefix(rel, "catalog/jellyfin/") {
		return "catalog/jellyfin", true
	}
	sub, ok := strings.CutPrefix(rel, "source/")
	if !ok || sub == "" {
		return "", false
	}
	adapter, _, _ := strings.Cut(sub, "/")
	if adapter == "handler" {
		return "", false
	}
	return "source/" + adapter, true
}
