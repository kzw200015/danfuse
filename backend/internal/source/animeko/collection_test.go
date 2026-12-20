package animeko

import (
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

func TestParseCollectionLinkSubjectAndEpisodeOrdering(t *testing.T) {
	t.Parallel()

	subBody := []byte(`{
		"id": 400602,
		"name": "葬送のフリーレン",
		"nameCn": "葬送的芙莉莲",
		"episodes": [
			{"episodeId": 1284023, "subjectId": 400602, "sort": "1", "type": "OP", "name": "勇者", "nameCn": ""},
			{"episodeId": 1284026, "subjectId": 400602, "sort": "0", "type": "ED", "name": "bliss", "nameCn": ""},
			{"episodeId": 1227087, "subjectId": 400602, "sort": "26", "ep": "1", "type": "MAIN", "name": "冒険の終わり", "nameCn": "冒险结束"},
			{"episodeId": 1227088, "subjectId": 400602, "sort": "27", "ep": "", "type": "MAIN", "name": "別に魔法じゃなくたって…", "nameCn": ""},
			{"episodeId": 1227089, "subjectId": 400602, "sort": "29.1", "ep": "29.1", "type": "MAIN", "name": "総集編", "nameCn": "总集篇"},
			{"episodeId": 1555467, "subjectId": 400602, "sort": "1", "type": "SPECIAL", "name": "魅力解剖SP", "nameCn": ""},
			{"episodeId": 1555468, "subjectId": 400602, "sort": "0", "type": "SPECIAL", "name": "第0话特典", "nameCn": "第0话特典"},
			{"episodeId": 1999999, "subjectId": 400602, "sort": "1", "type": "MAD", "name": "MAD", "nameCn": ""},
			{"episodeId": 1999998, "subjectId": 400602, "sort": "1", "type": "OTHER", "name": "Other", "nameCn": ""}
		]
	}`)

	t.Run("作品链接 MAIN 在前 SPECIAL 在后，忽略 OP/ED/MAD/OTHER", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/v2/subjects/400602": {jsonResp(subBody)},
		})
		cands, err := ft.adapter().ParseCollectionLink(t.Context(), "https://bgm.tv/subject/400602")
		if err != nil {
			t.Fatalf("ParseCollectionLink error = %v", err)
		}
		if len(cands) != 2 {
			t.Fatalf("len(cands) = %d, want 2", len(cands))
		}
		if cands[0].Kind != "MAIN" || cands[0].Group != source.CollectionGroupMain || cands[0].Preferred ||
			source.CanonicalRef(source.Ref(cands[0].Ref)) != `{"subjectId":400602,"type":"MAIN"}` {
			t.Errorf("cands[0] = {%q %q %v %s}", cands[0].Kind, cands[0].Group, cands[0].Preferred, cands[0].Ref)
		}
		if cands[1].Kind != "SPECIAL" || cands[1].Group != source.CollectionGroupSpecial || cands[1].Preferred ||
			source.CanonicalRef(source.Ref(cands[1].Ref)) != `{"subjectId":400602,"type":"SPECIAL"}` {
			t.Errorf("cands[1] = {%q %q %v %s}", cands[1].Kind, cands[1].Group, cands[1].Preferred, cands[1].Ref)
		}

		wantMain := &source.Collection{
			Title:          "葬送的芙莉莲",
			Finished:       false,
			NumberedByRule: false,
			Items: []source.CollectionItem{
				{
					Ref:              source.Ref(`{"episodeId":1227087}`),
					Number:           1,
					Label:            "葬送的芙莉莲 / 第1话 冒险结束",
					BangumiEpisodeID: 1227087,
				},
				{
					Ref:              source.Ref(`{"episodeId":1227088}`),
					Number:           27,
					Label:            "葬送的芙莉莲 / 第27话 別に魔法じゃなくたって…",
					BangumiEpisodeID: 1227088,
				},
				{
					Ref:              source.Ref(`{"episodeId":1227089}`),
					Number:           0,
					Unmatched:        source.NotInteger("29.1"),
					Label:            "葬送的芙莉莲 / 第29.1话 总集篇",
					BangumiEpisodeID: 1227089,
				},
			},
		}
		if diff := cmp.Diff(wantMain, cands[0].Collection); diff != "" {
			t.Errorf("MAIN Collection (-want +got):\n%s", diff)
		}

		wantSpecial := &source.Collection{
			Title:          "葬送的芙莉莲",
			Finished:       false,
			NumberedByRule: false,
			Items: []source.CollectionItem{
				{
					Ref:              source.Ref(`{"episodeId":1555467}`),
					Number:           1,
					Label:            "葬送的芙莉莲 / 第1话 魅力解剖SP",
					BangumiEpisodeID: 1555467,
				},
				{
					Ref:              source.Ref(`{"episodeId":1555468}`),
					Number:           0,
					Label:            "葬送的芙莉莲 / 第0话 第0话特典",
					BangumiEpisodeID: 1555468,
				},
			},
		}
		if diff := cmp.Diff(wantSpecial, cands[1].Collection); diff != "" {
			t.Errorf("SPECIAL Collection (-want +got):\n%s", diff)
		}
	})

	t.Run("贴 SPECIAL 单集链接时将 SPECIAL 排首位", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/v2/episodes/1555467": {jsonResp([]byte(`{"episodeId":1555467,"subjectId":400602,"type":"SPECIAL","sort":"1"}`))},
			"/v2/subjects/400602":  {jsonResp(subBody)},
		})
		cands, err := ft.adapter().ParseCollectionLink(t.Context(), "https://chii.in/ep/1555467")
		if err != nil {
			t.Fatalf("ParseCollectionLink error = %v", err)
		}
		if len(cands) != 2 || cands[0].Kind != "SPECIAL" || !cands[0].Preferred || cands[1].Kind != "MAIN" || cands[1].Preferred {
			t.Fatalf("cands = %+v, want [SPECIAL(Preferred), MAIN]", cands)
		}
	})

	t.Run("贴 MAIN 单集链接时将 MAIN 排首位", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/v2/episodes/1227087": {jsonResp([]byte(`{"episodeId":1227087,"subjectId":400602,"type":"MAIN","sort":"1"}`))},
			"/v2/subjects/400602":  {jsonResp(subBody)},
		})
		cands, err := ft.adapter().ParseCollectionLink(t.Context(), "https://bangumi.tv/ep/1227087")
		if err != nil {
			t.Fatalf("ParseCollectionLink error = %v", err)
		}
		if len(cands) != 2 || cands[0].Kind != "MAIN" || !cands[0].Preferred || cands[1].Kind != "SPECIAL" || cands[1].Preferred {
			t.Fatalf("cands = %+v, want [MAIN(Preferred), SPECIAL]", cands)
		}
	})

	t.Run("贴被过滤类型（OP）单集链接时均不标 Preferred", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/v2/episodes/1284023": {jsonResp([]byte(`{"episodeId":1284023,"subjectId":400602,"type":"OP","sort":"1"}`))},
			"/v2/subjects/400602":  {jsonResp(subBody)},
		})
		cands, err := ft.adapter().ParseCollectionLink(t.Context(), "https://bgm.tv/ep/1284023")
		if err != nil {
			t.Fatalf("ParseCollectionLink error = %v", err)
		}
		if len(cands) != 2 || cands[0].Preferred || cands[1].Preferred {
			t.Fatalf("cands = %+v, want neither Preferred", cands)
		}
	})
}

func TestParseCollectionLinkAndListCollectionEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("仅有 MAIN 时只返回 1 个候选", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/v2/subjects/118335": {jsonResp([]byte(`{
				"id": 118335,
				"name": "進撃の巨人 Season 2",
				"nameCn": "",
				"episodes": [
					{"episodeId": 709766, "subjectId": 118335, "sort": "26", "ep": "1", "type": "MAIN", "name": "獣の巨人", "nameCn": "兽之巨人"}
				]
			}`))},
		})
		cands, err := ft.adapter().ParseCollectionLink(t.Context(), "https://bgm.tv/subject/118335")
		if err != nil {
			t.Fatalf("error = %v", err)
		}
		if len(cands) != 1 || cands[0].Kind != "MAIN" || cands[0].Collection.Title != "進撃の巨人 Season 2" {
			t.Fatalf("cands = %+v", cands)
		}
	})

	t.Run("既无 MAIN 也无 SPECIAL 时归为 Upstream", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/v2/subjects/1": {jsonResp([]byte(`{
				"id": 1,
				"nameCn": "仅歌曲条目",
				"episodes": [
					{"episodeId": 11, "subjectId": 1, "sort": "1", "type": "OP", "name": "OP1"}
				]
			}`))},
		})
		_, err := ft.adapter().ParseCollectionLink(t.Context(), "https://bgm.tv/subject/1")
		assertSourceErr(t, err, source.Upstream, "")
	})

	t.Run("作品 404 返回 NotFound", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/v2/subjects/999": {{Status: http.StatusNotFound, Body: []byte("Subject with id 999 not found")}},
		})
		_, err := ft.adapter().ParseCollectionLink(t.Context(), "https://bgm.tv/subject/999")
		assertSourceErr(t, err, source.NotFound, "")
	})

	t.Run("ListCollection 正常返回指定分组与空分组归为 Upstream", func(t *testing.T) {
		t.Parallel()
		subJSON := []byte(`{
			"id": 118335,
			"nameCn": "进击的巨人 第二季",
			"episodes": [
				{"episodeId": 709766, "subjectId": 118335, "sort": "26", "ep": "1", "type": "MAIN", "nameCn": "兽之巨人"}
			]
		}`)
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/v2/subjects/118335": {jsonResp(subJSON)},
		})
		col, err := ft.adapter().ListCollection(t.Context(), source.CollectionRef(`{"subjectId":118335,"type":"MAIN"}`))
		if err != nil {
			t.Fatalf("ListCollection(MAIN) error = %v", err)
		}
		if col.Title != "进击的巨人 第二季" || len(col.Items) != 1 || col.Items[0].Number != 1 || col.Items[0].BangumiEpisodeID != 709766 {
			t.Errorf("col = %+v", col)
		}

		_, err = ft.adapter().ListCollection(t.Context(), source.CollectionRef(`{"subjectId":118335,"type":"SPECIAL"}`))
		assertSourceErr(t, err, source.Upstream, "")
	})
}

func TestCollectionFixtureReplay(t *testing.T) {
	t.Parallel()

	t.Run("葬送的芙莉莲：贴特别篇单集链接优先 SPECIAL 候选", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/v2/episodes/1555467": {jsonResp(loadFixture(t, "episode-1555467.json"))},
			"/v2/subjects/400602":  {jsonResp(loadFixture(t, "subject-400602.json"))},
		})
		cands, err := ft.adapter().ParseCollectionLink(t.Context(), "https://bgm.tv/ep/1555467")
		if err != nil {
			t.Fatalf("ParseCollectionLink error = %v", err)
		}
		if len(cands) != 2 || cands[0].Kind != "SPECIAL" || !cands[0].Preferred || cands[1].Kind != "MAIN" || cands[1].Preferred {
			t.Fatalf("cands = %+v, want [SPECIAL(Preferred), MAIN]", cands)
		}
		if len(cands[0].Collection.Items) != 3 || len(cands[1].Collection.Items) != 4 {
			t.Errorf("items count = (%d, %d), want (3, 4)", len(cands[0].Collection.Items), len(cands[1].Collection.Items))
		}
	})

	t.Run("进击的巨人 第二季：优先使用 ep 从 1 起算而非 sort 26", func(t *testing.T) {
		t.Parallel()
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/v2/subjects/118335": {jsonResp(loadFixture(t, "subject-118335.json"))},
		})
		cands, err := ft.adapter().ParseCollectionLink(t.Context(), "https://bgm.tv/subject/118335")
		if err != nil {
			t.Fatalf("ParseCollectionLink error = %v", err)
		}
		if len(cands) != 1 || cands[0].Kind != "MAIN" {
			t.Fatalf("cands = %+v, want single MAIN", cands)
		}
		items := cands[0].Collection.Items
		if len(items) != 4 || items[0].Number != 1 || items[0].BangumiEpisodeID != 709766 || items[3].Number != 4 {
			t.Errorf("items = %+v, want ep 1..4", items)
		}
	})
}
