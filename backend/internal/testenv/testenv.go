// Package testenv 测试用的环境：在 dbtest 的独立库上按 app.New 的依赖关系组装各领域的 service（New / NewWithPool），
// 以及各领域的测试共用的辅助函数和假适配器：假目录源 FakeCatalog（catalog.go）、假源适配器 FakeCollector / FakeLinkAdapter（source.go）。
// 与业务无关的断言在 testutil。用到数据库的测试包仍要在 TestMain 里调用 dbtest.Main(m)：
//
//	env := testenv.New(t, adapter)
//	testenv.SeedEpisodes(t, env.Pool)
package testenv

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	bindingsvc "github.com/kzw200015/danfuse/backend/internal/binding/service"
	blockwordsvc "github.com/kzw200015/danfuse/backend/internal/blockword/service"
	"github.com/kzw200015/danfuse/backend/internal/catalog"
	catalogsvc "github.com/kzw200015/danfuse/backend/internal/catalog/service"
	dandansvc "github.com/kzw200015/danfuse/backend/internal/dandan/service"
	exportsvc "github.com/kzw200015/danfuse/backend/internal/export/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/background"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	seasonbindingsvc "github.com/kzw200015/danfuse/backend/internal/seasonbinding/service"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

// Env 按 app.New 的依赖关系组装好的各领域 service。常驻后台任务默认未注册，
// 需要时在 synctest 气泡里调用 StartBackground 启动；测试结束时自动 Shutdown Background。
type Env struct {
	Pool           *pgxpool.Pool
	Background     *background.Manager
	Settings       *settingssvc.Service
	Bindings       *bindingsvc.Service
	SeasonBindings *seasonbindingsvc.Service // 追更的时间规则取配置项的默认值
	Catalog        *catalogsvc.Service
	BlockedWords   *blockwordsvc.Service
	Dandan         *dandansvc.Service
	Export         *exportsvc.Service
}

// New 在独立的库上组装各领域的 service，-short 时跳过当前测试。
// 源适配器只注册 adapters；目录源是空的 FakeCatalog，只用来生成剧详情里的链接。
func New(t testing.TB, adapters ...source.Adapter) *Env {
	t.Helper()
	return NewWithPool(t, dbtest.Pool(t), adapters...)
}

// NewWithPool 用给定的连接池组装，例如在 testing/synctest 的气泡里新建的连接池。
// 构造时以默认配置执行一次幂等的 Settings.Bootstrap，确保系统设置表已就绪。
func NewWithPool(t testing.TB, pool *pgxpool.Pool, adapters ...source.Adapter) *Env {
	t.Helper()
	logger := Logger(t)
	defaults := settings.Defaults()
	initialSettings, err := settingssvc.Bootstrap(t.Context(), pool, &defaults, logger)
	if err != nil {
		t.Fatalf("bootstrap default settings: %v", err)
	}
	sources := source.NewRegistry(adapters...)
	bg := background.NewManager()
	t.Cleanup(bg.Shutdown) // 在关闭连接池之前停掉在途后台任务
	settingsSvc := settingssvc.NewService(pool, bg, initialSettings, nil, logger)
	bindings := bindingsvc.NewService(pool, sources, bg, logger)
	seasonBindings := seasonbindingsvc.NewService(pool, sources, bindings, bg, settingsSvc.Follow, logger)
	settingsSvc.Subscribe(settingssvc.GroupFollow, func(settingssvc.Snapshot) { seasonBindings.WakeFollow() })
	blockedWords := blockwordsvc.NewService(pool)
	return &Env{
		Pool:           pool,
		Background:     bg,
		Settings:       settingsSvc,
		Bindings:       bindings,
		SeasonBindings: seasonBindings,
		Catalog:        catalogsvc.NewService(pool, testutil.Static[catalog.Source](&FakeCatalog{}), bindings, seasonBindings),
		BlockedWords:   blockedWords,
		Dandan:         dandansvc.NewService(pool, bindings, blockedWords, settingsSvc.ChConvert),
		Export:         exportsvc.NewService(pool),
	}
}

// SyncTest 在 synctest 气泡里运行 f，f 拿到一个新库的连接池。
// 气泡里的时间是假的，synctest.Wait 等到后台的任务结束、Run 回到等待状态，测试不靠 sleep 等时序。
// 连接池在气泡里创建、在气泡里关闭：pgx 连接内部的 channel 不能跨气泡使用。
// f 结束时检查不变量（AssertInvariants）。
func SyncTest(t *testing.T, f func(t *testing.T, pool *pgxpool.Pool)) {
	t.Helper()
	cfg := dbtest.Config(t)
	synctest.Test(t, func(t *testing.T) {
		pool := dbtest.Open(t, cfg)
		f(t, pool)
		AssertInvariants(t, pool)
	})
}

// AssertInvariants 检查任何时候都成立的数据库不变量：
//  1. bindings.danmaku_count == count(danmaku)
//  2. bindings.max_time_ms == GREATEST(0, max(danmaku.time_ms))
//  3. 1:1 bindings <-> binding_remotes / binding_file_sources 且不跨 kind
//  4. 1:1 season_bindings <-> season_binding_collections；folder 无 collection 子表、无 collection_items 且 >= 1 folder_entries
//  5. 槽位绑定同季同类型，且文件槽位的 file_set_id 指向同 season_binding_id 的文件夹条目
//  6. 每个 file_set 至少包含 1 份 file_set_files
//  7. 无孤立 file_sets（每条均被 binding_file_sources 或 season_binding_folder_entries 引用）
//  8. 独立文件绑定的 file_set 不与文件夹条目或其他独立绑定共享
//  9. 目录源主子表形态 1:1（kind = 'jellyfin' 必有且仅有 1 行子表，kind = ” 必无子表行）
func AssertInvariants(t testing.TB, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background() // 在 t.Cleanup 里调用时 t.Context() 已经取消

	rows, err := pool.Query(ctx, `
		SELECT b.id, b.danmaku_count, count(d.source_id)
		FROM bindings b
		LEFT JOIN danmaku d ON d.binding_id = b.id
		GROUP BY b.id
		HAVING b.danmaku_count <> count(d.source_id)`)
	if err != nil {
		t.Fatal(err)
	}
	mismatches, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([3]int64, error) {
		var m [3]int64
		err := row.Scan(&m[0], &m[1], &m[2])
		return m, err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range mismatches {
		t.Errorf("绑定 %d 的 danmaku_count 为 %d，实际有 %d 条弹幕", m[0], m[1], m[2])
	}

	var badMaxTimes []int64
	err = pool.QueryRow(ctx, `
		SELECT coalesce(array_agg(b.id ORDER BY b.id), '{}')
		FROM bindings b
		WHERE b.max_time_ms <> GREATEST(0, (SELECT max(time_ms) FROM danmaku d WHERE d.binding_id = b.id))`).Scan(&badMaxTimes)
	if err != nil {
		t.Fatal(err)
	}
	if len(badMaxTimes) > 0 {
		t.Errorf("绑定 %v 的 max_time_ms 与实际最晚一条弹幕的时间不符", badMaxTimes)
	}

	for _, check := range []struct {
		message string // %v 为违反的行的 ID
		sql     string // 选出违反的行的 ID
	}{
		{"绑定 %v 与子表（binding_remotes / binding_file_sources）不满足 1:1 或存在跨 kind 子表行", `
			SELECT b.id
			FROM bindings b
			LEFT JOIN binding_remotes br ON br.binding_id = b.id
			LEFT JOIN binding_file_sources bfs ON bfs.binding_id = b.id
			WHERE (b.kind = 'remote' AND (br.binding_id IS NULL OR bfs.binding_id IS NOT NULL))
			   OR (b.kind = 'file' AND (bfs.binding_id IS NULL OR br.binding_id IS NOT NULL))`},
		{"合集季绑定 %v 缺少 season_binding_collections 子表行", `
			SELECT sb.id
			FROM season_bindings sb
			LEFT JOIN season_binding_collections sbc ON sbc.season_binding_id = sb.id
			WHERE sb.kind = 'collection'
			  AND sbc.season_binding_id IS NULL`},
		{"文件夹季绑定 %v 存在 season_binding_collections 子表行", `
			SELECT sb.id
			FROM season_bindings sb
			WHERE sb.kind = 'folder'
			  AND EXISTS (SELECT 1 FROM season_binding_collections sbc WHERE sbc.season_binding_id = sb.id)`},
		{"文件夹季绑定 %v 存在合集条目表行（season_binding_collection_items）", `
			SELECT sb.id
			FROM season_bindings sb
			WHERE sb.kind = 'folder'
			  AND EXISTS (SELECT 1 FROM season_binding_collection_items i WHERE i.season_binding_id = sb.id)`},
		{"文件夹季绑定 %v 没有任何文件夹条目（season_binding_folder_entries）", `
			SELECT sb.id
			FROM season_bindings sb
			WHERE sb.kind = 'folder'
			  AND NOT EXISTS (SELECT 1 FROM season_binding_folder_entries fe WHERE fe.season_binding_id = sb.id)`},
		{"绑定 %v 所在的集不属于建出它的季绑定的季", `
			SELECT b.id
			FROM bindings b
			JOIN episodes e ON e.id = b.episode_id
			JOIN season_bindings sb ON sb.id = b.season_binding_id
			WHERE e.season_id <> sb.season_id`},
		{"绑定 %v 与建出它的季绑定种类不符：远端绑定只能由合集季绑定、文件绑定只能由文件夹季绑定建出", `
			SELECT b.id
			FROM bindings b
			JOIN season_bindings sb ON sb.id = b.season_binding_id
			WHERE (b.kind = 'remote') <> (sb.kind = 'collection')`},
		{"槽位文件绑定 %v 的 file_set_id 未指向所属季绑定的文件夹条目", `
			SELECT b.id
			FROM bindings b
			LEFT JOIN binding_file_sources bfs ON bfs.binding_id = b.id
			LEFT JOIN season_binding_folder_entries fe ON fe.file_set_id = bfs.file_set_id
			WHERE b.season_binding_id IS NOT NULL
			  AND b.kind = 'file'
			  AND (fe.id IS NULL OR fe.season_binding_id <> b.season_binding_id)`},
		{"文件集 %v 没有任何弹幕文件（file_set_files）", `
			SELECT fs.id
			FROM file_sets fs
			WHERE NOT EXISTS (SELECT 1 FROM file_set_files fsf WHERE fsf.file_set_id = fs.id)`},
		{"存在孤立文件集 %v（未被任何绑定或文件夹条目引用）", `
			SELECT fs.id
			FROM file_sets fs
			WHERE NOT EXISTS (SELECT 1 FROM binding_file_sources bfs WHERE bfs.file_set_id = fs.id)
			  AND NOT EXISTS (SELECT 1 FROM season_binding_folder_entries fe WHERE fe.file_set_id = fs.id)`},
		{"独立文件绑定 %v 与文件夹条目或其他绑定共享了同一个 file_set", `
			SELECT bfs.binding_id
			FROM binding_file_sources bfs
			JOIN bindings b ON b.id = bfs.binding_id
			WHERE b.season_binding_id IS NULL
			  AND (
			      EXISTS (SELECT 1 FROM season_binding_folder_entries fe WHERE fe.file_set_id = bfs.file_set_id)
			      OR EXISTS (SELECT 1 FROM binding_file_sources o WHERE o.file_set_id = bfs.file_set_id AND o.binding_id <> bfs.binding_id)
			  )`},
		{"目录源设置 %v 的主子表形态不满足 1:1（kind = 'jellyfin' 必须对应唯一子表行，kind = '' 不得存在子表行）", `
			SELECT cs.id
			FROM catalog_source_settings cs
			LEFT JOIN catalog_source_jellyfin_settings jf ON jf.catalog_source_id = cs.id
			WHERE (cs.kind = 'jellyfin' AND jf.catalog_source_id IS NULL)
			   OR (cs.kind = '' AND jf.catalog_source_id IS NOT NULL)`},
	} {
		var ids []int64
		if err := pool.QueryRow(ctx, `SELECT coalesce(array_agg(id ORDER BY id), '{}') FROM (`+check.sql+`) AS v (id)`).Scan(&ids); err != nil {
			t.Fatal(err)
		}
		if len(ids) > 0 {
			t.Errorf(check.message, ids)
		}
	}
}

// StartBackground 依次调用 starters.Start 注册常驻任务并登记测试结束时的优雅停机，
// 等启动初始化收尾后返回（要在 synctest 的气泡里调用）。
// 返回的 stop 关闭后台管理器并等全部任务退出；测试结束时也会自动调用。
func StartBackground(t testing.TB, bg *background.Manager, starters ...interface{ Start() error }) (stop func()) {
	t.Helper()
	stop = bg.Shutdown
	t.Cleanup(stop) // 在关闭连接池之前
	for _, s := range starters {
		if err := s.Start(); err != nil {
			t.Fatalf("start background service %T: %v", s, err)
		}
	}
	synctest.Wait()
	return stop
}

// Logger 日志写进测试输出，只在失败或 -v 时显示。
func Logger(t testing.TB) *slog.Logger {
	return SlogTo(t.Output())
}

// SlogTo 文本格式的日志写进 w。
func SlogTo(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, nil))
}

// SeedEpisodes 写入一部剧、一季、两集，集 ID 为 1、2。
func SeedEpisodes(t testing.TB, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(t.Context(), `
		INSERT INTO series (type, title) VALUES ('tv', '星海旅人');
		INSERT INTO seasons (series_id, number) VALUES (1, 1);
		INSERT INTO episodes (season_id, number, duration) VALUES (1, 1, 1420), (1, 2, 1440);`)
	if err != nil {
		t.Fatal(err)
	}
}

// QueryInt 执行只返回一个整数的查询。
func QueryInt(t testing.TB, pool *pgxpool.Pool, sql string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// LockedBuffer 可以在多个 goroutine 里写的日志缓冲。
type LockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *LockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *LockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
