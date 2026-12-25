package database

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
)

// 业务短写事务使用的事务级咨询锁（pg_advisory_xact_lock / pg_advisory_xact_lock_shared）：
// 锁随当前事务提交或回滚自动释放，不跨事务占用连接，兼容 PgBouncer transaction pooling。
// 与跨网络 IO 的长时任务互斥（leases 表租约，见 lease.go）正交。
//
// 全业务严格遵循单一加锁偏序，防止死锁：
//
//	LockStructure (Shared / Exclusive) -> LockSeasonBinding(id) -> LockBinding(id)
//
// 采用 PostgreSQL 原生双 int4 重载（classid, objid）：
//   - classid 为 LockNamespace（int32）：跨命名空间绝对零碰撞，且在 pg_locks 中直接可读；
//   - objid 为动态锁键映射的 int32：单 int64 ID（常规自增范围）无损保留原值，多字段或字符串键按 SHA-256 取 32 位。

// LockNamespace 标识一类业务协调边界，直接作为 PostgreSQL advisory lock 的 classid（必须为正整数）。
// 调整已发布命名空间的取值会导致新旧版本实例间不再互斥，变更时须停机切换。
type LockNamespace int32

const (
	// LockStructure 全局结构锁（无身份 ID）：日常与同步写入持共享锁，结构删除/槽位替换等持排他锁。
	LockStructure LockNamespace = 1
	// LockSeasonBinding 身份为 (seasonBindingID)，串行化同一季绑定的表单、条目、槽位、偏移与删除操作。
	LockSeasonBinding LockNamespace = 2
	// LockBinding 身份为 (bindingID)，串行化同一绑定的弹幕写入、文件集增删、改标题与删除操作。
	LockBinding LockNamespace = 3
	// LockCatalogSource 目录源设置锁（无身份 ID），串行化 catalog_source_settings 与种类子表的启停和保存事务。
	LockCatalogSource LockNamespace = 4
)

// LockKey 表示事务级咨询锁的目标身份：命名空间 + 整数身份列表或动态字符串键。
// 通过 NewLockKey 或 NewNamedLockKey 构造。
type LockKey struct {
	namespace LockNamespace
	ids       []int64
	name      string
}

// NewLockKey 用命名空间与任意数量 int64 身份构造锁键（0 个表示命名空间级全局锁，1 个常见自增 ID 原样落入 pg_locks.objid）。
func NewLockKey(namespace LockNamespace, ids ...int64) LockKey {
	return LockKey{
		namespace: namespace,
		ids:       slices.Clone(ids),
	}
}

// NewNamedLockKey 用命名空间与动态字符串键构造锁键（例如外部单号、路径或组合标识）。
func NewNamedLockKey(namespace LockNamespace, name string) LockKey {
	return LockKey{
		namespace: namespace,
		name:      name,
	}
}

// LockMode 必须在入口确定，不先取共享锁再升级排他锁。
type LockMode bool

const (
	LockShared    LockMode = false
	LockExclusive LockMode = true
)

// AdvisoryLock 在当前事务连接上按两段式 (classid, objid) 取事务级咨询锁，提交或回滚时自动释放。
// 同一键的共享锁可并存，排他锁与共享、排他锁均互斥；仅协调遵循同一协议的入口。
// 传入多个键时，内部按 (namespace, name, ids) 的确定性字典序排序后经 pgx.Batch 一次往返取锁，不修改调用方切片；
// 批次内排序不能修正跨调用的逆序取锁，完整锁序仍由业务事务入口负责。
func AdvisoryLock(ctx context.Context, tx pgx.Tx, mode LockMode, keys ...LockKey) error {
	if len(keys) == 0 {
		return nil
	}
	for _, key := range keys {
		if key.namespace <= 0 {
			return fmt.Errorf("lock namespace %d must be positive", key.namespace)
		}
	}

	sql := `SELECT pg_advisory_xact_lock_shared($1::int, $2::int)`
	if mode == LockExclusive {
		sql = `SELECT pg_advisory_xact_lock($1::int, $2::int)`
	}

	if len(keys) == 1 {
		key := keys[0]
		if _, err := tx.Exec(ctx, sql, int32(key.namespace), key.objID()); err != nil {
			return fmt.Errorf("acquire transaction lock %s: %w", key, err)
		}
		return nil
	}

	ordered := slices.Clone(keys)
	slices.SortFunc(ordered, compareLockKey)

	batch := &pgx.Batch{}
	for _, key := range ordered {
		batch.Queue(sql, int32(key.namespace), key.objID())
	}
	results := tx.SendBatch(ctx, batch)
	defer func() { _ = results.Close() }()
	for _, key := range ordered {
		if _, err := results.Exec(); err != nil {
			return fmt.Errorf("acquire transaction lock %s: %w", key, err)
		}
	}
	if err := results.Close(); err != nil {
		return fmt.Errorf("finish transaction locks: %w", err)
	}
	return nil
}

func compareLockKey(a, b LockKey) int {
	if c := cmp.Compare(a.namespace, b.namespace); c != 0 {
		return c
	}
	if c := cmp.Compare(a.name, b.name); c != 0 {
		return c
	}
	return slices.Compare(a.ids, b.ids)
}

func (k LockKey) objID() int32 {
	if k.name == "" {
		switch len(k.ids) {
		case 0:
			return 0
		case 1:
			// 正常自增 ID（[1, 2^31-1]）严格 1:1 零碰撞且在 pg_locks.objid 直接可读；
			// 负数或超大 ID 异或折叠到合法 int32，避免溢出报错。
			return int32(k.ids[0] ^ (k.ids[0] >> 32))
		}
	}

	// 多字段或动态字符串键：定长编码后取 SHA-256 前 4 字节映射到 int32。
	// classid 已按命名空间硬隔离；同命名空间短事务活跃锁极少，罕见哈希碰撞仅增加短暂串行等待，不影响互斥正确性。
	h := sha256.New()
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(len(k.ids)))
	h.Write(buf[:])
	for _, id := range k.ids {
		binary.BigEndian.PutUint64(buf[:], uint64(id))
		h.Write(buf[:])
	}
	binary.BigEndian.PutUint64(buf[:], uint64(len(k.name)))
	h.Write(buf[:])
	h.Write([]byte(k.name))

	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return int32(binary.BigEndian.Uint32(sum[:4]))
}

func (k LockKey) String() string {
	if k.name != "" {
		return fmt.Sprintf("ns=%d name=%q", k.namespace, k.name)
	}
	return fmt.Sprintf("ns=%d ids=%v", k.namespace, k.ids)
}
