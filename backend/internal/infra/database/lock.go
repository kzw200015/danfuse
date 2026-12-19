package database

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// 业务短写事务使用的事务级咨询锁（pg_advisory_xact_lock / pg_advisory_xact_lock_shared）：
// 锁随当前事务提交或回滚自动释放，不跨事务占用连接，兼容 PgBouncer transaction pooling。
// 与跨网络 IO 的长时任务互斥（leases 表租约，见 lease.go）正交。
//
// 全业务严格遵循单一加锁偏序，防止死锁：
//
//	Structure (Shared / Exclusive) -> SeasonBinding(id) -> Binding(id)
//
// 使用 PostgreSQL 原生双 int4 重载（classid, objid），在 pg_locks 中天然按命名空间与对象分列。
const (
	lockClassStructure     int32 = 1
	lockClassSeasonBinding int32 = 2
	lockClassBinding       int32 = 3
)

// lockObjID 将 int64 实体 ID 映射到 int32 objid：正常自增 ID（[1, 2^31-1]）严格 1:1 零碰撞；
// 负数或超大 ID（如 math.MaxInt64）异或折叠到合法 int32，无范围报错，后续查库自然返回 404。
// 单事务不会在同一命名空间获取两把对象锁，因此极端折叠不会引入死锁。
func lockObjID(id int64) int32 {
	return int32(id ^ (id >> 32))
}

// LockStructureShared 获取全局结构共享锁：日常写入与同步写入持此锁，彼此完全并发，
// 仅在有结构删除/槽位替换等排他操作时排队。
func LockStructureShared(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared($1::int, 0)`, lockClassStructure); err != nil {
		return fmt.Errorf("acquire shared structure lock: %w", err)
	}
	return nil
}

// LockStructureExclusive 获取全局结构排他锁：目录级联删除、删除季绑定、保存季绑定表单、
// 补建替换已有槽位等会级联删绑定或回收 file_sets 的操作持此锁，排空在途子写入。
func LockStructureExclusive(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1::int, 0)`, lockClassStructure); err != nil {
		return fmt.Errorf("acquire exclusive structure lock: %w", err)
	}
	return nil
}

// LockSeasonBinding 获取指定季绑定的排他锁，串行化同一季绑定的表单、条目、槽位、偏移与删除操作。
func LockSeasonBinding(ctx context.Context, tx pgx.Tx, id int64) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1::int, $2::int)`, lockClassSeasonBinding, lockObjID(id)); err != nil {
		return fmt.Errorf("acquire season binding lock %d: %w", id, err)
	}
	return nil
}

// LockBinding 获取指定绑定的排他锁，串行化同一绑定的弹幕写入、文件集增删、改标题与删除操作。
func LockBinding(ctx context.Context, tx pgx.Tx, id int64) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1::int, $2::int)`, lockClassBinding, lockObjID(id)); err != nil {
		return fmt.Errorf("acquire binding lock %d: %w", id, err)
	}
	return nil
}
