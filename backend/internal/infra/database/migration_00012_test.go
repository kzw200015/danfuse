package database_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
)

// seed00011 在 00011 的表结构上造出涵盖全量形态的样本数据：
//   - 2 集本地剧集（5 集）：
//   - 绑定 1：第 1 集上的独立 B 站链接绑定（active，含 duration/fetch 时间/danmaku_count/max_time_ms，2 条弹幕）
//   - 绑定 2：第 1 集上的独立非 B 站链接绑定（dead，adapter='other'，1 条弹幕）
//   - 绑定 3：第 2 集上的独立多文件绑定（2 个文件有明确的 id 顺序与 uploaded_at，1 条弹幕）
//   - 季绑定 1（collection，numbered_by_rule=false，follow=true，active，含 2 个条目），建出槽位链接绑定 4（第 3 集）
//   - 季绑定 2（collection，numbered_by_rule=true，follow=false，dead，含 last_error）
//   - 季绑定 3（folder），含 2 个文件夹条目：
//   - 条目 10（label='01'，2 个文件按 id 排序），建出槽位文件绑定 5（第 4 集）
//   - 条目 11（label='SP'，1 个文件），尚未建出槽位绑定（未分配条目）
func seed00011(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	exec(t, pool, `
INSERT INTO series (type, title) VALUES ('tv', '测试剧集');
INSERT INTO seasons (series_id, number) VALUES (1, 1);
INSERT INTO episodes (season_id, number) VALUES (1, 1), (1, 2), (1, 3), (1, 4), (1, 5);

INSERT INTO season_bindings (
    season_id, kind, adapter, ref, link, title, mapping_from, mapping_to,
    episode_patterns, numbered_by_rule, follow, status, last_error, last_checked_at
) VALUES
    (1, 'collection', 'bilibili', '{"kind":"bangumi","seasonId":101}', 'https://www.bilibili.com/bangumi/play/ss101',
     '合集A', 1, 1, '{"(?i)ep(?P<episode>\\d+)"}', false, true, 'active', NULL, '2026-01-01T00:00:00Z'),
    (1, 'collection', 'bilibili', '{"kind":"ugcSeason","seasonId":202,"mid":7}', 'https://space.bilibili.com/7/lists/202?type=season',
     '合集B', 1, 1, '{"(\\d+)"}', true, false, 'dead', '合集已失效', '2026-01-02T00:00:00Z');

INSERT INTO season_bindings (
    season_id, kind, title, mapping_from, mapping_to, episode_patterns, follow, status
) VALUES
    (1, 'folder', '本地文件夹', 1, 1, '{"(?i)ep(?P<episode>\\d+)"}', false, 'active');

INSERT INTO season_binding_items (season_binding_id, ref, "position", number, label, last_error, last_error_at)
VALUES
    (1, '{"kind":"episode","epId":1001}', 1, 3, '第3话', NULL, NULL),
    (1, '{"kind":"episode","epId":1002}', 2, NULL, '预告', '未匹配到本地集', '2026-01-01T01:00:00Z'),
    (2, '{"kind":"video","aid":2001,"page":1}', 1, NULL, '01', NULL, NULL);

INSERT INTO season_binding_entries (id, season_binding_id, label, "position")
OVERRIDING SYSTEM VALUE
VALUES
    (10, 3, '01', 1),
    (11, 3, 'SP', 2);
SELECT setval(pg_get_serial_sequence('season_binding_entries', 'id'), 11, true);

INSERT INTO season_binding_entry_files (entry_id, name, sha256, size, content)
VALUES
    (10, 'second_inserted_first.xml', '\x1001', 4, 'f10a'),
    (10, 'first_inserted_second.xml', '\x1002', 4, 'f10b'),
    (11, 'sp.xml', '\x1101', 3, 'f11');

INSERT INTO bindings (
    episode_id, kind, adapter, ref, "offset", status, content_version, danmaku_count,
    title, duration, last_fetched_at, fetch_attempted_at, created_at, season_binding_id,
    file_count, max_time_ms, entry_id
) VALUES
    (1, 'link', 'bilibili', '{"kind":"video","aid":1,"page":1}', 1.5, 'active', 2, 2,
     'B站链接', 1440, '2026-01-03T00:00:00Z', '2026-01-03T00:00:00Z', '2026-01-01T10:00:00Z', NULL,
     0, 12000, NULL),
    (1, 'link', 'other', '{"id":"ext-1"}', -0.5, 'dead', 1, 1,
     '其他平台', 0, NULL, '2026-01-03T01:00:00Z', '2026-01-01T11:00:00Z', NULL,
     0, 5000, NULL),
    (2, 'file', NULL, NULL, 0, 'active', 1, 1,
     '手动多文件', NULL, NULL, NULL, '2026-01-01T12:00:00Z', NULL,
     2, 3000, NULL),
    (3, 'link', 'bilibili', '{"kind":"episode","epId":1001}', 0, 'active', 1, 0,
     '合集槽位', 1420, '2026-01-03T02:00:00Z', '2026-01-03T02:00:00Z', '2026-01-01T13:00:00Z', 1,
     0, 0, NULL),
    (4, 'file', NULL, NULL, 2.0, 'active', 1, 0,
     '01', NULL, NULL, NULL, '2026-01-01T14:00:00Z', 3,
     0, 0, 10);

INSERT INTO binding_files (binding_id, name, sha256, size, content, uploaded_at)
VALUES
    (3, 'z_first.xml', '\x3001', 3, 'd3a', '2026-01-02T08:00:00Z'),
    (3, 'a_second.xml', '\x3002', 3, 'd3b', '2026-01-02T09:00:00Z');

INSERT INTO danmaku (binding_id, source_id, time_ms, mode, color, text)
VALUES
    (1, 9001, 1000, 1, 16777215, 'bili-1'),
    (1, 9002, 12000, 5, 16711680, 'bili-2'),
    (2, 7001, 5000, 4, 65280, 'other-1'),
    (3, 8001, 3000, 1, 255, 'file-1');
`)
}

func TestMigration00012UpAndDown(t *testing.T) {
	t.Parallel()
	m := dbtest.NewMigrator(t)
	m.UpTo(t, 11)
	seed00011(t, m.Pool)

	const constraintsQuery = `
SELECT conname, contype::text, pg_get_constraintdef(oid) AS def
FROM pg_constraint
WHERE conrelid IN ('bindings'::regclass, 'season_bindings'::regclass, 'danmaku'::regclass)
ORDER BY conrelid::regclass::text, conname`
	const indexesQuery = `
SELECT tablename, indexname, indexdef
FROM pg_indexes
WHERE schemaname = 'public'
  AND tablename IN ('bindings', 'season_bindings', 'danmaku', 'binding_files', 'season_binding_entries', 'season_binding_entry_files', 'season_binding_items')
ORDER BY tablename, indexname`

	constraints00011 := queryJSON(t, m.Pool, constraintsQuery)
	indexes00011 := queryJSON(t, m.Pool, indexesQuery)

	m.UpTo(t, 12)

	// 1. bindings 主表与子表（binding_remotes、binding_file_sources）
	assertRows(t, m.Pool, `
SELECT id, episode_id, kind, title, "offset", content_version, danmaku_count, max_time_ms, season_binding_id
FROM bindings ORDER BY id`, `[
		{"id": 1, "episode_id": 1, "kind": "remote", "title": "B站链接", "offset": 1.5, "content_version": 2, "danmaku_count": 2, "max_time_ms": 12000, "season_binding_id": null},
		{"id": 2, "episode_id": 1, "kind": "remote", "title": "其他平台", "offset": -0.5, "content_version": 1, "danmaku_count": 1, "max_time_ms": 5000, "season_binding_id": null},
		{"id": 3, "episode_id": 2, "kind": "file", "title": "手动多文件", "offset": 0, "content_version": 1, "danmaku_count": 1, "max_time_ms": 3000, "season_binding_id": null},
		{"id": 4, "episode_id": 3, "kind": "remote", "title": "合集槽位", "offset": 0, "content_version": 1, "danmaku_count": 0, "max_time_ms": 0, "season_binding_id": 1},
		{"id": 5, "episode_id": 4, "kind": "file", "title": "01", "offset": 2, "content_version": 1, "danmaku_count": 0, "max_time_ms": 0, "season_binding_id": 3}
	]`)

	assertRows(t, m.Pool, `
SELECT binding_id, episode_id, kind, adapter, ref, duration, status,
       last_fetched_at IS NOT NULL AS has_fetched,
       fetch_attempted_at IS NOT NULL AS has_attempted
FROM binding_remotes ORDER BY binding_id`, `[
		{"binding_id": 1, "episode_id": 1, "kind": "remote", "adapter": "bilibili", "ref": {"kind": "video", "aid": 1, "page": 1}, "duration": 1440, "status": "active", "has_fetched": true, "has_attempted": true},
		{"binding_id": 2, "episode_id": 1, "kind": "remote", "adapter": "other", "ref": {"id": "ext-1"}, "duration": 0, "status": "dead", "has_fetched": false, "has_attempted": true},
		{"binding_id": 4, "episode_id": 3, "kind": "remote", "adapter": "bilibili", "ref": {"kind": "episode", "epId": 1001}, "duration": 1420, "status": "active", "has_fetched": true, "has_attempted": true}
	]`)

	// 2. 文件集与文件集文件顺序、file_count、uploaded_at 与槽位关联
	assertRows(t, m.Pool, `
SELECT bfs.binding_id, b.season_binding_id, fs.file_count,
       array_agg(fsf.name ORDER BY fsf.id) AS names,
       array_agg(convert_from(fsf.content, 'UTF8') ORDER BY fsf.id) AS contents,
       bool_and(fsf.uploaded_at IS NOT NULL) AS all_have_uploaded_at,
       bool_and(fsf.uploaded_at IS NULL) AS all_null_uploaded_at
FROM binding_file_sources bfs
JOIN bindings b ON b.id = bfs.binding_id
JOIN file_sets fs ON fs.id = bfs.file_set_id
JOIN file_set_files fsf ON fsf.file_set_id = fs.id
GROUP BY bfs.binding_id, b.season_binding_id, fs.file_count
ORDER BY bfs.binding_id`, `[
		{"binding_id": 3, "season_binding_id": null, "file_count": 2, "names": ["z_first.xml", "a_second.xml"], "contents": ["d3a", "d3b"], "all_have_uploaded_at": true, "all_null_uploaded_at": false},
		{"binding_id": 5, "season_binding_id": 3, "file_count": 2, "names": ["second_inserted_first.xml", "first_inserted_second.xml"], "contents": ["f10a", "f10b"], "all_have_uploaded_at": false, "all_null_uploaded_at": true}
	]`)

	// 未分配的文件夹条目（id=11）也已建立 file_set 与 file_set_files，且保留原 entry.id
	assertRows(t, m.Pool, `
SELECT fe.id, fe.season_binding_id, fe.kind, fe.label, fe."position", fs.file_count,
       array_agg(fsf.name ORDER BY fsf.id) AS names,
       bool_and(fsf.uploaded_at IS NULL) AS all_null_uploaded_at
FROM season_binding_folder_entries fe
JOIN file_sets fs ON fs.id = fe.file_set_id
JOIN file_set_files fsf ON fsf.file_set_id = fs.id
GROUP BY fe.id, fe.season_binding_id, fe.kind, fe.label, fe."position", fs.file_count
ORDER BY fe.id`, `[
		{"id": 10, "season_binding_id": 3, "kind": "folder", "label": "01", "position": 1, "file_count": 2, "names": ["second_inserted_first.xml", "first_inserted_second.xml"], "all_null_uploaded_at": true},
		{"id": 11, "season_binding_id": 3, "kind": "folder", "label": "SP", "position": 2, "file_count": 1, "names": ["sp.xml"], "all_null_uploaded_at": true}
	]`)

	// 槽位文件绑定 5 的 file_set_id 与条目 10 一致
	assertRows(t, m.Pool, `
SELECT bfs.binding_id, fe.id AS entry_id
FROM binding_file_sources bfs
JOIN season_binding_folder_entries fe ON fe.file_set_id = bfs.file_set_id
ORDER BY bfs.binding_id`, `[
		{"binding_id": 5, "entry_id": 10}
	]`)

	// 3. 季绑定子表（season_binding_collections、season_binding_collection_items）
	assertRows(t, m.Pool, `
SELECT sb.id, sb.kind, sb.title, sbc.adapter, sbc.link, sbc.numbered_by_rule, sbc.follow, sbc.status, sbc.last_error,
       sbc.last_checked_at IS NOT NULL AS has_checked
FROM season_bindings sb
JOIN season_binding_collections sbc ON sbc.season_binding_id = sb.id
ORDER BY sb.id`, `[
		{"id": 1, "kind": "collection", "title": "合集A", "adapter": "bilibili", "link": "https://www.bilibili.com/bangumi/play/ss101", "numbered_by_rule": false, "follow": true, "status": "active", "last_error": null, "has_checked": true},
		{"id": 2, "kind": "collection", "title": "合集B", "adapter": "bilibili", "link": "https://space.bilibili.com/7/lists/202?type=season", "numbered_by_rule": true, "follow": false, "status": "dead", "last_error": "合集已失效", "has_checked": true}
	]`)

	assertRows(t, m.Pool, `
SELECT season_binding_id, "position", number, label, last_error, last_error_at IS NOT NULL AS has_err_at
FROM season_binding_collection_items ORDER BY season_binding_id, "position"`, `[
		{"season_binding_id": 1, "position": 1, "number": 3, "label": "第3话", "last_error": null, "has_err_at": false},
		{"season_binding_id": 1, "position": 2, "number": null, "label": "预告", "last_error": "未匹配到本地集", "has_err_at": true},
		{"season_binding_id": 2, "position": 1, "number": null, "label": "01", "last_error": null, "has_err_at": false}
	]`)

	// 4. danmaku 表：B 站绑定填充 'bilibili'，其余（非 B 站远端绑定、文件绑定）填充 ''，source_id 为 text
	assertRows(t, m.Pool, `
SELECT binding_id, platform, source_id, time_ms, mode, color, text
FROM danmaku ORDER BY binding_id, platform, source_id`, `[
		{"binding_id": 1, "platform": "bilibili", "source_id": "9001", "time_ms": 1000, "mode": 1, "color": 16777215, "text": "bili-1"},
		{"binding_id": 1, "platform": "bilibili", "source_id": "9002", "time_ms": 12000, "mode": 5, "color": 16711680, "text": "bili-2"},
		{"binding_id": 2, "platform": "", "source_id": "7001", "time_ms": 5000, "mode": 4, "color": 65280, "text": "other-1"},
		{"binding_id": 3, "platform": "", "source_id": "8001", "time_ms": 3000, "mode": 1, "color": 255, "text": "file-1"}
	]`)

	// 5. 校验 file_sets 与 season_binding_folder_entries 的自增序列已正确推进（在子事务回滚中验证，不污染后续 Down）
	verifySequences00012(t, m.Pool)

	// 6. 回退到 00011，校验约束、索引与全部数据还原
	m.DownTo(t, 11)

	testutil.AssertJSON(t, queryJSON(t, m.Pool, constraintsQuery), string(constraints00011))
	testutil.AssertJSON(t, queryJSON(t, m.Pool, indexesQuery), string(indexes00011))

	assertRows(t, m.Pool, `
SELECT id, episode_id, kind, adapter, ref, duration, status, file_count, entry_id, season_binding_id, title,
       last_fetched_at IS NOT NULL AS has_fetched,
       fetch_attempted_at IS NOT NULL AS has_attempted
FROM bindings ORDER BY id`, `[
		{"id": 1, "episode_id": 1, "kind": "link", "adapter": "bilibili", "ref": {"kind": "video", "aid": 1, "page": 1}, "duration": 1440, "status": "active", "file_count": 0, "entry_id": null, "season_binding_id": null, "title": "B站链接", "has_fetched": true, "has_attempted": true},
		{"id": 2, "episode_id": 1, "kind": "link", "adapter": "other", "ref": {"id": "ext-1"}, "duration": 0, "status": "dead", "file_count": 0, "entry_id": null, "season_binding_id": null, "title": "其他平台", "has_fetched": false, "has_attempted": true},
		{"id": 3, "episode_id": 2, "kind": "file", "adapter": null, "ref": null, "duration": null, "status": "active", "file_count": 2, "entry_id": null, "season_binding_id": null, "title": "手动多文件", "has_fetched": false, "has_attempted": false},
		{"id": 4, "episode_id": 3, "kind": "link", "adapter": "bilibili", "ref": {"kind": "episode", "epId": 1001}, "duration": 1420, "status": "active", "file_count": 0, "entry_id": null, "season_binding_id": 1, "title": "合集槽位", "has_fetched": true, "has_attempted": true},
		{"id": 5, "episode_id": 4, "kind": "file", "adapter": null, "ref": null, "duration": null, "status": "active", "file_count": 0, "entry_id": 10, "season_binding_id": 3, "title": "01", "has_fetched": false, "has_attempted": false}
	]`)

	assertRows(t, m.Pool, `
SELECT binding_id, name, convert_from(content, 'UTF8') AS content, uploaded_at IS NOT NULL AS has_uploaded
FROM binding_files ORDER BY id`, `[
		{"binding_id": 3, "name": "z_first.xml", "content": "d3a", "has_uploaded": true},
		{"binding_id": 3, "name": "a_second.xml", "content": "d3b", "has_uploaded": true}
	]`)

	assertRows(t, m.Pool, `
SELECT e.id, e.season_binding_id, e.label, e."position", array_agg(f.name ORDER BY f.id) AS names
FROM season_binding_entries e
JOIN season_binding_entry_files f ON f.entry_id = e.id
GROUP BY e.id, e.season_binding_id, e.label, e."position"
ORDER BY e.id`, `[
		{"id": 10, "season_binding_id": 3, "label": "01", "position": 1, "names": ["second_inserted_first.xml", "first_inserted_second.xml"]},
		{"id": 11, "season_binding_id": 3, "label": "SP", "position": 2, "names": ["sp.xml"]}
	]`)

	assertRows(t, m.Pool, `
SELECT binding_id, source_id, time_ms, text FROM danmaku ORDER BY binding_id, source_id`, `[
		{"binding_id": 1, "source_id": 9001, "time_ms": 1000, "text": "bili-1"},
		{"binding_id": 1, "source_id": 9002, "time_ms": 12000, "text": "bili-2"},
		{"binding_id": 2, "source_id": 7001, "time_ms": 5000, "text": "other-1"},
		{"binding_id": 3, "source_id": 8001, "time_ms": 3000, "text": "file-1"}
	]`)

	// 回退后 bindings.kind 默认值应恢复为 'link'
	assertRows(t, m.Pool, `
SELECT column_default FROM information_schema.columns
WHERE table_schema = 'public' AND table_name = 'bindings' AND column_name = 'kind'`, `[
		{"column_default": "'link'::text"}
	]`)
}

// TestMigration00012EmptyTables 验证空库执行 UpTo(12) 与 DownTo(11) 时 setval 等边界安全，后续自增插入从 1 开始。
func TestMigration00012EmptyTables(t *testing.T) {
	t.Parallel()
	m := dbtest.NewMigrator(t)
	m.UpTo(t, 12)

	// 造出一条文件夹季绑定，确认空表 setval 后首次插入 season_binding_folder_entries 与 file_sets 的 id 均为 1
	exec(t, m.Pool, `
INSERT INTO series (type, title) VALUES ('tv', '空库剧');
INSERT INTO seasons (series_id, number) VALUES (1, 1);
INSERT INTO season_bindings (season_id, kind, title, mapping_from, mapping_to, episode_patterns)
VALUES (1, 'folder', '空文件夹', 1, 1, '{"(\\d+)"}');
`)
	var fsID, feID int64
	if err := m.Pool.QueryRow(t.Context(), `INSERT INTO file_sets (file_count) VALUES (1) RETURNING id`).Scan(&fsID); err != nil {
		t.Fatalf("insert file_sets: %v", err)
	}
	if err := m.Pool.QueryRow(t.Context(), `
INSERT INTO season_binding_folder_entries (season_binding_id, label, "position", file_set_id)
VALUES (1, '01', 1, $1) RETURNING id`, fsID).Scan(&feID); err != nil {
		t.Fatalf("insert season_binding_folder_entries: %v", err)
	}
	if fsID != 1 || feID != 1 {
		t.Fatalf("want fsID=1, feID=1 on empty tables, got fsID=%d, feID=%d", fsID, feID)
	}

	// 清空数据后回退到 00011，再插入 season_binding_entries 验证空表 setval 安全
	exec(t, m.Pool, `DELETE FROM season_binding_folder_entries; DELETE FROM file_sets;`)
	m.DownTo(t, 11)

	var entryID int64
	if err := m.Pool.QueryRow(t.Context(), `
INSERT INTO season_binding_entries (season_binding_id, label, "position")
VALUES (1, '01', 1) RETURNING id`).Scan(&entryID); err != nil {
		t.Fatalf("insert season_binding_entries after DownTo(11): %v", err)
	}
	if entryID != 1 {
		t.Fatalf("want entryID=1 on empty table after DownTo(11), got %d", entryID)
	}
}

func verifySequences00012(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()

	var nextFS, nextFE int64
	if err := tx.QueryRow(t.Context(), `INSERT INTO file_sets (file_count) VALUES (0) RETURNING id`).Scan(&nextFS); err != nil {
		t.Fatalf("insert new file_set: %v", err)
	}
	if nextFS <= 3 {
		t.Errorf("expected file_sets.id > 3 after migrating 3 file sets, got %d", nextFS)
	}
	if err := tx.QueryRow(t.Context(), `
INSERT INTO season_binding_folder_entries (season_binding_id, label, "position", file_set_id)
VALUES (3, '02', 3, $1) RETURNING id`, nextFS).Scan(&nextFE); err != nil {
		t.Fatalf("insert new folder entry: %v", err)
	}
	if nextFE != 12 {
		t.Errorf("expected season_binding_folder_entries.id = 12 after max(id)=11, got %d", nextFE)
	}
}
