package service_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/locks"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/gokit/database"
	"github.com/kzw200015/gokit/database/dbtest"
	"github.com/kzw200015/gokit/testutil"

	"github.com/kzw200015/danfuse/backend/internal/catalog"
	"github.com/kzw200015/danfuse/backend/internal/catalog/service"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding"
	seasonbindingsvc "github.com/kzw200015/danfuse/backend/internal/seasonbinding/service"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// TestSourceLinkWithoutCatalogSource 未配置目录源时，存着目录源 ID 的剧也没有链接。
func TestSourceLinkWithoutCatalogSource(t *testing.T) {
	t.Parallel()
	env := testenv.New(t)
	if _, err := env.Pool.Exec(t.Context(), `INSERT INTO series (type, title, catalog_source_id) VALUES ('tv', '星海旅人', 'jf-1')`); err != nil {
		t.Fatal(err)
	}
	svc := service.NewService(env.Pool, nil, env.Bindings, env.SeasonBindings)

	detail, err := svc.GetSeries(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if detail.SourceLink != nil {
		t.Errorf("SourceLink = %+v, want nil", *detail.SourceLink)
	}
	if detail.Seasons == nil || len(detail.Seasons) != 0 {
		t.Errorf("Seasons = %#v, want 非 nil 空切片", detail.Seasons)
	}
}

// catalogItems 目录源里的两部剧。在新库里同步一次后，ID 按写入顺序分配：
//   - 剧 1「星海旅人」，海报是图片 1；季 1 是第 1 季（集 1、集 2），季 2 是第 2 季（集 3）；
//   - 剧 2「长夜灯塔」是电影，没有海报；季 3，集 4。
func catalogItems() []catalog.Item {
	starSea := testenv.TV("星海旅人", nil, testenv.Season(1, "", testenv.Episode(1, "", 30), testenv.Episode(2, "", 30)), testenv.Season(2, "", testenv.Episode(1, "", 30)))
	starSea.Poster = &catalog.Image{ContentType: "image/png", Data: []byte("星海旅人的海报")}
	return []catalog.Item{testenv.Item(starSea), testenv.Item(testenv.Movie("长夜灯塔", nil, 5400))}
}

// seedBindings 集 1 绑定两个弹幕源（2 条、1 条弹幕），集 3、集 4 各绑定一个（1 条弹幕）。
func seedBindings(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(t.Context(), `
		WITH ins AS (
			INSERT INTO bindings (episode_id, kind, title, danmaku_count) VALUES
				(1, 'remote', 'a', 2),
				(1, 'remote', 'b', 1),
				(3, 'remote', 'c', 1),
				(4, 'remote', 'd', 1)
			RETURNING id, episode_id, title, created_at
		)
		INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, duration, last_fetched_at, fetch_attempted_at)
		SELECT id, episode_id, 'remote', 'fake', jsonb_build_object('name', title),
		       CASE WHEN episode_id = 4 THEN 5400 ELSE 30 END, created_at, created_at
		FROM ins;
		INSERT INTO danmaku (binding_id, platform, source_id, time_ms, mode, color, text)
		SELECT b.id, '', n::text, 0, 1, 0, '弹幕'
		FROM bindings b, generate_series(1, b.danmaku_count) AS n;`)
	if err != nil {
		t.Fatal(err)
	}
}

// readPosters 各部剧内联海报的内容，按剧 ID 排序。
func readPosters(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	var images []string
	err := pool.QueryRow(t.Context(), `SELECT coalesce(array_agg(convert_from(poster_data, 'UTF8') ORDER BY id), '{}') FROM series WHERE poster_data IS NOT NULL`).Scan(&images)
	if err != nil {
		t.Fatal(err)
	}
	return images
}

func newCatalogService(t *testing.T, pool *pgxpool.Pool) *service.Service {
	t.Helper()
	return testenv.NewWithPool(t, pool).Catalog
}

// TestDeleteCatalog 删除剧、季、集：下级的季、集、绑定和弹幕随之删除，别的剧、季、集不受影响；删除剧时它的海报一并删除。
// 删掉之后再删一次返回 404。
func TestDeleteCatalog(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		del         func(*service.Service, context.Context, int64) error
		id          int64
		want        []string // 删除之后目录里的集
		wantImages  []string
		wantMessage string // 再删一次时 404 的提示
	}{
		{
			name: "集：它的绑定和弹幕一起删除",
			del:  (*service.Service).DeleteEpisode, id: 1,
			want:       []string{"星海旅人 S1E2 绑定 0 弹幕 0", "星海旅人 S2E1 绑定 1 弹幕 1", "长夜灯塔 S1E1 绑定 1 弹幕 1"},
			wantImages: []string{"星海旅人的海报"}, wantMessage: "集不存在",
		},
		{
			name: "季：它的集、绑定和弹幕一起删除",
			del:  (*service.Service).DeleteSeason, id: 1,
			want:       []string{"星海旅人 S2E1 绑定 1 弹幕 1", "长夜灯塔 S1E1 绑定 1 弹幕 1"},
			wantImages: []string{"星海旅人的海报"}, wantMessage: "季不存在",
		},
		{
			name: "剧：它的季、集、绑定、弹幕和海报一起删除",
			del:  (*service.Service).DeleteSeries, id: 1,
			want:       []string{"长夜灯塔 S1E1 绑定 1 弹幕 1"},
			wantImages: []string{}, wantMessage: "剧不存在",
		},
		{
			name: "没有海报的剧",
			del:  (*service.Service).DeleteSeries, id: 2,
			want:       []string{"星海旅人 S1E1 绑定 2 弹幕 3", "星海旅人 S1E2 绑定 0 弹幕 0", "星海旅人 S2E1 绑定 1 弹幕 1"},
			wantImages: []string{"星海旅人的海报"}, wantMessage: "剧不存在",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
				testenv.SyncOnce(t, testenv.StartSync(t, pool, &testenv.FakeCatalog{Items: catalogItems()}))
				seedBindings(t, pool)
				svc := newCatalogService(t, pool)

				if err := tt.del(svc, t.Context(), tt.id); err != nil {
					t.Fatalf("删除：%v", err)
				}

				if got := readContents(t, pool); !slices.Equal(got, tt.want) {
					t.Errorf("目录 = %q\nwant %q", got, tt.want)
				}
				if got := readPosters(t, pool); !slices.Equal(got, tt.wantImages) {
					t.Errorf("图片 = %q, want %q", got, tt.wantImages)
				}
				testutil.AssertAppError(t, tt.del(svc, t.Context(), tt.id), http.StatusNotFound, tt.wantMessage)
			})
		})
	}
}

// TestDeleteDuringSync 同步进行中删除它还没处理到的剧、季、集：同步照常成功，删掉的部分用新 ID 重新建出来，计入这次同步的新增。
func TestDeleteDuringSync(t *testing.T) {
	t.Parallel()
	// 目录里的集（readCatalog 的格式）
	const (
		e11 = "tv|星海旅人|-|- / 1|- / 1|-|30"
		e12 = "tv|星海旅人|-|- / 1|- / 2|-|30"
		e21 = "tv|星海旅人|-|- / 2|- / 1|-|30"
	)
	tests := []struct {
		name        string
		del         func(*service.Service, context.Context, int64) error
		id          int64
		wantCounts  string
		wantRenewed []string // 换了新 ID 的集
	}{
		{"剧", (*service.Service).DeleteSeries, 1, "succeeded 2/2 新增剧 1 季 2 集 3", []string{e11, e12, e21}},
		{"季", (*service.Service).DeleteSeason, 1, "succeeded 2/2 新增剧 0 季 1 集 2", []string{e11, e12}},
		{"集", (*service.Service).DeleteEpisode, 1, "succeeded 2/2 新增剧 0 季 0 集 1", []string{e11}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
				src := &testenv.FakeCatalog{Items: catalogItems()}
				svc := testenv.StartSync(t, pool, src)
				testenv.SyncOnce(t, svc)
				before := readCatalog(t, pool)
				posterBefore := readPoster(t, pool, "星海旅人")

				src.Gate = make(chan struct{})
				runID := testenv.TriggerSync(t, svc) // 同步已经开始，停在第一部剧「星海旅人」之前
				if err := tt.del(newCatalogService(t, pool), t.Context(), tt.id); err != nil {
					t.Fatalf("删除：%v", err)
				}
				for range src.Items {
					src.Gate <- struct{}{}
				}
				synctest.Wait()

				if got := runCounts(testenv.GetRun(t, svc, runID)); got != tt.wantCounts {
					t.Errorf("%s, want %s", got, tt.wantCounts)
				}
				after := readCatalog(t, pool)
				if got, want := slices.Sorted(slices.Values(texts(after))), slices.Sorted(slices.Values(texts(before))); !slices.Equal(got, want) {
					t.Errorf("目录 = %q\nwant 与删除前相同 %q", got, want)
				}
				ids := make(map[string][3]int64, len(before))
				for _, r := range before {
					ids[r.text] = r.ids
				}
				var renewed []string
				for _, r := range after {
					if r.ids != ids[r.text] {
						renewed = append(renewed, r.text)
					}
				}
				slices.Sort(renewed)
				if !slices.Equal(renewed, tt.wantRenewed) {
					t.Errorf("换了新 ID 的集 = %q\nwant %q", renewed, tt.wantRenewed)
				}
				poster := readPoster(t, pool, "星海旅人")
				if poster.text != posterBefore.text || poster.hash != posterBefore.hash {
					t.Errorf("海报 = (%q, %q), want (%q, %q)", poster.hash, poster.text, posterBefore.hash, posterBefore.text)
				}
			})
		})
	}
}

func folderForm() seasonbindingsvc.FolderForm {
	return seasonbindingsvc.FolderForm{
		Mapping: seasonbinding.Mapping{From: 1, To: 1},
		Rule:    seasonbinding.DefaultEpisodeRule(),
	}
}

func TestListSeriesEmptyLevels(t *testing.T) {
	t.Parallel()
	env := testenv.New(t)
	if _, err := env.Pool.Exec(t.Context(), `
		INSERT INTO series (type, title) VALUES ('tv', '无季'), ('tv', '空季'), ('tv', '未绑定');
		INSERT INTO seasons (series_id, number) VALUES (2, 1), (3, 1), (3, 2);
		INSERT INTO episodes (season_id, number) VALUES (2, 1);
	`); err != nil {
		t.Fatal(err)
	}
	got, err := env.Catalog.ListSeries(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []service.SeriesSummary{
		{ID: 1, Type: "tv", Title: "无季"},
		{ID: 2, Type: "tv", Title: "空季", SeasonCount: 1},
		{ID: 3, Type: "tv", Title: "未绑定", SeasonCount: 2, EpisodeCount: 1},
	}
	if !slices.Equal(got, want) {
		t.Errorf("ListSeries() = %+v, want %+v", got, want)
	}
}

// TestListSeriesStats ListSeries 正确统计失效源（单集失效绑定 + 合集失效季绑定）、
// 季绑定补建/检查失败（条目补建失败 + 追更开启且未失效的合集检查失败）与 following：
//   - 文件夹季绑定与文件绑定不影响这些统计；
//   - 单集绑定的临时拉取失败（active + last_error）不计入失败或失效；
//   - 合集失效时伴随的 last_error 归入失效源，不计入失败；
//   - 关闭追更后，合集检查失败不再计入失败，但条目补建失败仍照常计入。
func TestListSeriesStats(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		testenv.SyncOnce(t, testenv.StartSync(t, pool, &testenv.FakeCatalog{Items: catalogItems()}))
		seedBindings(t, pool)
		env := testenv.NewWithPool(t, pool)

		// 剧 1 集 1 加一个独立文件绑定；剧 1 季 1 建两个合集季绑定（一个活跃检查失败、一个合集已失效）
		if _, err := env.Bindings.CreateFromFiles(t.Context(), 1, []danmakufile.File{testenv.Snapshot1("manual.xml")}); err != nil {
			t.Fatal(err)
		}
		sbActiveFail := testenv.InsertCollectionSeasonBinding(t, pool, 1, "active-col", 1, 1)
		sbDead := testenv.InsertCollectionSeasonBinding(t, pool, 1, "dead-col", 1, 1)
		// 剧 2（季 3）只建一个文件夹季绑定，不应该让剧 2 的 following、失效或失败非零
		testenv.InsertFolderSeasonBinding(t, pool, 3, "长夜灯塔", 1, 1, testenv.FolderEntry{
			Label: "01", Files: []danmakufile.File{testenv.Snapshot1("01.xml")},
		})

		// 剧 1：绑定 1 标为 dead；绑定 2 处于 active + 临时拉取失败（不计入失效也不计入失败）
		if _, err := pool.Exec(t.Context(), `
			UPDATE binding_remotes SET status = 'dead', last_error = '视频不存在' WHERE binding_id = 1;
			UPDATE binding_remotes SET last_error = '请求被限流' WHERE binding_id = 2;
		`); err != nil {
			t.Fatal(err)
		}
		// 活跃合集（follow=true）存在检查失败 + 1 条补建失败条目；失效合集（follow=true）同时带 last_error（只算失效不算失败）
		if _, err := pool.Exec(t.Context(), `UPDATE season_binding_collections SET last_error = '合集检查限流' WHERE season_binding_id = $1`, sbActiveFail); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(t.Context(), `UPDATE season_binding_collections SET status = 'dead', last_error = '合集已删除' WHERE season_binding_id = $1`, sbDead); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(t.Context(), `
			INSERT INTO season_binding_collection_items (season_binding_id, ref, "position", number, label, last_error, last_error_at)
			VALUES ($1, '{"ep":1}'::jsonb, 1, 1, '第1集', '拉取超时', $2)
		`, sbActiveFail, time.Now()); err != nil {
			t.Fatal(err)
		}

		got, err := env.Catalog.ListSeries(t.Context())
		if err != nil {
			t.Fatalf("ListSeries: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("ListSeries returned %d series, want 2", len(got))
		}
		// 剧 1：1 失效单集 + 1 失效合集 = 2 失效源；1 追更中活跃合集检查失败 + 1 条目补建失败 = 2 失败
		s1 := got[0]
		if s1.SeasonCount != 2 || s1.EpisodeCount != 3 || s1.BoundEpisodeCount != 2 ||
			s1.BindingCount != 4 || s1.DeadSourceCount != 2 || s1.SeasonBindingFailureCount != 2 || !s1.Following {
			t.Errorf("series 1 summary = %+v", s1)
		}
		// 剧 2：1 季 1 集，1 个远端绑定（active），0 失效源，0 失败，following=false
		s2 := got[1]
		if s2.SeasonCount != 1 || s2.EpisodeCount != 1 || s2.BoundEpisodeCount != 1 ||
			s2.BindingCount != 1 || s2.DeadSourceCount != 0 || s2.SeasonBindingFailureCount != 0 || s2.Following {
			t.Errorf("series 2 summary = %+v", s2)
		}

		// 关闭全部追更后：following=false，合集检查失败不再计入，但 1 条条目补建失败仍保留，2 失效源不变
		if _, err := pool.Exec(t.Context(), `UPDATE season_binding_collections SET follow = false WHERE season_binding_id IN ($1, $2)`, sbActiveFail, sbDead); err != nil {
			t.Fatal(err)
		}
		got, err = env.Catalog.ListSeries(t.Context())
		if err != nil {
			t.Fatalf("ListSeries after unfollow: %v", err)
		}
		if got[0].Following {
			t.Error("series 1 following = true after unfollow, want false")
		}
		if got[0].DeadSourceCount != 2 {
			t.Errorf("series 1 DeadSourceCount after unfollow = %d, want 2", got[0].DeadSourceCount)
		}
		if got[0].SeasonBindingFailureCount != 1 {
			t.Errorf("series 1 SeasonBindingFailureCount after unfollow = %d, want 1", got[0].SeasonBindingFailureCount)
		}
	})
}

// TestDeleteFileSetReclamation 验证删集、删季、删剧的 file_set 回收边界：
//   - DeleteEpisode：仅回收本集独立文件绑定的 file_set，绝不删除文件夹季绑定条目的 file_set；
//     之后重新同步建回该集，立即补建（Backfill）能用保留下来的文件夹条目 file_set 重新建出槽位绑定；
//   - DeleteSeason：回收本季全部独立文件绑定与文件夹条目的 file_set，不影响同剧其他季与其他剧；
//   - DeleteSeries：回收整部剧全部独立文件绑定与文件夹条目的 file_set 及海报，不影响其他剧。
func TestDeleteFileSetReclamation(t *testing.T) {
	t.Parallel()

	t.Run("DeleteEpisode_只删独立文件集_保留文件夹条目并在重同步后补建", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			src := &testenv.FakeCatalog{Items: catalogItems()}
			syncSvc := testenv.StartSync(t, pool, src)
			testenv.SyncOnce(t, syncSvc)
			env := testenv.NewWithPool(t, pool)

			// 集 1：1 个独立文件绑定 + 1 个文件夹季绑定（条目 01 -> 集 1，02 -> 集 2）
			standalone, err := env.Bindings.CreateFromFiles(t.Context(), 1, []danmakufile.File{testenv.Snapshot1("standalone.xml")})
			if err != nil {
				t.Fatal(err)
			}
			folderDetail, err := env.SeasonBindings.CreateFolder(t.Context(), 1, []danmakufile.File{
				testenv.Snapshot1("星海旅人/01.xml"),
				testenv.Snapshot2("星海旅人/02.xml"),
			}, folderForm())
			if err != nil {
				t.Fatal(err)
			}

			standaloneFS := dbtest.QueryInt(t, pool, `SELECT file_set_id FROM binding_file_sources WHERE binding_id = $1`, standalone.ID)
			folderEntry1FS := dbtest.QueryInt(t, pool, `SELECT file_set_id FROM season_binding_folder_entries WHERE season_binding_id = $1 AND label = '01'`, folderDetail.ID)

			if err := env.Catalog.DeleteEpisode(t.Context(), 1); err != nil {
				t.Fatalf("DeleteEpisode(1): %v", err)
			}
			if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM file_sets WHERE id = $1`, standaloneFS); n != 0 {
				t.Errorf("独立文件绑定的 file_set %d 未被回收", standaloneFS)
			}
			if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM file_sets WHERE id = $1`, folderEntry1FS); n != 1 {
				t.Errorf("文件夹条目的 file_set %d 被误删", folderEntry1FS)
			}

			// 重新同步把第 1 集以新 ID 建回来，文件夹季绑定立即补建重新建出槽位
			testenv.SyncOnce(t, syncSvc)
			newEp1 := dbtest.QueryInt(t, pool, `SELECT id FROM episodes WHERE season_id = 1 AND number = 1`)
			if newEp1 == 1 {
				t.Fatalf("重同步后的集 1 ID 应为新 ID")
			}
			if _, err := env.SeasonBindings.Backfill(t.Context(), folderDetail.ID); err != nil {
				t.Fatalf("Backfill after resync: %v", err)
			}
			if n := dbtest.QueryInt(t, pool, `
				SELECT count(*) FROM bindings b
				JOIN binding_file_sources bfs ON bfs.binding_id = b.id
				WHERE b.episode_id = $1 AND b.season_binding_id = $2 AND bfs.file_set_id = $3`,
				newEp1, folderDetail.ID, folderEntry1FS); n != 1 {
				t.Errorf("重同步并补建后新集 %d 应使用保留的 file_set %d 建出槽位，实际 %d", newEp1, folderEntry1FS, n)
			}
		})
	})

	t.Run("DeleteSeason_回收本季独立与文件夹文件集", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			testenv.SyncOnce(t, testenv.StartSync(t, pool, &testenv.FakeCatalog{Items: catalogItems()}))
			env := testenv.NewWithPool(t, pool)

			// 季 1：集 1 独立文件绑定 + 文件夹季绑定（含未对上集的条目花絮）
			if _, err := env.Bindings.CreateFromFiles(t.Context(), 1, []danmakufile.File{testenv.Snapshot1("s1.xml")}); err != nil {
				t.Fatal(err)
			}
			if _, err := env.SeasonBindings.CreateFolder(t.Context(), 1, []danmakufile.File{
				testenv.Snapshot1("星海旅人/01.xml"),
				testenv.Snapshot1("星海旅人/花絮.xml"),
			}, folderForm()); err != nil {
				t.Fatal(err)
			}
			// 季 2（集 3）：独立文件绑定，删季 1 后应保留
			if _, err := env.Bindings.CreateFromFiles(t.Context(), 3, []danmakufile.File{testenv.Snapshot2("s2.xml")}); err != nil {
				t.Fatal(err)
			}

			if err := env.Catalog.DeleteSeason(t.Context(), 1); err != nil {
				t.Fatalf("DeleteSeason(1): %v", err)
			}
			if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM file_sets`); n != 1 {
				t.Errorf("删季 1 后剩余 file_sets = %d, want 1（仅季 2 的）", n)
			}
		})
	})

	t.Run("DeleteSeries_回收整部剧全部文件集与海报", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			testenv.SyncOnce(t, testenv.StartSync(t, pool, &testenv.FakeCatalog{Items: catalogItems()}))
			env := testenv.NewWithPool(t, pool)

			// 剧 1（季 1 集 1、季 2 集 3）均有独立与文件夹文件集
			if _, err := env.Bindings.CreateFromFiles(t.Context(), 1, []danmakufile.File{testenv.Snapshot1("s1.xml")}); err != nil {
				t.Fatal(err)
			}
			if _, err := env.SeasonBindings.CreateFolder(t.Context(), 2, []danmakufile.File{
				testenv.Snapshot1("星海旅人 S2/01.xml"),
			}, folderForm()); err != nil {
				t.Fatal(err)
			}
			// 剧 2（季 3 集 4）有独立文件集，应保留
			if _, err := env.Bindings.CreateFromFiles(t.Context(), 4, []danmakufile.File{testenv.Snapshot2("movie.xml")}); err != nil {
				t.Fatal(err)
			}

			if err := env.Catalog.DeleteSeries(t.Context(), 1); err != nil {
				t.Fatalf("DeleteSeries(1): %v", err)
			}
			if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM file_sets`); n != 1 {
				t.Errorf("删剧 1 后剩余 file_sets = %d, want 1（仅剧 2 的）", n)
			}
			if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM series WHERE poster_data IS NOT NULL`); n != 0 {
				t.Errorf("删剧 1 后剩余海报 = %d, want 0", n)
			}
		})
	})
}

// runConcurrentWithStructureLock 在另一个事务里持结构排他咨询锁，并发启动两个操作并等它们都在锁上排队后放锁。
func runConcurrentWithStructureLock(t *testing.T, pool *pgxpool.Pool, op1, op2 func() error) (error, error) {
	t.Helper()
	tx := dbtest.BeginTx(t, pool)
	if err := database.AdvisoryLock(t.Context(), tx, database.LockExclusive, database.NewLockKey(locks.LockStructure)); err != nil {
		t.Fatalf("LockStructureExclusive: %v", err)
	}
	ch1, ch2 := make(chan error, 1), make(chan error, 1)
	go func() { ch1 <- op1() }()
	go func() { ch2 <- op2() }()
	dbtest.WaitLockWaiters(t, pool, 2)
	_ = tx.Rollback(context.Background())
	return <-ch1, <-ch2
}

// TestConcurrentUploadVsDelete 验证并发上传（单集文件创建/追加、文件夹创建/换文件夹）与删集/删季/删剧交错时，
// 依靠结构读写咨询锁与事务内回收，不发生死锁且不产生任何孤儿 file_sets（AssertInvariants 全绿）。
func TestConcurrentUploadVsDelete(t *testing.T) {
	t.Parallel()

	t.Run("CreateFromFiles_vs_DeleteEpisode", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			testenv.SeedEpisodes(t, pool)
			env := testenv.NewWithPool(t, pool)

			errUpload, errDel := runConcurrentWithStructureLock(t, pool,
				func() error {
					_, err := env.Bindings.CreateFromFiles(t.Context(), 1, []danmakufile.File{testenv.Snapshot1("a.xml")})
					return err
				},
				func() error {
					return env.Catalog.DeleteEpisode(t.Context(), 1)
				},
			)
			if errDel != nil {
				t.Fatalf("DeleteEpisode: %v", errDel)
			}
			// 若上传先于删集提交则 errUpload == nil，否则 404；两种结果均不能留下孤儿 file_set
			if errUpload != nil {
				testutil.AssertAppError(t, errUpload, http.StatusNotFound, "集不存在")
			}
			if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM file_sets`); n != 0 {
				t.Errorf("file_sets = %d, want 0", n)
			}
		})
	})

	t.Run("AppendFiles_vs_DeleteEpisode", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			testenv.SeedEpisodes(t, pool)
			env := testenv.NewWithPool(t, pool)
			b, err := env.Bindings.CreateFromFiles(t.Context(), 1, []danmakufile.File{testenv.Snapshot1("a.xml")})
			if err != nil {
				t.Fatal(err)
			}

			errAppend, errDel := runConcurrentWithStructureLock(t, pool,
				func() error {
					_, err := env.Bindings.AppendFiles(t.Context(), b.ID, []danmakufile.File{testenv.Snapshot2("b.xml")})
					return err
				},
				func() error {
					return env.Catalog.DeleteEpisode(t.Context(), 1)
				},
			)
			if errDel != nil {
				t.Fatalf("DeleteEpisode: %v", errDel)
			}
			if errAppend != nil {
				testutil.AssertAppError(t, errAppend, http.StatusNotFound, "绑定已被删除")
			}
			if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM file_sets`); n != 0 {
				t.Errorf("file_sets = %d, want 0", n)
			}
		})
	})

	t.Run("CreateFolder_vs_DeleteSeason", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			testenv.SeedEpisodes(t, pool)
			env := testenv.NewWithPool(t, pool)

			errFolder, errDel := runConcurrentWithStructureLock(t, pool,
				func() error {
					_, err := env.SeasonBindings.CreateFolder(t.Context(), 1, []danmakufile.File{
						testenv.Snapshot1("星海旅人/01.xml"),
						testenv.Snapshot2("星海旅人/02.xml"),
					}, folderForm())
					return err
				},
				func() error {
					return env.Catalog.DeleteSeason(t.Context(), 1)
				},
			)
			if errDel != nil {
				t.Fatalf("DeleteSeason: %v", errDel)
			}
			if errFolder != nil {
				testutil.AssertAppError(t, errFolder, http.StatusNotFound, "这一季已被删除")
			}
			if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM file_sets`); n != 0 {
				t.Errorf("file_sets = %d, want 0", n)
			}
		})
	})

	t.Run("SaveFolder_vs_DeleteSeries", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			testenv.SeedEpisodes(t, pool)
			env := testenv.NewWithPool(t, pool)
			d, err := env.SeasonBindings.CreateFolder(t.Context(), 1, []danmakufile.File{
				testenv.Snapshot1("星海旅人/01.xml"),
			}, folderForm())
			if err != nil {
				t.Fatal(err)
			}

			errSave, errDel := runConcurrentWithStructureLock(t, pool,
				func() error {
					_, err := env.SeasonBindings.SaveFolder(t.Context(), d.ID, []danmakufile.File{
						testenv.Snapshot2("星海旅人 新/01.xml"),
						testenv.Snapshot1("星海旅人 新/02.xml"),
					}, folderForm())
					return err
				},
				func() error {
					return env.Catalog.DeleteSeries(t.Context(), 1)
				},
			)
			if errDel != nil {
				t.Fatalf("DeleteSeries: %v", errDel)
			}
			if errSave != nil {
				testutil.AssertAppError(t, errSave, http.StatusNotFound, "季绑定不存在")
			}
			if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM file_sets`); n != 0 {
				t.Errorf("file_sets = %d, want 0", n)
			}
		})
	})

	t.Run("SyncWrite_vs_DeleteSeason", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			src := &testenv.FakeCatalog{Items: catalogItems()}
			syncSvc := testenv.StartSync(t, pool, src)
			testenv.SyncOnce(t, syncSvc)
			catSvc := newCatalogService(t, pool)

			// 锁住第 1 季行，让同步写入事务（持结构共享锁）停在 UpsertSeason 处，再并发触发删季（结构排他锁排队）
			release := dbtest.HoldRowLock(t, pool, `SELECT id FROM seasons WHERE id = 1 FOR UPDATE`)

			runID, err := syncSvc.Trigger(t.Context())
			if err != nil {
				t.Fatalf("Trigger: %v", err)
			}
			dbtest.WaitLockWaiters(t, pool, 1)

			delErr := make(chan error, 1)
			go func() { delErr <- catSvc.DeleteSeason(t.Context(), 1) }()
			dbtest.WaitLockWaiters(t, pool, 2)
			release()

			if err := <-delErr; err != nil {
				t.Fatalf("DeleteSeason: %v", err)
			}
			synctest.Wait()
			if got := testenv.GetRun(t, syncSvc, runID).Status; got != "succeeded" {
				t.Errorf("sync status = %q, want succeeded（删季不得在事务中途打断同步导致外键错误）", got)
			}
		})
	})
}
