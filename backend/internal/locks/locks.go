// Package locks 集中登记 danfuse 的分布式租约键与事务级咨询锁命名空间，避免跨领域散落与碰撞。
//
// 全业务短写事务严格遵循单一加锁偏序，防止死锁：
//
//	LockStructure (Shared / Exclusive) -> LockSeasonBinding(id) -> LockBinding(id)
package locks

import (
	"strconv"

	"github.com/kzw200015/gokit/database"
)

// 分布式租约键（leases 表，供 database.TryLease 使用）。
const (
	// LeaseSync 同一时间只跑一次同步，多实例同样成立。
	LeaseSync = "sync"
	// LeaseScheduledFetch 同一时间只跑一轮定时拉取，多实例同样成立。
	LeaseScheduledFetch = "scheduled_fetch"
	// LeaseSeasonBackfillPrefix 按季绑定的键的前缀，见 LeaseSeasonBackfill；SQL 里判断"正在补建"时用它拼出同样的键。
	LeaseSeasonBackfillPrefix = "season_backfill:"
	// LeaseSeasonBindingRefetchPrefix 按季绑定批量重新拉取的键的前缀，见 LeaseSeasonBindingRefetch；
	// SQL 里判断"正在批量重新拉取"时用它拼出同样的键。
	LeaseSeasonBindingRefetchPrefix = "season_binding_refetch:"
)

// LeaseSeasonBackfill 同一个季绑定同一时间只跑一次补建，多实例同样成立；是否正在补建也以它为准。
func LeaseSeasonBackfill(id int64) string {
	return LeaseSeasonBackfillPrefix + strconv.FormatInt(id, 10)
}

// LeaseSeasonBindingRefetch 同一个季绑定同一时间只跑一轮批量重新拉取，多实例同样成立；是否正在批量重新拉取也以它为准。
func LeaseSeasonBindingRefetch(seasonBindingID int64) string {
	return LeaseSeasonBindingRefetchPrefix + strconv.FormatInt(seasonBindingID, 10)
}

// 事务级咨询锁命名空间（pg_advisory_xact_lock 的 classid；调整已发布取值须停机切换）。
const (
	// LockStructure 全局结构锁（无身份 ID）：日常与同步写入持共享锁，结构删除/槽位替换等持排他锁。
	LockStructure database.LockNamespace = 1
	// LockSeasonBinding 身份为 (seasonBindingID)，串行化同一季绑定的表单、条目、槽位、偏移与删除操作。
	LockSeasonBinding database.LockNamespace = 2
	// LockBinding 身份为 (bindingID)，串行化同一绑定的弹幕写入、文件集增删、改标题与删除操作。
	LockBinding database.LockNamespace = 3
	// LockCatalogSource 目录源设置锁（无身份 ID），串行化 catalog_source_settings 与种类子表的启停和保存事务。
	LockCatalogSource database.LockNamespace = 4
)
