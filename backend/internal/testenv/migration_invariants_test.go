package testenv_test

import (
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

// TestMigration00012AssertInvariants 验证 00011 的全量样本数据经 00012 迁移后满足 testenv.AssertInvariants 的全部不变量。
func TestMigration00012AssertInvariants(t *testing.T) {
	t.Parallel()
	m := dbtest.NewMigrator(t)
	m.UpTo(t, 11)

	if _, err := m.Pool.Exec(t.Context(), `
		INSERT INTO images (content_type, data, sha256) VALUES ('image/jpeg', '\xffd8', '\x0102');
		INSERT INTO series (type, title, poster_image_id) VALUES ('tv', '测试剧集', 1);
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
			(1, '{"kind":"episode","epId":1002}', 2, NULL, '预告', '未匹配到本地集', '2026-01-01T01:00:00Z');

		INSERT INTO season_binding_entries (id, season_binding_id, label, "position")
		OVERRIDING SYSTEM VALUE
		VALUES
			(10, 3, '01', 1),
			(11, 3, 'SP', 2);
		SELECT setval(pg_get_serial_sequence('season_binding_entries', 'id'), 11, true);

		INSERT INTO season_binding_entry_files (entry_id, name, sha256, size, content)
		VALUES
			(10, '01a.xml', '\x1001', 4, 'f10a'),
			(10, '01b.xml', '\x1002', 4, 'f10b'),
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
			(3, 'a.xml', '\x3001', 3, 'd3a', '2026-01-02T08:00:00Z'),
			(3, 'b.xml', '\x3002', 3, 'd3b', '2026-01-02T09:00:00Z');

		INSERT INTO danmaku (binding_id, source_id, time_ms, mode, color, text)
		VALUES
			(1, 9001, 1000, 1, 16777215, 'bili-1'),
			(1, 9002, 12000, 5, 16711680, 'bili-2'),
			(2, 7001, 5000, 4, 65280, 'other-1'),
			(3, 8001, 3000, 1, 255, 'file-1');
	`); err != nil {
		t.Fatal(err)
	}

	m.UpTo(t, 12)
	testenv.AssertInvariants(t, m.Pool)
}
