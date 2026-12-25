// Command dev 是后端跨平台开发任务入口，替代原 shell 脚本。
//
// 用法（在 backend/ 下）：go run ./cmd/dev <command> [args...]
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

const usageText = `用法：go run ./cmd/dev <command> [args...]

命令：
  run [config]         编译并启动服务（默认 CONFIG=configs/config.yaml，默认 :8080）
  build                编译二进制到 bin/server
  migrate [config]     执行未应用的数据库迁移后退出（仅需数据库配置）
  generate             改了迁移之后：同步 sqlc 代码和 db/schema.sql（需要 Docker）
  sqlc                 重新生成 sqlc 代码
  schema               在临时 postgres 容器跑迁移并导出 db/schema.sql（需要 Docker）
  migration <name>     新建 goose SQL 迁移文件
  lint                 执行 golangci-lint 检查
  fmt                  格式化 Go 代码
  test [args...]       起共享临时 PG 容器跑 go test（默认 ./...，需要 Docker）
  tidy                 整理 Go 模块依赖
`

func main() {
	if err := runMain(os.Args[1:]); err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			if code := exitErr.ExitCode(); code >= 0 {
				os.Exit(code)
			}
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runMain(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Print(usageText)
		return nil
	}

	origWD, err := os.Getwd()
	if err != nil {
		return err
	}
	if err := chdirBackendRoot(); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cmd, rest := args[0], args[1:]
	switch cmd {
	case "build":
		return cmdBuild(ctx)
	case "run":
		return cmdRun(ctx, origWD, rest)
	case "migrate":
		return cmdMigrate(ctx, origWD, rest)
	case "migration":
		return cmdMigration(ctx, rest)
	case "sqlc":
		return cmdSQLC(ctx)
	case "schema":
		return cmdSchema(ctx)
	case "generate":
		return cmdGenerate(ctx)
	case "lint":
		return cmdLint(ctx)
	case "fmt":
		return cmdFmt(ctx)
	case "test":
		return cmdTest(ctx, rest)
	case "tidy":
		return runCmd(ctx, nil, "go", "mod", "tidy")
	default:
		return fmt.Errorf("unknown command: %s\n\n%s", cmd, usageText)
	}
}

func chdirBackendRoot() error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return os.Chdir(dir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return errors.New("backend/go.mod not found: run from the backend/ directory")
		}
		dir = parent
	}
}

func resolveConfig(origWD string, args []string) string {
	if len(args) > 0 && args[0] != "" {
		if filepath.IsAbs(args[0]) {
			return args[0]
		}
		return filepath.Join(origWD, args[0])
	}
	if cfg := os.Getenv("CONFIG"); cfg != "" {
		if filepath.IsAbs(cfg) {
			return cfg
		}
		return filepath.Join(origWD, cfg)
	}
	return filepath.Join("configs", "config.yaml")
}

func serverBinary() string {
	name := "server"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join("bin", name)
}

func cmdBuild(ctx context.Context) error {
	return runCmd(ctx, nil, "go", "build", "-o", serverBinary(), "./cmd/server")
}

func cmdRun(ctx context.Context, origWD string, args []string) error {
	if err := cmdBuild(ctx); err != nil {
		return err
	}
	return execReplace(ctx, serverBinary(), []string{"-config", resolveConfig(origWD, args)})
}

func cmdMigrate(ctx context.Context, origWD string, args []string) error {
	return runCmd(ctx, nil, "go", "run", "./cmd/server", "-migrate-only", "-config", resolveConfig(origWD, args))
}

func cmdMigration(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "" {
		return errors.New("usage: go run ./cmd/dev migration <migration_name>")
	}
	version, err := gooseVersion(ctx)
	if err != nil {
		return err
	}
	return runCmd(ctx, nil, "go", "run", "github.com/pressly/goose/v3/cmd/goose@"+version, "-dir", filepath.Join("db", "migrations"), "create", args[0], "sql")
}

func gooseVersion(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "go", "list", "-m", "-f", "{{.Version}}", "github.com/pressly/goose/v3").Output()
	if err != nil {
		return "", fmt.Errorf("resolve goose version: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func cmdSQLC(ctx context.Context) error {
	return runCmd(ctx, nil, "sqlc", "generate")
}

func cmdGenerate(ctx context.Context) error {
	if err := cmdSQLC(ctx); err != nil {
		return err
	}
	return cmdSchema(ctx)
}

func cmdLint(ctx context.Context) error {
	return runCmd(ctx, nil, "golangci-lint", "run", "./...")
}

func cmdFmt(ctx context.Context) error {
	return runCmd(ctx, nil, "golangci-lint", "fmt", "./...")
}

func runCmd(ctx context.Context, extraEnv []string, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	return cmd.Run()
}
