package dandanplay

import (
	"errors"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

func TestDescribeCollection(t *testing.T) {
	t.Parallel()
	a := testAdapter(t, nil)

	for _, tt := range []struct {
		ref       string
		wantLabel string
	}{
		{`{"animeId":17617,"type":"MAIN"}`, "弹弹play 本篇"},
		{`{"animeId":17617,"type":"SPECIAL"}`, "弹弹play 特别篇"},
	} {
		d, err := a.DescribeCollection(source.CollectionRef(tt.ref))
		if err != nil {
			t.Fatalf("DescribeCollection(%s) error = %v", tt.ref, err)
		}
		if d.URL != "" || d.Label != tt.wantLabel {
			t.Errorf("DescribeCollection(%s) = %+v, want empty URL and %q", tt.ref, d, tt.wantLabel)
		}
	}

	for _, bad := range []string{`{"animeId":0,"type":"MAIN"}`, `{"animeId":17617,"type":"OP"}`, `{}`} {
		if _, err := a.DescribeCollection(source.CollectionRef(bad)); err == nil {
			t.Errorf("DescribeCollection(%s) should error", bad)
		}
	}
}

func TestParseCollectionLink(t *testing.T) {
	t.Parallel()

	t.Run("仅认领 Bangumi 作品链接并经 bgmtv 拆出 MAIN 与 SPECIAL 候选", func(t *testing.T) {
		t.Parallel()
		links := []string{
			"https://bgm.tv/subject/400602",
			"http://www.bgm.tv/subject/400602/",
			"https://bangumi.tv/subject/400602?foo=bar#top",
			"https://www.bangumi.tv/subject/400602",
			"https://chii.in/subject/400602",
			"www.chii.in/subject/400602",
			"  BGM.TV/SUBJECT/400602  ",
		}
		for _, link := range links {
			tr := newFakeTransport(t, map[string][]fakeResponse{
				"/api/v2/bangumi/bgmtv/400602": {jsonResp(loadFixture(t, "bangumi-bgmtv-400602.json"))},
			})
			a := tr.adapter()

			cands, err := a.ParseCollectionLink(t.Context(), link)
			if err != nil {
				t.Fatalf("ParseCollectionLink(%q) error = %v", link, err)
			}
			if len(cands) != 2 {
				t.Fatalf("ParseCollectionLink(%q) len = %d, want 2", link, len(cands))
			}
			if cands[0].Kind != collectionTypeMain || cands[0].Group != source.CollectionGroupMain || cands[0].Preferred ||
				source.CanonicalRef(source.Ref(cands[0].Ref)) != `{"animeId":17617,"type":"MAIN"}` {
				t.Errorf("cands[0] = (%q, %q, %v, %s)", cands[0].Kind, cands[0].Group, cands[0].Preferred, cands[0].Ref)
			}
			if cands[1].Kind != collectionTypeSpecial || cands[1].Group != source.CollectionGroupSpecial || cands[1].Preferred ||
				source.CanonicalRef(source.Ref(cands[1].Ref)) != `{"animeId":17617,"type":"SPECIAL"}` {
				t.Errorf("cands[1] = (%q, %q, %v, %s)", cands[1].Kind, cands[1].Group, cands[1].Preferred, cands[1].Ref)
			}
			if cands[0].Collection == nil || len(cands[0].Collection.Items) != 4 || !cands[0].Collection.Finished || cands[0].Collection.NumberedByRule {
				t.Errorf("cands[0].Collection = %+v", cands[0].Collection)
			}
			if cands[1].Collection == nil || len(cands[1].Collection.Items) != 4 {
				t.Errorf("cands[1].Collection = %+v", cands[1].Collection)
			}
			// 确认已过滤掉 C1/C2
			for _, item := range append(cands[0].Collection.Items, cands[1].Collection.Items...) {
				if item.BangumiEpisodeID != 0 {
					t.Errorf("item.BangumiEpisodeID = %d, want 0", item.BangumiEpisodeID)
				}
			}
		}
	})

	t.Run("单集 /ep/ 与非 Bangumi 域名返回 ErrUnrecognized", func(t *testing.T) {
		t.Parallel()
		tr := newFakeTransport(t, nil)
		a := tr.adapter()

		for _, link := range []string{
			"",
			"https://bgm.tv/ep/1227087",
			"https://www.bangumi.tv/ep/1227087/",
			"https://chii.in/ep/1227087",
			"https://bgm.tv/user/123",
			"https://bgm.tv/subject/400602/reviews",
			"https://www.bilibili.com/bangumi/play/ss12345",
			"https://evilbgm.tv/subject/400602",
		} {
			if _, err := a.ParseCollectionLink(t.Context(), link); !errors.Is(err, source.ErrUnrecognized) {
				t.Errorf("ParseCollectionLink(%q) err = %v, want ErrUnrecognized", link, err)
			}
		}
		if tr.totalCalls() != 0 {
			t.Errorf("totalCalls = %d, want 0", tr.totalCalls())
		}
	})

	t.Run("非法 subject ID 返回 InvalidLink；不存在返回 NotFound", func(t *testing.T) {
		t.Parallel()
		tr := newFakeTransport(t, map[string][]fakeResponse{
			"/api/v2/bangumi/bgmtv/999999999": {jsonResp(loadFixture(t, "bangumi-not-found.json"))},
		})
		a := tr.adapter()

		for _, link := range []string{"https://bgm.tv/subject/0", "https://bgm.tv/subject/abc", "https://bgm.tv/subject/-1"} {
			_, err := a.ParseCollectionLink(t.Context(), link)
			assertSourceErr(t, err, source.InvalidLink, "")
		}
		_, err := a.ParseCollectionLink(t.Context(), "https://bgm.tv/subject/999999999")
		assertSourceErr(t, err, source.NotFound, "弹弹play")
	})
}

func TestListCollectionGroupingAndEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("正确解析正整数、小数与 0 标 NotInteger、忽略非 S 字母前缀、反映 isOnAir", func(t *testing.T) {
		t.Parallel()
		body := []byte(`{
			"errorCode": 0, "success": true,
			"bangumi": {
				"animeId": 200, "animeTitle": "连载番", "isOnAir": true,
				"episodes": [
					{"episodeId": 2001, "episodeTitle": "第1话 开始", "episodeNumber": "1"},
					{"episodeId": 2002, "episodeTitle": "第0话 序章", "episodeNumber": "0"},
					{"episodeId": 2003, "episodeTitle": "第12.5话 总集篇", "episodeNumber": "12.5"},
					{"episodeId": 2004, "episodeTitle": "S1 特别篇1", "episodeNumber": "S1"},
					{"episodeId": 2005, "episodeTitle": "s2 小写特别篇", "episodeNumber": "s2"},
					{"episodeId": 2006, "episodeTitle": "S1.5 特别总集篇", "episodeNumber": "S1.5"},
					{"episodeId": 2007, "episodeTitle": "SP 番外", "episodeNumber": "SP"},
					{"episodeId": 2008, "episodeTitle": "C1 OP", "episodeNumber": "C1"},
					{"episodeId": 2009, "episodeTitle": "T1 预告", "episodeNumber": "T1"},
					{"episodeId": 2010, "episodeTitle": "P1 PV", "episodeNumber": "P1"},
					{"episodeId": 2011, "episodeTitle": "O1 其他", "episodeNumber": "O1"}
				]
			}
		}`)
		tr := newFakeTransport(t, map[string][]fakeResponse{
			"/api/v2/bangumi/200": {jsonResp(body)},
		})
		a := tr.adapter()

		mainCol, err := a.ListCollection(t.Context(), collectionRef{AnimeID: 200, Type: collectionTypeMain}.encode())
		if err != nil {
			t.Fatalf("ListCollection(MAIN) error = %v", err)
		}
		if mainCol.Finished || mainCol.NumberedByRule || mainCol.Title != "连载番" {
			t.Errorf("mainCol meta = {Title:%q Finished:%v NumberedByRule:%v}", mainCol.Title, mainCol.Finished, mainCol.NumberedByRule)
		}
		if len(mainCol.Items) != 3 {
			t.Fatalf("len(mainCol.Items) = %d, want 3: %+v", len(mainCol.Items), mainCol.Items)
		}
		if mainCol.Items[0].Number != 1 || mainCol.Items[0].Unmatched != "" || mainCol.Items[0].Label != "连载番 / 第1话 开始" {
			t.Errorf("mainCol.Items[0] = %+v", mainCol.Items[0])
		}
		if mainCol.Items[1].Unmatched != source.NotInteger("0") {
			t.Errorf("mainCol.Items[1].Unmatched = %q, want %q", mainCol.Items[1].Unmatched, source.NotInteger("0"))
		}
		if mainCol.Items[2].Unmatched != source.NotInteger("12.5") {
			t.Errorf("mainCol.Items[2].Unmatched = %q, want %q", mainCol.Items[2].Unmatched, source.NotInteger("12.5"))
		}

		spCol, err := a.ListCollection(t.Context(), collectionRef{AnimeID: 200, Type: collectionTypeSpecial}.encode())
		if err != nil {
			t.Fatalf("ListCollection(SPECIAL) error = %v", err)
		}
		if len(spCol.Items) != 4 {
			t.Fatalf("len(spCol.Items) = %d, want 4: %+v", len(spCol.Items), spCol.Items)
		}
		if spCol.Items[0].Number != 1 || spCol.Items[0].Unmatched != "" {
			t.Errorf("spCol.Items[0] = %+v", spCol.Items[0])
		}
		if spCol.Items[1].Number != 2 || spCol.Items[1].Unmatched != "" {
			t.Errorf("spCol.Items[1] = %+v", spCol.Items[1])
		}
		if spCol.Items[2].Unmatched != source.NotInteger("S1.5") {
			t.Errorf("spCol.Items[2].Unmatched = %q", spCol.Items[2].Unmatched)
		}
		if spCol.Items[3].Unmatched != source.NotInteger("SP") {
			t.Errorf("spCol.Items[3].Unmatched = %q", spCol.Items[3].Unmatched)
		}
	})

	t.Run("无 MAIN 与 SPECIAL 分集归为 Upstream", func(t *testing.T) {
		t.Parallel()
		body := []byte(`{
			"errorCode": 0, "success": true,
			"bangumi": {
				"animeId": 300, "animeTitle": "仅OP", "isOnAir": false,
				"episodes": [{"episodeId": 3001, "episodeTitle": "C1 OP", "episodeNumber": "C1"}]
			}
		}`)
		tr := newFakeTransport(t, map[string][]fakeResponse{
			"/api/v2/bangumi/bgmtv/300": {jsonResp(body)},
			"/api/v2/bangumi/300":       {jsonResp(body)},
		})
		a := tr.adapter()

		_, err := a.ParseCollectionLink(t.Context(), "https://bgm.tv/subject/300")
		assertSourceErr(t, err, source.Upstream, "")
		_, err = a.ListCollection(t.Context(), collectionRef{AnimeID: 300, Type: collectionTypeMain}.encode())
		assertSourceErr(t, err, source.Upstream, "")
	})

	t.Run("MatchCollectionLink 仅无网络认领 Bangumi 作品页，忽略 /ep/", func(t *testing.T) {
		t.Parallel()
		a := newFakeTransport(t, nil).adapter()
		for _, tc := range []struct {
			link string
			want bool
		}{
			{"https://bgm.tv/subject/400602", true},
			{"https://bangumi.tv/subject/400602", true},
			{"https://www.chii.in/subject/400602", true},
			{"https://bgm.tv/ep/1227087", false},
			{"https://bgm.tv/subject/abc", false},
			{"https://www.bilibili.com/bangumi/play/ss123", false},
		} {
			if got := a.MatchCollectionLink(tc.link); got != tc.want {
				t.Errorf("MatchCollectionLink(%q) = %v, want %v", tc.link, got, tc.want)
			}
		}
	})
}
