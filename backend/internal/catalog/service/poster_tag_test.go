package service_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/catalog"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestSyncSkipsUnchangedPosterByTag(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		s := testenv.TV("星海旅人", new(2023), testenv.Season(1, "", testenv.Episode(1, "启程", 1420)))
		s.SourceID = "jf-series-1"
		s.PosterTag = "tag-v1"
		s.Poster = &catalog.Image{ContentType: "image/jpeg", Data: []byte("poster-bytes-v1")}

		fc := &testenv.FakeCatalog{Items: []catalog.Item{testenv.Item(s)}}
		syncSvc := testenv.StartSync(t, pool, fc)

		// 第一次同步：下载海报
		testenv.SyncOnce(t, syncSvc)
		if fc.PosterDownloads != 1 {
			t.Fatalf("首次同步 PosterDownloads = %d, want 1", fc.PosterDownloads)
		}

		// 第二次同步：tag 未变，应跳过下载且保留原图
		testenv.SyncOnce(t, syncSvc)
		if fc.PosterDownloads != 1 {
			t.Errorf("tag 未变时应跳过海报下载，PosterDownloads = %d, want 1", fc.PosterDownloads)
		}

		// 第三次同步：tag 变更且图变更，应重新下载并回收旧图（不留孤儿图）
		s.PosterTag = "tag-v2"
		s.Poster = &catalog.Image{ContentType: "image/jpeg", Data: []byte("poster-bytes-v2")}
		testenv.SyncOnce(t, syncSvc)
		if fc.PosterDownloads != 2 {
			t.Errorf("tag 变更后应重新下载海报，PosterDownloads = %d, want 2", fc.PosterDownloads)
		}
		if got := testenv.QueryInt(t, pool, `SELECT count(*) FROM images`); got != 1 {
			t.Errorf("换图后 images 行数 = %d, want 1（无孤儿图）", got)
		}
	})
}
