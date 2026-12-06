package service_test

import (
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/dandan/service"
	"github.com/kzw200015/danfuse/backend/internal/naming"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// TestSeasonName 季的名称，以及 naming.Parse 能从它拆回剧名和季号：插件手动选过一季之后，拿这个名称作为关键词搜回同一季。
// 第 1 季和电影的名称就是剧名，没有季号。
func TestSeasonName(t *testing.T) {
	describeName := func(p naming.Parsed) string {
		number := func(n *int) string {
			if n == nil {
				return "-"
			}
			return fmt.Sprint(*n)
		}
		return fmt.Sprintf("%s | %s | %s", p.Title, number(p.Season), number(p.Episode))
	}

	tests := []struct {
		typ        naming.SeriesType
		number     int
		wantName   string
		wantParsed string // naming.Parse 拆出的"标题 | 季号 | 集号"
	}{
		{naming.TypeTV, 1, "星海旅人", "星海旅人 | - | -"},
		{naming.TypeTV, 2, "星海旅人 第2季", "星海旅人 | 2 | -"},
		{naming.TypeTV, 12, "星海旅人 第12季", "星海旅人 | 12 | -"},
		{naming.TypeTV, 0, "星海旅人 特别篇", "星海旅人 | 0 | -"},
		{naming.TypeMovie, 1, "星海旅人", "星海旅人 | - | -"},
	}
	for _, tt := range tests {
		name := service.SeasonName(tt.typ, "星海旅人", tt.number)
		if name != tt.wantName {
			t.Errorf("SeasonName(%s, %d) = %q, want %q", tt.typ, tt.number, name, tt.wantName)
		}
		if got := describeName(naming.Parse(name)); got != tt.wantParsed {
			t.Errorf("Parse(%q) = %q, want %q", name, got, tt.wantParsed)
		}
	}
}

// TestSeason 按 ID 取到的季与搜索结果里的同一季相同（剧集、电影、特别篇、没有年份）；季不存在时 found 为 false。
func TestSeason(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		testenv.SyncOnce(t, testenv.StartSync(t, pool, &testenv.FakeCatalog{Items: searchCatalog()}))
		svc := testenv.NewWithPool(t, pool).Dandan

		result, err := svc.Search(t.Context(), service.SearchQuery{Keyword: "星海旅人", MaxSeasons: 50})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Seasons) != 7 {
			t.Fatalf("搜到 %d 季，want 7", len(result.Seasons))
		}
		for _, want := range result.Seasons {
			got, found, err := svc.Season(t.Context(), want.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !found || describe(got) != describe(want) || got.ID != want.ID {
				t.Errorf("Season(%d) = %q, found %v; want %q", want.ID, describe(got), found, describe(want))
			}
		}

		if got, found, err := svc.Season(t.Context(), 999999); err != nil || found {
			t.Errorf("Season(999999) = %q, found %v, err %v; want 不存在", describe(got), found, err)
		}
	})
}
