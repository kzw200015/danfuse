package bahamut

import (
	"net/url"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

func TestSearchWorks(t *testing.T) {
	t.Parallel()

	t.Run("简体关键词自动转繁一次命中并映射字段", func(t *testing.T) {
		t.Parallel()
		uri := "/anime/v1/search.php?kw=" + url.QueryEscape("葬送的芙莉蓮")
		ft := newFakeTransport(t, map[string][]fakeResponse{
			uri: {jsonResp(loadFixture(t, "search-frieren.json"))},
		})

		got, err := ft.adapter().SearchWorks(t.Context(), " 葬送的芙莉莲 ")
		if err != nil {
			t.Fatalf("SearchWorks error = %v", err)
		}
		want := []source.SearchWork{
			{WorkID: "113946", Title: "葬送的芙莉蓮 第二季", EpisodeCount: 10, StartDate: "2026-01"},
			{WorkID: "113366", Title: "葬送的芙莉蓮", EpisodeCount: 28, StartDate: "2023-09"},
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("SearchWorks (-want +got):\n%s", diff)
		}
		if ft.count(uri) != 1 {
			t.Errorf("request count = %d, want 1", ft.count(uri))
		}
	})

	t.Run("含日文假名的原名不转繁直接按原文搜索，中译间隔号不误判为假名", func(t *testing.T) {
		t.Parallel()
		// 「宝石の国」含平假名且「宝」「国」会被 s2t 改写；若假名判断失效会请求「寶石の國」而失败
		jpURI := "/anime/v1/search.php?kw=" + url.QueryEscape("宝石の国")
		// 「刀剑神域・进击篇」含全角间隔号 U+30FB，不应误判为假名，需正常转繁
		cnDotURI := "/anime/v1/search.php?kw=" + url.QueryEscape("刀劍神域・進擊篇")
		ft := newFakeTransport(t, map[string][]fakeResponse{
			jpURI:    {jsonResp([]byte(`{"data":{"animeList":[{"animeSn":110010,"title":"寶石之國","dateInfo":"年份：2017/10","totalEpisode":12}]}}`))},
			cnDotURI: {jsonResp([]byte(`{"data":{"animeList":[{"animeSn":110020,"title":"刀劍神域 Progressive","dateInfo":"年份：2021/10","totalEpisode":1}]}}`))},
		})

		gotJP, err := ft.adapter().SearchWorks(t.Context(), "宝石の国")
		if err != nil {
			t.Fatalf("SearchWorks(jp) error = %v", err)
		}
		if len(gotJP) != 1 || gotJP[0].WorkID != "110010" {
			t.Errorf("SearchWorks(jp) = %+v, want animeSn 110010", gotJP)
		}

		gotCN, err := ft.adapter().SearchWorks(t.Context(), "刀剑神域・进击篇")
		if err != nil {
			t.Fatalf("SearchWorks(cn with dot) error = %v", err)
		}
		if len(gotCN) != 1 || gotCN[0].WorkID != "110020" {
			t.Errorf("SearchWorks(cn with dot) = %+v, want animeSn 110020", gotCN)
		}
	})

	t.Run("纯汉字日文新字体转繁无结果时自动回退原词", func(t *testing.T) {
		t.Parallel()
		// 日文新字体「国」「双」与简体同形，s2t 会转为「國」「雙」；先搜繁体为空时自动回退原词
		tradURI := "/anime/v1/search.php?kw=" + url.QueryEscape("戦國無雙")
		origURI := "/anime/v1/search.php?kw=" + url.QueryEscape("戦国無双")
		ft := newFakeTransport(t, map[string][]fakeResponse{
			tradURI: {jsonResp([]byte(`{"data":{"animeList":[]}}`))},
			origURI: {jsonResp([]byte(`{"data":{"animeList":[{"animeSn":110001,"title":"戰國無雙","dateInfo":"年份：2015/01","totalEpisode":12}]}}`))},
		})

		got, err := ft.adapter().SearchWorks(t.Context(), "戦国無双")
		if err != nil {
			t.Fatalf("SearchWorks error = %v", err)
		}
		if len(got) != 1 || got[0].WorkID != "110001" {
			t.Errorf("SearchWorks = %+v, want animeSn 110001", got)
		}
		if ft.count(tradURI) != 1 || ft.count(origURI) != 1 {
			t.Errorf("counts = (trad:%d, orig:%d), want (1, 1)", ft.count(tradURI), ft.count(origURI))
		}
	})

	t.Run("空关键词直接返回空切片不发请求", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, nil)

		got, err := ft.adapter().SearchWorks(t.Context(), "   ")
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("SearchWorks(empty) = (%#v, %v), want empty slice", got, err)
		}
	})

	t.Run("忽略非法 animeSn 与搜索接口业务错误归为 Upstream", func(t *testing.T) {
		t.Parallel()
		filterURI := "/anime/v1/search.php?kw=test"
		ft := newFakeTransport(t, map[string][]fakeResponse{
			filterURI: {jsonResp([]byte(`{"data":{"animeList":[{"animeSn":0,"title":"无效"},{"animeSn":100,"title":"有效","dateInfo":"年份:2025/04","totalEpisode":-1}]}}`))},
		})
		got, err := ft.adapter().SearchWorks(t.Context(), "test")
		if err != nil {
			t.Fatalf("SearchWorks error = %v", err)
		}
		want := []source.SearchWork{{WorkID: "100", Title: "有效", EpisodeCount: 0, StartDate: "2025-04"}}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("SearchWorks (-want +got):\n%s", diff)
		}

		errURI := "/anime/v1/search.php?kw=err"
		ftErr := newFakeTransport(t, map[string][]fakeResponse{
			errURI: {jsonResp(loadFixture(t, "video-not-found.json"))},
		})
		_, err = ftErr.adapter().SearchWorks(t.Context(), "err")
		assertSourceErr(t, err, source.Upstream, "")
	})
}

func TestResolveCollectionByWorkListEpisodesAndResolveTarget(t *testing.T) {
	t.Parallel()

	t.Run("多分组作品展开合集与分集并校验目标还原一致性", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/anime/v1/video.php?animeSn=112904": {jsonResp(loadFixture(t, "anime-112904.json"))},
		})
		a := ft.adapter()

		cands, err := a.ResolveCollectionByWork(t.Context(), "112904")
		if err != nil {
			t.Fatalf("ResolveCollectionByWork error = %v", err)
		}
		if len(cands) != 2 || cands[0].Kind != "category:0" || cands[1].Kind != "category:3" {
			t.Fatalf("cands = %+v, want [category:0, category:3]", cands)
		}
		if cands[0].Collection == nil || len(cands[0].Collection.Items) == 0 {
			t.Fatalf("candidate[0].Collection not prefilled")
		}

		eps, err := a.ListWorkEpisodes(t.Context(), "112904")
		if err != nil {
			t.Fatalf("ListWorkEpisodes error = %v", err)
		}
		if len(eps) != 9 {
			t.Fatalf("len(eps) = %d, want 9 (4 本篇 + 5 中文配音)", len(eps))
		}
		wantFirst := source.WorkEpisode{
			Group:         "category:0",
			GroupLabel:    "本篇",
			EpisodeNumber: "1",
			Title:         "第 1 集",
			Target:        "26319",
		}
		if diff := cmp.Diff(wantFirst, eps[0]); diff != "" {
			t.Errorf("eps[0] (-want +got):\n%s", diff)
		}
		if eps[4].Group != "category:3" || eps[4].GroupLabel != "中文配音" || eps[4].Target != "26341" {
			t.Errorf("eps[4] = %+v", eps[4])
		}

		// Target 经 ResolveTarget 还原后必须与 ParseLink 及合集条目的 Ref 完全一致
		resolvedRef, err := a.ResolveTarget(eps[0].Target)
		if err != nil {
			t.Fatalf("ResolveTarget(%q) error = %v", eps[0].Target, err)
		}
		linkRef, err := a.ParseLink(t.Context(), "https://ani.gamer.com.tw/animeVideo.php?sn=26319")
		if err != nil {
			t.Fatalf("ParseLink error = %v", err)
		}
		if got, want := source.CanonicalRef(resolvedRef), source.CanonicalRef(cands[0].Collection.Items[0].Ref); got != want {
			t.Errorf("CanonicalRef vs collection = %s, want %s", got, want)
		}
		if got, want := source.CanonicalRef(resolvedRef), source.CanonicalRef(linkRef); got != want {
			t.Errorf("CanonicalRef vs ParseLink = %s, want %s", got, want)
		}
		encoded, err := a.EncodeTarget(resolvedRef)
		if err != nil || encoded != eps[0].Target {
			t.Errorf("EncodeTarget = (%q, %v), want (%q, nil)", encoded, err, eps[0].Target)
		}
		if _, err := a.EncodeTarget(source.Ref(`{"videoSn":0}`)); err == nil {
			t.Errorf("EncodeTarget(invalid ref) = nil, want error")
		}
	})

	t.Run("非整数集号分集标题与错误归类", func(t *testing.T) {
		t.Parallel()
		specialBody := []byte(`{"data":{
			"video":{"videoSn":101,"animeSn":9001,"type":0,"title":"測試番劇 [12.5]"},
			"anime":{
				"animeSn":9001,
				"title":"測試番劇 [12.5]",
				"episodes":{
					"0":[
						{"episode":12.5,"videoSn":101},
						{"episode":"OVA","videoSn":102},
						{"episode":"","videoSn":103}
					]
				}
			}
		}}`)
		emptyBody := []byte(`{"data":{"video":{"videoSn":101,"animeSn":9002,"type":0,"title":"空"},"anime":{"animeSn":9002,"title":"空","episodes":{"": [{"episode":1,"videoSn":101}],"0":[{"episode":1,"videoSn":0}]}}}}`)
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/anime/v1/video.php?animeSn=9001":      {jsonResp(specialBody)},
			"/anime/v1/video.php?animeSn=9002":      {jsonResp(emptyBody)},
			"/anime/v1/video.php?animeSn=999999999": {jsonResp(loadFixture(t, "video-not-found.json"))},
		})
		a := ft.adapter()

		eps, err := a.ListWorkEpisodes(t.Context(), "9001")
		if err != nil {
			t.Fatalf("ListWorkEpisodes(9001) error = %v", err)
		}
		want := []source.WorkEpisode{
			{Group: "category:0", GroupLabel: "本篇", EpisodeNumber: "12.5", Title: "第 12.5 集", Target: "101"},
			{Group: "category:0", GroupLabel: "本篇", EpisodeNumber: "OVA", Title: "測試番劇", Target: "102"},
			{Group: "category:0", GroupLabel: "本篇", EpisodeNumber: "", Title: "測試番劇", Target: "103"},
		}
		if diff := cmp.Diff(want, eps); diff != "" {
			t.Errorf("ListWorkEpisodes (-want +got):\n%s", diff)
		}

		for _, bad := range []string{"", "0", "-1", "+1", "abc"} {
			_, err := a.ResolveCollectionByWork(t.Context(), bad)
			assertSourceErr(t, err, source.InvalidLink, "")
			_, err = a.ListWorkEpisodes(t.Context(), bad)
			assertSourceErr(t, err, source.InvalidLink, "")
			_, err = a.ResolveTarget(bad)
			assertSourceErr(t, err, source.InvalidLink, "")
		}

		_, err = a.ResolveCollectionByWork(t.Context(), "999999999")
		assertSourceErr(t, err, source.NotFound, "动画疯")
		_, err = a.ListWorkEpisodes(t.Context(), "999999999")
		assertSourceErr(t, err, source.NotFound, "动画疯")
		_, err = a.ResolveCollectionByWork(t.Context(), "9002")
		assertSourceErr(t, err, source.Upstream, "")
		_, err = a.ListWorkEpisodes(t.Context(), "9002")
		assertSourceErr(t, err, source.Upstream, "")
		_, err = a.ListCollection(t.Context(), collectionRef{AnimeSN: 9002, Category: "0"}.encode())
		assertSourceErr(t, err, source.Upstream, "")
	})
}
