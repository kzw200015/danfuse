package internal_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestArchitectureBoundaries 统一守护包依赖方向，新增或删除业务领域无需手工维护规则：
//   - 全仓库 internal/ 禁止导入 github.com/labstack/echo
//   - infra 不依赖任何业务包；infra/background 不碰 httpx；infra/httpx/apierr 不碰 chi；infra/server 不碰数据库
//   - 领域 dao 只允许本领域 service（及测试文件）引用，跨领域不引用对方 dao，不碰 chi
//   - 领域 handler（非测试）不访问数据库、不碰任何 dao 和 chi、只调用本领域 service
//   - 领域 service（非测试）不碰 HTTP（chi、httpx/request、httpx/response、infra/server、任何 handler）
//   - danfuse 专项守卫：
//   - dandan（含测试）不依赖 infra/httpx/apierr（弹弹 API 按官方协议自行输出错误）
//   - 外部适配器（catalog/jellyfin、source/bilibili）只允许 internal/app（及自身包与测试）引用
//   - 纯计算包与适配器不访问数据库、不碰 httpx、不碰 chi；纯计算包还不读 infra/config
func TestArchitectureBoundaries(t *testing.T) {
	modPath := readModulePath(t, filepath.Join("..", "go.mod"))
	internalPrefix := modPath + "/internal/"

	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}

		relDir := filepath.ToSlash(filepath.Dir(path))
		if relDir == "." {
			return nil
		}
		isTest := strings.HasSuffix(path, "_test.go")

		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			imp, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			checkImport(t, path, relDir, isTest, internalPrefix, imp)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal/: %v", err)
	}
}

func checkImport(t *testing.T, file, relDir string, isTest bool, internalPrefix, imp string) {
	t.Helper()

	fail := func(reason string) {
		t.Errorf("%s 禁止导入 %s：%s", file, imp, reason)
	}

	// 0. 全局禁止遗留路由框架 Echo
	if hasPkgPrefix(imp, "github.com/labstack/echo") {
		fail("已迁移至 net/http + chi，禁止依赖 echo")
	}

	// 1. infra 内部规则（含测试文件）
	if inDir(relDir, "infra") {
		if strings.HasPrefix(imp, internalPrefix) && !hasPkgPrefix(imp, internalPrefix+"infra") {
			fail("基础设施（infra）不依赖业务包")
		}
		if inDir(relDir, "infra/background") && hasPkgPrefix(imp, internalPrefix+"infra/httpx") {
			fail("后台循环与 HTTP 无关，给用户的错误由调用它的 service 转换")
		}
		if relDir == "infra/httpx/apierr" && hasPkgPrefix(imp, "github.com/go-chi/chi") {
			fail("apierr 不直接依赖路由库，避免业务 service 传递依赖 HTTP 路由")
		}
		if !isTest && inDir(relDir, "infra/server") {
			if hasPkgPrefix(imp, "github.com/jackc/pgx") || hasPkgPrefix(imp, internalPrefix+"infra/database") {
				fail("server 只放 HTTP 管道，不访问数据库")
			}
		}
		return
	}

	// 2. danfuse 专项守卫（含测试文件，保持原 depguard 约束强度）
	if inDir(relDir, "dandan") && hasPkgPrefix(imp, internalPrefix+"infra/httpx/apierr") {
		fail("弹弹 API 按官方 Swagger 的结构输出，自己返回弹弹play 结构的错误，不交给 errorHandler")
	}

	if hasPkgPrefix(imp, internalPrefix+"catalog/jellyfin") &&
		!inDir(relDir, "app") && !inDir(relDir, "catalog/jellyfin") {
		fail("适配器只由 internal/app 装配，业务代码依赖 catalog.Source 接口")
	}
	if impAdapter, ok := sourceAdapterDir(imp, internalPrefix); ok &&
		!inDir(relDir, "app") && !inDir(relDir, impAdapter) {
		fail("适配器只由 internal/app 装配，业务代码依赖 source.Adapter 接口")
	}

	if isPureDomainOrAdapter(relDir) {
		if hasPkgPrefix(imp, "github.com/jackc/pgx") || hasPkgPrefix(imp, internalPrefix+"infra/database") {
			fail("适配器和纯计算包不访问数据库，读写数据库的业务放在领域的 service")
		}
		if hasPkgPrefix(imp, internalPrefix+"infra/httpx") {
			fail("apierr 只用于管理 API 的出口；适配器和纯计算包自己定义错误类型（如 source.Error、catalog.Error），由 service 转换")
		}
		if hasPkgPrefix(imp, "github.com/go-chi/chi") {
			fail("适配器和纯计算包不依赖 HTTP 路由库")
		}
	}
	if isPureDomain(relDir) && hasPkgPrefix(imp, internalPrefix+"infra/config") {
		fail("纯计算包不读配置；要配置的是适配器（子包），由 app 传入")
	}

	// 其余分层边界主要约束生产代码，测试代码允许按需组装
	if isTest {
		return
	}

	// 3. 通用领域分层规则（支持一级领域与嵌套子领域）
	impDomain, impLayer, impIsDomain := domainLayer(imp, internalPrefix)
	curDomain, curLayer, curIsDomain := splitDomainLayer(relDir)

	if impIsDomain && impLayer == "dao" {
		if !curIsDomain || curDomain != impDomain || (curLayer != "service" && curLayer != "dao") {
			fail("领域 dao 只允许本领域 service 引用；跨领域只调用对方 service 或在自己 dao 中写查询")
		}
	}

	if impIsDomain && impLayer == "service" {
		if !inDir(relDir, "app") && !inDir(relDir, "testenv") && !inDir(relDir, impDomain) && (!curIsDomain || curLayer != "service") {
			fail("handler 只调用本领域的 service；领域之间只有 service 调用对方的 service")
		}
	}

	if !curIsDomain {
		return
	}

	switch curLayer {
	case "handler":
		if hasPkgPrefix(imp, "github.com/jackc/pgx") || hasPkgPrefix(imp, internalPrefix+"infra/database") {
			fail("handler 经 service 访问数据库")
		}
		if hasPkgPrefix(imp, "github.com/go-chi/chi") {
			fail("路由统一在 internal/app 集中注册，领域 handler 不直接依赖路由库")
		}
		if impIsDomain && impLayer == "service" && impDomain != curDomain {
			fail("handler 只调用本领域的 service")
		}
	case "service":
		if hasPkgPrefix(imp, "github.com/go-chi/chi") ||
			hasPkgPrefix(imp, internalPrefix+"infra/httpx/request") ||
			hasPkgPrefix(imp, internalPrefix+"infra/httpx/response") ||
			hasPkgPrefix(imp, internalPrefix+"infra/server") ||
			(impIsDomain && impLayer == "handler") {
			fail("service 不依赖 HTTP 层")
		}
	case "dao":
		if hasPkgPrefix(imp, "github.com/go-chi/chi") {
			fail("dao 不依赖 HTTP 路由库")
		}
	}
}

// isPureDomain 不读配置、不碰数据库与 HTTP 的纯计算/接口领域包。
func isPureDomain(relDir string) bool {
	return relDir == "catalog" ||
		relDir == "source" ||
		relDir == "seasonbinding" ||
		relDir == "chconvert" ||
		inDir(relDir, "naming") ||
		inDir(relDir, "danmaku") ||
		inDir(relDir, "danmakufile") ||
		inDir(relDir, "fulltext")
}

// isPureDomainOrAdapter 纯计算领域包以及外部系统适配器（catalog/jellyfin、source/*）。
func isPureDomainOrAdapter(relDir string) bool {
	return isPureDomain(relDir) ||
		inDir(relDir, "catalog/jellyfin") ||
		strings.HasPrefix(relDir, "source/")
}

// sourceAdapterDir 识别 internal/source/<adapter> 适配器子包并返回其相对目录（例如 "source/bilibili"）。
func sourceAdapterDir(imp, internalPrefix string) (string, bool) {
	rel, ok := strings.CutPrefix(imp, internalPrefix+"source/")
	if !ok || rel == "" {
		return "", false
	}
	adapter, _, _ := strings.Cut(rel, "/")
	return "source/" + adapter, true
}

func domainLayer(imp, internalPrefix string) (domain, layer string, ok bool) {
	rel, found := strings.CutPrefix(imp, internalPrefix)
	if !found {
		return "", "", false
	}
	return splitDomainLayer(rel)
}

func splitDomainLayer(rel string) (domain, layer string, ok bool) {
	parts := strings.Split(rel, "/")
	if len(parts) < 2 {
		return "", "", false
	}
	if slices.Contains([]string{"app", "infra", "testenv", "apitest"}, parts[0]) {
		return "", "", false
	}
	last := parts[len(parts)-1]
	switch last {
	case "handler", "service", "dao":
		return strings.Join(parts[:len(parts)-1], "/"), last, true
	default:
		return "", "", false
	}
}

func inDir(relDir, prefix string) bool {
	return relDir == prefix || strings.HasPrefix(relDir, prefix+"/")
}

func hasPkgPrefix(imp, prefix string) bool {
	return imp == prefix || strings.HasPrefix(imp, prefix+"/")
}

func readModulePath(t *testing.T, goModPath string) string {
	t.Helper()
	data, err := os.ReadFile(goModPath)
	if err != nil {
		t.Fatalf("read %s: %v", goModPath, err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if mod, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return strings.TrimSpace(mod)
		}
	}
	t.Fatalf("module directive not found in %s", goModPath)
	return ""
}
