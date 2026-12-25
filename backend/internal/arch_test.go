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

// TestArchitectureBoundaries 统一守护包依赖方向，新增或删除业务领域、纯计算包均无需手工维护白名单：
//   - infra 不依赖任何业务包；infra/background 不碰 httpx；infra/httpx/apierr 不碰 chi；infra/server 不碰数据库
//   - 领域 dao 只允许本领域 service（及测试文件）引用，跨领域不引用对方 dao，不碰 HTTP/chi/httpx/server
//   - 领域 handler（非测试）不访问数据库、不碰任何 dao 和 chi、只调用本领域 service
//   - 领域 service（非测试）不碰 HTTP（net/http、chi、httpx/request、httpx/response、infra/server、任何 handler）
//   - 外部适配器（catalog/jellyfin、source/<adapter>）只允许 internal/app（及自身包与测试）引用
//   - 纯计算包（非平台/装配/测试、非三层、非适配器的所有包）与外部适配器不访问数据库、不碰 httpx/chi、生产代码不引用任何领域三层包；
//     纯计算包还不读 infra/config
//   - dandan（含测试）不依赖 infra/httpx/apierr（弹弹 API 按官方协议自行输出错误）
//   - db/migrations（非测试）只允许复用纯计算包与基础设施，禁止引用业务三层、外部适配器或 app
func TestArchitectureBoundaries(t *testing.T) {
	modPath := readModulePath(t, filepath.Join("..", "go.mod"))
	internalPrefix := modPath + "/internal/"

	fset := token.NewFileSet()
	walkGoImports(t, fset, ".", func(path, relDir string, isTest bool, imp string) {
		if relDir == "." {
			return
		}
		if reason := violationReason(relDir, isTest, internalPrefix, imp); reason != "" {
			t.Errorf("%s 禁止导入 %s：%s", path, imp, reason)
		}
	})

	migrationsDir := filepath.Join("..", "db", "migrations")
	walkGoImports(t, fset, migrationsDir, func(path, _ string, isTest bool, imp string) {
		if isTest {
			return
		}
		if reason := migrationViolationReason(internalPrefix, imp); reason != "" {
			t.Errorf("%s 禁止导入 %s：%s", path, imp, reason)
		}
	})
}

func TestArchitectureBoundaryRules(t *testing.T) {
	const internalPrefix = "example.com/mod/internal/"

	cases := []struct {
		name      string
		relDir    string
		isTest    bool
		imp       string
		wantBlock bool
	}{
		// 适配器与纯根包不能借同领域前缀反向导入同领域 service/dao/handler
		{"adapter_import_own_service", "catalog/jellyfin", false, internalPrefix + "catalog/service", true},
		{"pure_root_import_own_service", "catalog", false, internalPrefix + "catalog/service", true},
		{"seasonbinding_root_import_own_service", "seasonbinding", false, internalPrefix + "seasonbinding/service", true},
		{"own_handler_import_own_service", "catalog/handler", false, internalPrefix + "catalog/service", false},
		{"other_handler_import_service", "binding/handler", false, internalPrefix + "catalog/service", true},
		{"cross_domain_service_import", "catalog/service", false, internalPrefix + "binding/service", false},

		// 未在白名单中登记的新纯计算包自动受纯包守卫约束
		{"new_pure_pkg_import_config", "matcher", false, internalPrefix + "infra/config", true},
		{"new_pure_pkg_import_database", "matcher", false, internalPrefix + "infra/database", true},
		{"new_pure_pkg_import_httpx", "matcher", false, internalPrefix + "infra/httpx/apierr", true},
		{"new_pure_pkg_import_service", "matcher", false, internalPrefix + "binding/service", true},
		{"new_pure_pkg_import_other_pure", "matcher", false, internalPrefix + "naming", false},

		// 适配器允许读 infra/config，但仍禁数据库/HTTP 与被非 app 包引用
		{"adapter_import_config", "source/bilibili", false, internalPrefix + "infra/config", false},
		{"service_import_adapter", "binding/service", false, internalPrefix + "source/bilibili", true},
		{"app_import_adapter", "app", false, internalPrefix + "source/bilibili", false},

		// dao 与 service 的 HTTP 边界守卫
		{"dao_import_net_http", "binding/dao", false, "net/http", true},
		{"dao_import_httpx", "binding/dao", false, internalPrefix + "infra/httpx/apierr", true},
		{"dao_import_server", "binding/dao", false, internalPrefix + "infra/server", true},
		{"service_import_net_http", "binding/service", false, "net/http", true},
		{"service_import_apierr", "binding/service", false, internalPrefix + "infra/httpx/apierr", false},
		{"dandan_service_import_apierr", "dandan/service", false, internalPrefix + "infra/httpx/apierr", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reason := violationReason(tc.relDir, tc.isTest, internalPrefix, tc.imp)
			gotBlock := reason != ""
			if gotBlock != tc.wantBlock {
				t.Errorf("violationReason(%q, isTest=%v, %q) = %q, wantBlock=%v", tc.relDir, tc.isTest, tc.imp, reason, tc.wantBlock)
			}
		})
	}

	migrationCases := []struct {
		name      string
		imp       string
		wantBlock bool
	}{
		{"allow_stdlib", "database/sql", false},
		{"allow_pure_pkg", internalPrefix + "catalog", false},
		{"allow_infra", internalPrefix + "infra/config", false},
		{"block_service", internalPrefix + "catalog/service", true},
		{"block_dao", internalPrefix + "catalog/dao", true},
		{"block_handler", internalPrefix + "catalog/handler", true},
		{"block_adapter", internalPrefix + "catalog/jellyfin", true},
		{"block_app", internalPrefix + "app", true},
	}

	for _, tc := range migrationCases {
		t.Run("migration_"+tc.name, func(t *testing.T) {
			reason := migrationViolationReason(internalPrefix, tc.imp)
			gotBlock := reason != ""
			if gotBlock != tc.wantBlock {
				t.Errorf("migrationViolationReason(%q) = %q, wantBlock=%v", tc.imp, reason, tc.wantBlock)
			}
		})
	}
}

func walkGoImports(t *testing.T, fset *token.FileSet, root string, visit func(path, relDir string, isTest bool, imp string)) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relDir := filepath.ToSlash(filepath.Dir(rel))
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
			visit(path, relDir, isTest, imp)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
}

func violationReason(relDir string, isTest bool, internalPrefix, imp string) string {
	// 1. infra 内部规则（含测试文件）
	if hasPathPrefix(relDir, "infra") {
		if strings.HasPrefix(imp, internalPrefix) && !hasPathPrefix(imp, internalPrefix+"infra") {
			return "基础设施（infra）不依赖业务包"
		}
		if hasPathPrefix(relDir, "infra/background") && hasPathPrefix(imp, internalPrefix+"infra/httpx") {
			return "后台循环与 HTTP 无关，给用户的错误由调用它的 service 转换"
		}
		if relDir == "infra/httpx/apierr" && hasPathPrefix(imp, "github.com/go-chi/chi") {
			return "apierr 不直接依赖路由库，避免业务 service 传递依赖 HTTP 路由"
		}
		if !isTest && hasPathPrefix(relDir, "infra/server") {
			if hasPathPrefix(imp, "github.com/jackc/pgx") || hasPathPrefix(imp, internalPrefix+"infra/database") {
				return "server 只放 HTTP 管道，不访问数据库"
			}
		}
		return ""
	}

	// 2. danfuse 专项守卫（含测试文件，保持原 depguard 约束强度）
	if hasPathPrefix(relDir, "dandan") && hasPathPrefix(imp, internalPrefix+"infra/httpx/apierr") {
		return "弹弹 API 按官方 Swagger 的结构输出，自己返回弹弹play 结构的错误，不交给 errorHandler"
	}

	if impAdapter, ok := externalAdapterImport(imp, internalPrefix); ok &&
		!hasPathPrefix(relDir, "app") && !hasPathPrefix(relDir, impAdapter) {
		return "适配器只由 internal/app 装配，业务代码依赖领域根包接口"
	}

	impDomain, impLayer, impIsDomain := domainLayer(imp, internalPrefix)
	curDomain, curLayer, curIsDomain := splitDomainLayer(relDir)
	isAdapter := isExternalAdapterDir(relDir)
	isPure := !isPlatformOrTestDir(relDir) && !curIsDomain && !isAdapter

	if isPure || isAdapter {
		if hasPathPrefix(imp, "github.com/jackc/pgx") || hasPathPrefix(imp, internalPrefix+"infra/database") {
			return "适配器和纯计算包不访问数据库，读写数据库的业务放在领域的 service"
		}
		if hasPathPrefix(imp, internalPrefix+"infra/httpx") {
			return "apierr 只用于管理 API 的出口；适配器和纯计算包自己定义错误类型（如 source.Error、catalog.Error），由 service 转换"
		}
		if hasPathPrefix(imp, "github.com/go-chi/chi") {
			return "适配器和纯计算包不依赖 HTTP 路由库"
		}
		if !isTest && impIsDomain {
			return "适配器和纯计算包不反向依赖任何业务领域分层（handler/service/dao）"
		}
	}
	if isPure && hasPathPrefix(imp, internalPrefix+"infra/config") {
		return "纯计算包不读配置；要配置的是适配器（子包），由 app 传入"
	}

	// 其余分层边界主要约束生产代码，测试代码允许按需组装
	if isTest {
		return ""
	}

	// 3. 通用领域分层规则（支持一级领域与嵌套子领域）
	if impIsDomain && impLayer == "dao" {
		if !curIsDomain || curDomain != impDomain || (curLayer != "service" && curLayer != "dao") {
			return "领域 dao 只允许本领域 service 引用；跨领域只调用对方 service 或在自己 dao 中写查询"
		}
	}

	if impIsDomain && impLayer == "service" {
		allowed := hasPathPrefix(relDir, "app") ||
			hasPathPrefix(relDir, "testenv") ||
			(curIsDomain && curLayer == "handler" && curDomain == impDomain) ||
			(curIsDomain && curLayer == "service")
		if !allowed {
			return "handler 只调用本领域的 service；领域之间只有 service 调用对方的 service"
		}
	}

	if !curIsDomain {
		return ""
	}

	switch curLayer {
	case "handler":
		if hasPathPrefix(imp, "github.com/jackc/pgx") || hasPathPrefix(imp, internalPrefix+"infra/database") {
			return "handler 经 service 访问数据库"
		}
		if hasPathPrefix(imp, "github.com/go-chi/chi") {
			return "路由统一在 internal/app 集中注册，领域 handler 不直接依赖路由库"
		}
	case "service":
		if imp == "net/http" ||
			hasPathPrefix(imp, "github.com/go-chi/chi") ||
			hasPathPrefix(imp, internalPrefix+"infra/httpx/request") ||
			hasPathPrefix(imp, internalPrefix+"infra/httpx/response") ||
			hasPathPrefix(imp, internalPrefix+"infra/server") ||
			(impIsDomain && impLayer == "handler") {
			return "service 不依赖 HTTP 层"
		}
	case "dao":
		if imp == "net/http" ||
			hasPathPrefix(imp, "github.com/go-chi/chi") ||
			hasPathPrefix(imp, internalPrefix+"infra/httpx") ||
			hasPathPrefix(imp, internalPrefix+"infra/server") {
			return "dao 只负责数据库访问，不依赖 HTTP 层"
		}
	}
	return ""
}

// migrationViolationReason 限制 db/migrations 中的 Go 数据迁移只复用纯计算包或基础设施，
// 防止通过 infra/database -> db/migrations 反向引入业务三层或适配器。
func migrationViolationReason(internalPrefix, imp string) string {
	rel, ok := strings.CutPrefix(imp, internalPrefix)
	if !ok {
		return ""
	}
	if hasPathPrefix(rel, "infra") {
		return ""
	}
	if isPlatformOrTestDir(rel) {
		return "数据库迁移不依赖应用装配或测试包"
	}
	if isExternalAdapterDir(rel) {
		return "数据库迁移不依赖外部适配器"
	}
	if _, _, isDomain := splitDomainLayer(rel); isDomain {
		return "数据库迁移不依赖业务领域分层（handler/service/dao），仅可复用纯计算包"
	}
	return ""
}

func isPlatformOrTestDir(relDir string) bool {
	top, _, _ := strings.Cut(relDir, "/")
	return slices.Contains([]string{"app", "infra", "testenv", "apitest"}, top)
}

func isExternalAdapterDir(relDir string) bool {
	if hasPathPrefix(relDir, "catalog/jellyfin") {
		return true
	}
	_, ok := sourceAdapterDir(relDir)
	return ok
}

// externalAdapterImport 识别导入路径中的外部适配器目录（catalog/jellyfin 或 source/<adapter>）。
func externalAdapterImport(imp, internalPrefix string) (string, bool) {
	rel, ok := strings.CutPrefix(imp, internalPrefix)
	if !ok || rel == "" {
		return "", false
	}
	if hasPathPrefix(rel, "catalog/jellyfin") {
		return "catalog/jellyfin", true
	}
	return sourceAdapterDir(rel)
}

// sourceAdapterDir 识别 internal/source/<adapter> 适配器子包并返回其相对目录（例如 "source/bilibili"）。
// source/handler 属于 HTTP handler 分层而非外部适配器。
func sourceAdapterDir(rel string) (string, bool) {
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
	if isPlatformOrTestDir(rel) {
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

func hasPathPrefix(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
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
