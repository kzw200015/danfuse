package service_test

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// TestMatch 覆盖文件名识别的领域业务规则：季集精确识别、电影兜底、双语斜杠拆段、
// 同名不同年份消歧确定 Exact、末尾无标注季号/年份派生变体 Exact 以及模糊/部分命中不判 Exact。
func TestMatch(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		testenv.SyncOnce(t, testenv.StartSync(t, pool, &testenv.FakeCatalog{Items: searchCatalog()}))
		svc := testenv.NewWithPool(t, pool).Dandan

		tests := []struct {
			name      string
			fileName  string
			wantExact bool
			want      []string
		}{
			{
				"同名不同年份剧按括号年份消歧直接 Exact",
				"星海旅人 (2023) S01E01.mkv",
				true,
				[]string{"星海旅人 · 剧集 2023 · 共 1 集 · 1"},
			},
			{
				"同名不同年份剧按2019消歧但同时有剧集和电影时不判 Exact",
				"星海旅人 (2019) S01E01.mkv",
				false,
				[]string{
					"星海旅人 · 电影 2019 · 共 1 集 · 1",
					"星海旅人 · 剧集 2019 · 共 2 集 · 1",
				},
			},
			{
				"末尾无标注季号精确匹配第2季",
				"[ANi] 星海旅人2 - 13 [1080P][WEB-DL].mp4",
				true,
				[]string{"星海旅人 第2季 · 剧集 2019 · 共 2 集 · 13 启程"},
			},
			{
				"双语斜杠字幕组文件名精确匹配",
				"[LoliHouse] 星海旅人 / ほしうみの旅人 - 13 [WebRip 1080p HEVC-10bit AAC].mkv",
				true,
				[]string{"星海旅人 第2季 · 剧集 2019 · 共 2 集 · 13 启程"},
			},
			{
				"全括号字幕组带季号文件名",
				"[字幕组][星海旅人 第2季][13][1080p].mkv",
				true,
				[]string{"星海旅人 第2季 · 剧集 2019 · 共 2 集 · 13 启程"},
			},
			{
				"下划线分隔文件名",
				"Night_Watch_S01E01_1080p.mkv",
				true,
				[]string{"Night Watch · 剧集 2010 · 共 1 集 · 1"},
			},
			{
				"电影无集号直接匹配电影",
				"长夜灯塔 (2020) 2160p BluRay x265.mkv",
				true,
				[]string{"长夜灯塔 · 电影 2020 · 共 1 集 · 1"},
			},
			{
				"电影点分隔末尾年份直接精确匹配",
				"长夜灯塔.2020.1080p.mkv",
				true,
				[]string{"长夜灯塔 · 电影 2020 · 共 1 集 · 1"},
			},
			{
				"仅写季号无集号无法确定具体集",
				"Night Watch S01.mkv",
				false,
				nil,
			},
			{
				"标题仅是剧名一段即使唯一也不判 Exact",
				"Watch S01E01.mkv",
				false,
				[]string{"Night Watch · 剧集 2010 · 共 1 集 · 1"},
			},
		}
		for _, tt := range tests {
			res, err := svc.Match(t.Context(), tt.fileName, 50)
			if err != nil {
				t.Fatalf("%s: Match(%q): %v", tt.name, tt.fileName, err)
			}
			var got []string
			for _, s := range res.Candidates {
				got = append(got, describe(s))
			}
			if res.Exact != tt.wantExact || !slices.Equal(got, tt.want) {
				t.Errorf("%s: Match(%q) = (exact=%v, %q)\nwant (exact=%v, %q)",
					tt.name, tt.fileName, res.Exact, got, tt.wantExact, tt.want)
			}
		}
	})
}
