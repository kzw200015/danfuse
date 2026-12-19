package database

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// ErrLockIDOutOfRange 对象咨询锁收到超出 [0, 2^56-1] 有效范围的 ID 时返回。
var ErrLockIDOutOfRange = errors.New("advisory lock id out of range")

// 业务短写事务使用的事务级咨询锁（pg_advisory_xact_lock / pg_advisory_xact_lock_shared）：
// 锁随当前事务提交或回滚自动释放，不跨事务占用连接，兼容 PgBouncer transaction pooling。
// 与跨网络 IO 的长时任务互斥（leases 表租约，见 lease.go）正交。
//
// 全业务严格遵循单一加锁偏序，防止死锁：
//
//	Structure (Shared / Exclusive) -> SeasonBinding(id) -> Binding(id)
const (
	// 64 位锁键高 8 位存放命名空间，低 56 位存放非负对象 ID（命名空间 < 128 保持正 int64）。
	lockNSStructure     int64 = 1
	lockNSSeasonBinding int64 = 2
	lockNSBinding       int64 = 3

	maxAdvisoryLockID int64 = (1 << 56) - 1

	structureLockKey = lockNSStructure << 56
)

func advisoryLockKey(ns, id int64) (int64, error) {
	if id < 0 || id > maxAdvisoryLockID {
		return 0, fmt.Errorf("%w: %d not in [0, %d]", ErrLockIDOutOfRange, id, maxAdvisoryLockID)
	}
	return (ns << 56) | id, nil
}

// LockStructureShared 获取全局结构共享锁：日常写入与同步写入持此锁，彼此完全并发，
// 仅在有结构删除/槽位替换等排他操作时排队。
func LockStructureShared(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared($1)`, structureLockKey); err != nil {
		return fmt.Errorf("acquire shared structure lock: %w", err)
	}
	return nil
}

// LockStructureExclusive 获取全局结构排他锁：目录级联删除、删除季绑定、保存季绑定表单、
// 补建替换已有槽位等会级联删绑定或回收 file_sets 的操作持此锁，排空在途子写入。
func LockStructureExclusive(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, structureLockKey); err != nil {
		return fmt.Errorf("acquire exclusive structure lock: %w", err)
	}
	return nil
}

// LockSeasonBinding 获取指定季绑定的排他锁，串行化同一季绑定的表单、条目、槽位、偏移与删除操作。
func LockSeasonBinding(ctx context.Context, tx pgx.Tx, id int64) error {
	key, err := advisoryLockKey(lockNSSeasonBinding, id)
	if err != nil {
		return fmt.Errorf("lock season binding %d: %w", id, err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, key); err != nil {
		return fmt.Errorf("acquire season binding lock %d: %w", id, err)
	}
	return nil
}

// LockBinding 获取指定绑定的排他锁，串行化同一绑定的弹幕写入、文件集增删、改标题与删除操作。
func LockBinding(ctx context.Context, tx pgx.Tx, id int64) error {
	key, err := advisoryLockKey(lockNSBinding, id)
	if err != nil {
		return fmt.Errorf("lock binding %d: %w", id, err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, key); err != nil {
		return fmt.Errorf("acquire binding lock %d: %w", id, err)
	}
	return nil
}
