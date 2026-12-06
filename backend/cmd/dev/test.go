package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/testcontainers/testcontainers-go"
	tclog "github.com/testcontainers/testcontainers-go/log"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
)

// goTestValueFlags 是 go test 中接受独立后置参数（非 -flag=val 形式）的常用 flag。
var goTestValueFlags = map[string]bool{
	"-C": true, "-o": true, "-p": true, "-run": true, "-skip": true, "-bench": true,
	"-benchtime": true, "-count": true, "-cpu": true, "-parallel": true, "-timeout": true,
	"-tags": true, "-ldflags": true, "-gcflags": true, "-asmflags": true, "-vet": true,
	"-coverpkg": true, "-coverprofile": true, "-covermode": true, "-outputdir": true,
	"-exec": true, "-fuzz": true, "-fuzztime": true, "-fuzzminimizetime": true,
	"-blockprofile": true, "-cpuprofile": true, "-memprofile": true, "-mutexprofile": true,
	"-trace": true, "-mod": true, "-modfile": true, "-pkgdir": true,
}

func terminateContainer(name string, ctr testcontainers.Container) {
	if err := testcontainers.TerminateContainer(ctr); err != nil {
		fmt.Fprintf(os.Stderr, "terminate %s: %v\n", name, err)
	}
}

// normalizeTestArgs 识别 -short，并在未显式传入包路径时自动补齐 ./...，
// 避免 backend/ 根目录无 .go 文件导致 `go run ./cmd/dev test -race` 这类调用报错。
func normalizeTestArgs(args []string) (normalized []string, short bool) {
	hasPkg := false
	dashDash := -1
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			dashDash = i
			break
		}
		if arg == "-short" || arg == "-short=true" {
			short = true
			continue
		}
		if strings.HasPrefix(arg, "-") {
			if !strings.Contains(arg, "=") && goTestValueFlags[arg] && i+1 < len(args) {
				i++
			}
			continue
		}
		hasPkg = true
	}

	if hasPkg {
		return args, short
	}
	if dashDash >= 0 {
		out := make([]string, 0, len(args)+1)
		out = append(out, args[:dashDash]...)
		out = append(out, "./...")
		out = append(out, args[dashDash:]...)
		return out, short
	}
	return append(append([]string(nil), args...), "./..."), short
}

func cmdTest(ctx context.Context, args []string) error {
	args, short := normalizeTestArgs(args)
	if short {
		return runCmd(ctx, nil, "go", append([]string{"test"}, args...)...)
	}

	tclog.SetDefault(tclog.NewNoopLogger())

	pgCtr, pgDSN, err := dbtest.StartContainer(ctx, 1000)
	if err != nil {
		return err
	}
	defer func() { terminateContainer("postgres", pgCtr) }()

	// 统一迁一次模板库，完成后立即关闭连接：模板库上有连接时不能被并发克隆
	pool, err := database.Connect(ctx, config.Database{DSN: pgDSN}, slog.New(slog.DiscardHandler))
	if err != nil {
		return fmt.Errorf("connect template database: %w", err)
	}
	err = database.Migrate(ctx, pool, slog.New(slog.DiscardHandler))
	pool.Close()
	if err != nil {
		return fmt.Errorf("migrate template database: %w", err)
	}

	env := []string{dbtest.EnvPGDSN + "=" + pgDSN}
	return runCmd(ctx, env, "go", append([]string{"test"}, args...)...)
}
