package dandanplay

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

func TestSearchWorksFixtureAndTMDBFiltering(t *testing.T) {
	t.Parallel()

	t.Run("离线样本回放且使用默认精准模式（不传 v2）", func(t *testing.T) {
		t.Parallel()
		tr := newFakeTransport(t, map[string][]fakeResponse{
			"/api/v2/search/anime?keyword=%E8%91%AC%E9%80%81%E7%9A%84%E8%8A%99%E8%8E%89%E8%8E%B2": {
				jsonResp(loadFixture(t, "search-frieren.json")),
			},
		})
		a := tr.adapter()

		got, err := a.SearchWorks(t.Context(), " 葬送的芙莉莲 ")
		if err != nil {
			t.Fatalf("SearchWorks error = %v", err)
		}
		want := []source.SearchWork{
			{WorkID: "17617", Title: "葬送的芙莉莲", Type: "TV动画", EpisodeCount: 28, StartDate: "2023-09-29"},
			{WorkID: "18886", Title: "葬送的芙莉莲 第二季", Type: "TV动画", EpisodeCount: 10, StartDate: "2026-01-16"},
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("SearchWorks (-want +got):\n%s", diff)
		}
	})

	t.Run("过滤非番剧主库条目（tmdbtv / tmdbmovie）", func(t *testing.T) {
		t.Parallel()
		tr := newFakeTransport(t, map[string][]fakeResponse{
			"/api/v2/search/anime?keyword=test": {jsonResp([]byte(`{
				"errorCode": 0, "success": true,
				"animes": [
					{"animeId": 100, "animeTitle": "番剧", "type": "tvseries", "typeDescription": "TV动画", "episodeCount": 12, "startDate": "2024-04-01T00:00:00"},
					{"animeId": 200, "animeTitle": "美剧", "type": "tmdbtv", "typeDescription": "电视剧", "episodeCount": 8, "startDate": "2024-01-01T00:00:00"},
					{"animeId": 300, "animeTitle": "电影", "type": "tmdbmovie", "typeDescription": "电影", "episodeCount": 1, "startDate": "2024-01-01T00:00:00"}
				]
			}`))},
		})
		a := tr.adapter()

		got, err := a.SearchWorks(t.Context(), "test")
		if err != nil {
			t.Fatalf("SearchWorks error = %v", err)
		}
		if len(got) != 1 || got[0].WorkID != "100" {
			t.Errorf("SearchWorks filtered = %+v, want only animeId 100", got)
		}
	})

	t.Run("空关键词直接返回空切片不发请求", func(t *testing.T) {
		t.Parallel()
		tr := newFakeTransport(t, nil)
		a := tr.adapter()

		got, err := a.SearchWorks(t.Context(), "   ")
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("SearchWorks(empty) = (%#v, %v), want empty slice", got, err)
		}
		if tr.totalCalls() != 0 {
			t.Errorf("totalCalls = %d, want 0", tr.totalCalls())
		}
	})
}

func TestResolveCollectionByWorkListEpisodesAndResolveTarget(t *testing.T) {
	t.Parallel()

	tr := newFakeTransport(t, map[string][]fakeResponse{
		"/api/v2/bangumi/17617":     {jsonResp(loadFixture(t, "bangumi-17617.json"))},
		"/api/v2/bangumi/999999999": {jsonResp(loadFixture(t, "bangumi-not-found.json"))},
	})
	a := tr.adapter()

	cands, err := a.ResolveCollectionByWork(t.Context(), "17617")
	if err != nil {
		t.Fatalf("ResolveCollectionByWork error = %v", err)
	}
	if len(cands) != 2 || cands[0].Kind != collectionTypeMain || cands[1].Kind != collectionTypeSpecial {
		t.Fatalf("cands = %+v, want [MAIN, SPECIAL]", cands)
	}

	eps, err := a.ListWorkEpisodes(t.Context(), "17617")
	if err != nil {
		t.Fatalf("ListWorkEpisodes error = %v", err)
	}
	if len(eps) != 8 {
		t.Fatalf("len(eps) = %d, want 8 (4 MAIN + 4 SPECIAL, C1/C2 filtered)", len(eps))
	}
	if eps[0].Group != collectionTypeMain || eps[0].GroupLabel != "本篇" || eps[0].EpisodeNumber != "1" || eps[0].Title != "第1话 冒险结束" {
		t.Errorf("eps[0] = %+v", eps[0])
	}
	if eps[4].Group != collectionTypeSpecial || eps[4].GroupLabel != "特别篇" || eps[4].EpisodeNumber != "S1" {
		t.Errorf("eps[4] = %+v", eps[4])
	}

	// Target 经 ResolveTarget 还原后必须与合集条目里的 Ref 规范一致
	resolvedRef, err := a.ResolveTarget(eps[0].Target)
	if err != nil {
		t.Fatalf("ResolveTarget(%q) error = %v", eps[0].Target, err)
	}
	if got, want := source.CanonicalRef(resolvedRef), source.CanonicalRef(cands[0].Collection.Items[0].Ref); got != want {
		t.Errorf("CanonicalRef = %s, want %s", got, want)
	}
	encoded, err := a.EncodeTarget(resolvedRef)
	if err != nil || encoded != eps[0].Target {
		t.Errorf("EncodeTarget = (%q, %v), want (%q, nil)", encoded, err, eps[0].Target)
	}
	if _, err := a.EncodeTarget(source.Ref(`{"animeId":0,"episodeId":1}`)); err == nil {
		t.Errorf("EncodeTarget(invalid ref) = nil, want error")
	}

	// 非法 workId / target 与不存在作品的错误归类
	for _, bad := range []string{"", "0", "-1", "abc"} {
		_, err := a.ResolveCollectionByWork(t.Context(), bad)
		assertSourceErr(t, err, source.InvalidLink, "")
		_, err = a.ListWorkEpisodes(t.Context(), bad)
		assertSourceErr(t, err, source.InvalidLink, "")
	}
	_, err = a.ListWorkEpisodes(t.Context(), "999999999")
	assertSourceErr(t, err, source.NotFound, "弹弹play")

	for _, badTarget := range []string{"", "17617", "0:1", "1:0", "a:b", "1:2:3"} {
		_, err := a.ResolveTarget(badTarget)
		assertSourceErr(t, err, source.InvalidLink, "")
	}
}
