package bahamut

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

func TestParseCollectionLinkMultiCategoryAndPreferredOrder(t *testing.T) {
	t.Run("贴中文配音分组的单集链接时该分组排首位", func(t *testing.T) {
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/anime/v1/video.php?videoSn=29686": {jsonResp(loadFixture(t, "video-29686.json"))},
		})
		a := ft.adapter()
		reg := source.NewRegistry(a)

		res, err := reg.ResolveCollectionLink(t.Context(), "https://ani.gamer.com.tw/animeVideo.php?sn=29686", "")
		if err != nil {
			t.Fatalf("ResolveCollectionLink() err = %v", err)
		}
		if res.Adapter != a {
			t.Errorf("adapter mismatch")
		}
		cands := res.Candidates
		wantKinds := []string{"category:3", "category:0"}
		gotKinds := make([]string, len(cands))
		for i, c := range cands {
			gotKinds[i] = c.Kind
		}
		if diff := cmp.Diff(wantKinds, gotKinds); diff != "" {
			t.Errorf("candidate kinds (-want +got):\n%s", diff)
		}
		if cands[0].Group != source.CollectionGroupOther || !cands[0].Preferred ||
			cands[1].Group != source.CollectionGroupMain || cands[1].Preferred {
			t.Errorf("Group/Preferred = (%q,%v), (%q,%v)", cands[0].Group, cands[0].Preferred, cands[1].Group, cands[1].Preferred)
		}
		for i, c := range cands {
			if c.Collection == nil || len(c.Collection.Items) == 0 {
				t.Errorf("candidate[%d].Collection 未预填，将导致预览重复请求", i)
			}
		}

		disp0, err := a.DescribeCollection(cands[0].Ref)
		if err != nil {
			t.Fatalf("DescribeCollection(0) err = %v", err)
		}
		if disp0.URL != "https://ani.gamer.com.tw/animeRef.php?sn=112904" || disp0.Label != "动画疯 中文配音" {
			t.Errorf("DescribeCollection(0) = %+v", disp0)
		}
		disp1, err := a.DescribeCollection(cands[1].Ref)
		if err != nil {
			t.Fatalf("DescribeCollection(1) err = %v", err)
		}
		if disp1.Label != "动画疯 本篇" {
			t.Errorf("DescribeCollection(1) = %+v", disp1)
		}
	})

	t.Run("贴作品页链接按分组号升序返回所有非空分组", func(t *testing.T) {
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/anime/v1/video.php?animeSn=112904": {jsonResp(loadFixture(t, "anime-112904.json"))},
		})
		res, err := source.NewRegistry(ft.adapter()).ResolveCollectionLink(t.Context(), "https://ani.gamer.com.tw/animeRef.php?sn=112904", "")
		if err != nil {
			t.Fatalf("ResolveCollectionLink() err = %v", err)
		}
		cands := res.Candidates
		wantKinds := []string{"category:0", "category:3"}
		gotKinds := make([]string, len(cands))
		for i, c := range cands {
			gotKinds[i] = c.Kind
		}
		if diff := cmp.Diff(wantKinds, gotKinds); diff != "" {
			t.Errorf("candidate kinds (-want +got):\n%s", diff)
		}
		if cands[0].Group != source.CollectionGroupMain || cands[0].Preferred ||
			cands[1].Group != source.CollectionGroupOther || cands[1].Preferred {
			t.Errorf("Group/Preferred = (%q,%v), (%q,%v)", cands[0].Group, cands[0].Preferred, cands[1].Group, cands[1].Preferred)
		}
		for i, c := range cands {
			if c.Collection == nil || len(c.Collection.Items) == 0 {
				t.Errorf("candidate[%d].Collection 未预填，将导致预览重复请求", i)
			}
		}
	})

	t.Run("贴首位分组单集链接仍标 Preferred 且特别篇分组映射为 Special", func(t *testing.T) {
		body := []byte(`{"data":{
			"video":{"videoSn":101,"animeSn":9010,"type":0,"title":"測試番劇 [1]"},
			"anime":{
				"animeSn":9010,"title":"測試番劇 [1]",
				"episodes":{
					"0":[{"episode":1,"videoSn":101}],
					"2":[{"episode":1,"videoSn":201}]
				}
			}
		}}`)
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/anime/v1/video.php?videoSn=101": {jsonResp(body)},
		})
		cands, err := ft.adapter().ParseCollectionLink(t.Context(), "https://ani.gamer.com.tw/animeVideo.php?sn=101")
		if err != nil {
			t.Fatalf("ParseCollectionLink() err = %v", err)
		}
		if len(cands) != 2 ||
			cands[0].Kind != "category:0" || cands[0].Group != source.CollectionGroupMain || !cands[0].Preferred ||
			cands[1].Kind != "category:2" || cands[1].Group != source.CollectionGroupSpecial || cands[1].Preferred {
			t.Errorf("cands = %+v", cands)
		}
	})
}

func TestListCollectionFinishedOngoingAndNonIntegerEpisodes(t *testing.T) {
	t.Run("已完结作品：去掉分集后缀且单集 ref 与 ParseEpisodeLink 一致", func(t *testing.T) {
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/anime/v1/video.php?animeSn=113360": {jsonResp(loadFixture(t, "anime-113360.json"))},
		})
		a := ft.adapter()
		col, err := a.ListCollection(t.Context(), collectionRef{AnimeSN: 113360, Category: "0"}.encode())
		if err != nil {
			t.Fatalf("ListCollection() err = %v", err)
		}
		if col.Title != "某大叔的 VRMMO 活動記" {
			t.Errorf("Title = %q, want 某大叔的 VRMMO 活動記", col.Title)
		}
		if !col.Finished {
			t.Errorf("Finished = false, want true")
		}
		if col.NumberedByRule {
			t.Errorf("NumberedByRule = true, want false")
		}
		if len(col.Items) == 0 || col.Items[0].Number != 1 {
			t.Fatalf("unexpected items: %+v", col.Items)
		}

		// 验证单集 ParseEpisodeLink 与合集条目产出完全相同的规范化 ref
		singleRef, err := a.ParseEpisodeLink(t.Context(), "https://ani.gamer.com.tw/animeVideo.php?sn=35363")
		if err != nil {
			t.Fatalf("ParseEpisodeLink() err = %v", err)
		}
		if source.CanonicalRef(singleRef) != source.CanonicalRef(col.Items[0].Ref) {
			t.Errorf("ref mismatch: single=%s, collection=%s", singleRef, col.Items[0].Ref)
		}
	})

	t.Run("连载中作品 Finished 为 false（含 0000/00/00、2100/12/31 与当天）", func(t *testing.T) {
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/anime/v1/video.php?animeSn=113448": {jsonResp(loadFixture(t, "anime-113448.json"))},
		})
		col, err := ft.adapter().ListCollection(t.Context(), collectionRef{AnimeSN: 113448, Category: "0"}.encode())
		if err != nil {
			t.Fatalf("ListCollection() err = %v", err)
		}
		if col.Finished {
			t.Errorf("Finished = true, want false for 0000/00/00")
		}

		today := time.Now().In(time.FixedZone("Asia/Taipei", 8*3600)).Format("2006/01/02")
		for _, seasonEnd := range []string{"", "0000/00/00", "2100/12/31", today} {
			body := fmt.Appendf(nil, `{"data":{"video":{"videoSn":101,"animeSn":9002,"type":0,"title":"新番 [1]"},"anime":{"animeSn":9002,"title":"新番 [1]","seasonEnd":%q,"episodes":{"0":[{"episode":1,"videoSn":101}]}}}}`, seasonEnd)
			ft := newFakeTransport(t, map[string][]fakeResponse{
				"/anime/v1/video.php?animeSn=9002": {jsonResp(body)},
			})
			got, err := ft.adapter().ListCollection(t.Context(), collectionRef{AnimeSN: 9002, Category: "0"}.encode())
			if err != nil {
				t.Fatalf("seasonEnd=%q ListCollection() err = %v", seasonEnd, err)
			}
			if got.Finished {
				t.Errorf("seasonEnd=%q: Finished = true, want false", seasonEnd)
			}
		}
	})

	t.Run("非整数集号标为平台没有给出整数集号", func(t *testing.T) {
		body := []byte(`{"data":{
			"video":{"videoSn":101,"animeSn":9001,"type":0,"title":"測試番劇 [1]"},
			"anime":{
				"animeSn":9001,
				"title":"測試番劇 [1]",
				"seasonEnd":"2025/03/30",
				"episodes":{
					"0":[
						{"episode":1,"videoSn":101},
						{"episode":"02","videoSn":102},
						{"episode":12.5,"videoSn":103},
						{"episode":"OVA","videoSn":104},
						{"episode":"電影","videoSn":105},
						{"episode":"+3","videoSn":106},
						{"episode":"2147483648","videoSn":107}
					]
				}
			}
		}}`)
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/anime/v1/video.php?animeSn=9001": {jsonResp(body)},
		})
		col, err := ft.adapter().ListCollection(t.Context(), collectionRef{AnimeSN: 9001, Category: "0"}.encode())
		if err != nil {
			t.Fatalf("ListCollection() err = %v", err)
		}
		want := []source.CollectionItem{
			{Ref: ref{VideoSN: 101}.encode(), Number: 1, Label: "測試番劇 / [1]"},
			{Ref: ref{VideoSN: 102}.encode(), Number: 2, Label: "測試番劇 / [02]"},
			{Ref: ref{VideoSN: 103}.encode(), Unmatched: source.NotInteger("12.5"), Label: "測試番劇 / [12.5]"},
			{Ref: ref{VideoSN: 104}.encode(), Unmatched: source.NotInteger("OVA"), Label: "測試番劇 / [OVA]"},
			{Ref: ref{VideoSN: 105}.encode(), Unmatched: source.NotInteger("電影"), Label: "測試番劇 / [電影]"},
			{Ref: ref{VideoSN: 106}.encode(), Unmatched: source.NotInteger("+3"), Label: "測試番劇 / [+3]"},
			{Ref: ref{VideoSN: 107}.encode(), Unmatched: source.NotInteger("2147483648"), Label: "測試番劇 / [2147483648]"},
		}
		if diff := cmp.Diff(want, col.Items); diff != "" {
			t.Errorf("Items (-want +got):\n%s", diff)
		}
	})

	t.Run("上游返回 200 但目标分组缺失或为空时归为 Upstream 不误标失效", func(t *testing.T) {
		body := []byte(`{"data":{"video":{"videoSn":101,"animeSn":9001,"type":0,"title":"測試番劇 [1]"},"anime":{"animeSn":9001,"title":"測試番劇 [1]","episodes":{"0":[]}}}}`)
		ft := newFakeTransport(t, map[string][]fakeResponse{
			"/anime/v1/video.php?animeSn=9001": {jsonResp(body)},
		})
		a := ft.adapter()

		_, err := a.ParseCollectionLink(t.Context(), "https://ani.gamer.com.tw/animeRef.php?sn=9001")
		assertSourceErr(t, err, source.Upstream, "")

		_, err = a.ListCollection(t.Context(), collectionRef{AnimeSN: 9001, Category: "3"}.encode())
		assertSourceErr(t, err, source.Upstream, "")
	})
}
