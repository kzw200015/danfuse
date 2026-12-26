// Command dev 是后端跨平台开发任务入口。
//
// 用法（在 backend/ 下）：go run ./cmd/dev <command> [args...]
package main

import (
	"github.com/kzw200015/gokit/devcmd"

	"github.com/kzw200015/danfuse/backend/internal/testpg"
)

func main() {
	devcmd.Main(devcmd.Config{
		PG: testpg.Config,
	})
}
