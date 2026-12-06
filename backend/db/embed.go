// Package db 存放数据库迁移（goose），以及由迁移生成、用来查看的表结构 schema.sql（go run ./cmd/dev schema）。
// 迁移文件通过 embed 打包进二进制，服务启动时自动执行。
package db

import "embed"

// Migrations 内嵌整个 migrations 目录，goose 只读取其中以版本号开头的 .sql、.go 文件。
//
//go:embed migrations
var Migrations embed.FS
