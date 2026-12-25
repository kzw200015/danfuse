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

// TestArchitectureBoundaries 守护核心包依赖方向：
//   - infra（含测试）不依赖任何业务包
//   - dandan（含测试）不依赖 infra/httpx/apierr（弹弹 API 按官方协议自行输出错误）
//   - 生产代码：
//   - 外部适配器（catalog/jellyfin、source/<adapter>）只允许 internal/app 与自身引用
//   - 领域 dao 只允许本领域 service 引用
//   - 领域 handler 只调用本领域 service，不访问数据库，不依赖 chi
//   - 领域 service 不依赖 HTTP 层（net/http、chi、httpx/request、httpx/response、infra/server、*/handler）
//   - 纯计算包与外部适配器不访问数据库、不依赖 infra/httpx 与 chi，不反向依赖领域三层包
//   - db/migrations（非测试）不依赖业务三层、外部适配器、app 或测试包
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
	if hasPathPrefix(relDir, "infra") {
		if strings.HasPrefix(imp, internalPrefix) && !hasPathPrefix(imp, internalPrefix+"infra") {
			return "基础设施（infra）不依赖业务包"
		}
		return ""
	}

	if hasPathPrefix(relDir, "dandan") && hasPathPrefix(imp, internalPrefix+"infra/httpx/apierr") {
		return "弹弹 API 按官方协议自行输出错误，不依赖 apierr"
	}

	// 以下分层与适配器隔离规则只约束生产代码，测试代码允许按需组装。
	if isTest {
		return ""
	}

	if impAdapter, ok := externalAdapterImport(imp, internalPrefix); ok &&
		!hasPathPrefix(relDir, "app") && !hasPathPrefix(relDir, impAdapter) {
		return "外部适配器只由 internal/app 装配，业务代码依赖领域根包接口"
	}

	impDomain, impLayer, impIsDomain := domainLayer(imp, internalPrefix)
	curDomain, curLayer, curIsDomain := splitDomainLayer(relDir)

	if impIsDomain && impLayer == "dao" {
		if !curIsDomain || curDomain != impDomain || (curLayer != "service" && curLayer != "dao") {
			return "领域 dao 只允许本领域 service 引用"
		}
	}

	if impIsDomain && impLayer == "service" {
		allowed := hasPathPrefix(relDir, "app") ||
			hasPathPrefix(relDir, "testenv") ||
			(curIsDomain && curLayer == "handler" && curDomain == impDomain) ||
			(curIsDomain && curLayer == "service")
		if !allowed {
			return "handler 只调用本领域 service；跨领域只允许 service 调用对方 service"
		}
	}

	if !curIsDomain {
		if isPlatformOrTestDir(relDir) {
			return ""
		}
		if hasPathPrefix(imp, "github.com/jackc/pgx") || hasPathPrefix(imp, internalPrefix+"infra/database") {
			return "纯计算包与外部适配器不访问数据库"
		}
		if hasPathPrefix(imp, internalPrefix+"infra/httpx") || hasPathPrefix(imp, "github.com/go-chi/chi") {
			return "纯计算包与外部适配器不依赖 HTTP 层或 apierr"
		}
		if impIsDomain {
			return "纯计算包与外部适配器不反向依赖业务领域三层（handler/service/dao）"
		}
		return ""
	}

	switch curLayer {
	case "handler":
		if hasPathPrefix(imp, "github.com/jackc/pgx") || hasPathPrefix(imp, internalPrefix+"infra/database") {
			return "handler 经 service 访问数据库"
		}
		if hasPathPrefix(imp, "github.com/go-chi/chi") {
			return "路由在 internal/app 集中注册，handler 不直接依赖 chi"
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
	}
	return ""
}

func migrationViolationReason(internalPrefix, imp string) string {
	rel, ok := strings.CutPrefix(imp, internalPrefix)
	if !ok || hasPathPrefix(rel, "infra") {
		return ""
	}
	if isPlatformOrTestDir(rel) {
		return "数据库迁移不依赖应用装配或测试包"
	}
	if _, ok := externalAdapterImport(imp, internalPrefix); ok {
		return "数据库迁移不依赖外部适配器"
	}
	if _, _, isDomain := splitDomainLayer(rel); isDomain {
		return "数据库迁移不依赖业务领域三层（handler/service/dao）"
	}
	return ""
}

func isPlatformOrTestDir(relDir string) bool {
	top, _, _ := strings.Cut(relDir, "/")
	return slices.Contains([]string{"app", "infra", "testenv", "apitest"}, top)
}

func externalAdapterImport(imp, internalPrefix string) (string, bool) {
	rel, ok := strings.CutPrefix(imp, internalPrefix)
	if !ok || rel == "" {
		return "", false
	}
	if hasPathPrefix(rel, "catalog/jellyfin") {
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

func domainLayer(imp, internalPrefix string) (domain, layer string, ok bool) {
	rel, found := strings.CutPrefix(imp, internalPrefix)
	if !found {
		return "", "", false
	}
	return splitDomainLayer(rel)
}

func splitDomainLayer(rel string) (domain, layer string, ok bool) {
	parts := strings.Split(rel, "/")
	if len(parts) < 2 || isPlatformOrTestDir(rel) {
		return "", "", false
	}
	switch last := parts[len(parts)-1]; last {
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
