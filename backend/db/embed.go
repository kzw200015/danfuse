// Package db 存放数据库迁移（goose），以及由迁移生成、用来查看的表结构 schema.sql（go run ./cmd/dev schema）。
// 迁移文件通过 embed 打包进二进制，服务启动时自动执行。
package db

import "embed"

// Migrations 内嵌 migrations 目录下的 SQL 迁移文件；Go 数据迁移经 migrations.GoMigrations 注册给 goose。
//
//go:embed migrations/*.sql
var Migrations embed.FS
