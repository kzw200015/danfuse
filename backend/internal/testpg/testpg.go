// Package testpg 集中声明临时 PostgreSQL 容器配置，供 cmd/dev（test/schema）与 dbtest 共享同一份配置源。
// 本包不依赖 testing 或 dbtest，避免被 cmd/dev 引入测试标志。
package testpg

import (
	"github.com/kzw200015/gokit/database/pgcontainer"

	"github.com/kzw200015/danfuse/backend/db"
)

// Config 测试与 schema 导出共用的临时 PostgreSQL 容器配置。
var Config = pgcontainer.Config{
	EnvPGDSN:     "DANFUSE_TEST_PG_DSN",
	TemplateName: "danfuse",
	Migrate:      db.Migrate,
}
