package animeko

import (
	"errors"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

func TestParseLinkAndRegistryShareText(t *testing.T) {
	t.Parallel()
	a := testAdapter(t, "")
	reg := source.NewRegistry(a)

	t.Run("合法单集链接归一化为同一 ref", func(t *testing.T) {
		links := []string{
			"https://bgm.tv/ep/1227087",
			"http://bgm.tv/ep/1227087/",
			"https://www.bgm.tv/ep/1227087?foo=bar#comments",
			"https://bangumi.tv/ep/1227087",
			"https://www.bangumi.tv/ep/1227087/",
			"https://chii.in/ep/1227087",
			"https://www.chii.in/ep/1227087",
			"bgm.tv/ep/1227087",
			"www.bangumi.tv/ep/1227087",
			"chii.in/ep/1227087",
			"  https://BGM.TV/EP/1227087  ",
		}
		const wantRef = `{"episodeId":1227087}`
		for _, link := range links {
			got, err := a.ParseEpisodeLink(t.Context(), link)
			if err != nil {
				t.Errorf("ParseEpisodeLink(%q) error = %v", link, err)
				continue
			}
			if source.CanonicalRef(got) != wantRef {
				t.Errorf("ParseLink(%q) = %s, want %s", link, got, wantRef)
			}
		}
	})

	t.Run("经 Registry 识别含链接的分享文本", func(t *testing.T) {
		resolved, got, err := reg.ParseEpisodeLink(t.Context(), "【葬送的芙莉莲 第1话】 https://bgm.tv/ep/1227087 快来看！")
		if err != nil {
			t.Fatalf("Registry.ParseEpisodeLink error = %v", err)
		}
		if resolved.ID() != "animeko" || source.CanonicalRef(got) != `{"episodeId":1227087}` {
			t.Errorf("resolved=(%q, %s), want (animeko, {\"episodeId\":1227087})", resolved.ID(), got)
		}
	})

	t.Run("集面板贴作品链接提示去季面板", func(t *testing.T) {
		for _, link := range []string{
			"https://bgm.tv/subject/400602",
			"https://www.bangumi.tv/subject/400602/",
			"chii.in/subject/400602",
		} {
			_, err := a.ParseEpisodeLink(t.Context(), link)
			assertSourceErr(t, err, source.InvalidLink, "季面板")
		}
	})

	t.Run("非 Bangumi 域名返回 ErrUnrecognized", func(t *testing.T) {
		for _, link := range []string{
			"",
			"   ",
			"https://www.bilibili.com/video/BV1xx411c7XX",
			"https://ani.gamer.com.tw/animeVideo.php?sn=36632",
			"https://evilbgm.tv/ep/1227087",
			"https://bgm.tv.evil.com/ep/1227087",
			"ftp://bgm.tv/ep/1227087",
			"not-a-url",
		} {
			_, err := a.ParseEpisodeLink(t.Context(), link)
			if !errors.Is(err, source.ErrUnrecognized) {
				t.Errorf("ParseEpisodeLink(%q) err = %v, want ErrUnrecognized", link, err)
			}
		}
	})

	t.Run("Bangumi 域名下非法路径或 ID 返回 InvalidLink", func(t *testing.T) {
		for _, link := range []string{
			"https://bgm.tv/",
			"https://bgm.tv/ep/",
			"https://bgm.tv/ep/0",
			"https://bgm.tv/ep/-1",
			"https://bgm.tv/ep/+123",
			"https://bgm.tv/ep/abc",
			"https://bgm.tv/ep/1227087/extra",
			"https://bgm.tv/subject/",
			"https://bgm.tv/subject/0",
			"https://bgm.tv/subject/400602/reviews",
			"https://bgm.tv/user/12345",
		} {
			_, err := a.ParseEpisodeLink(t.Context(), link)
			assertSourceErr(t, err, source.InvalidLink, "")
		}
	})

	t.Run("MatchCollectionLink 无网络判定 Bangumi 作品页与单集页", func(t *testing.T) {
		for _, tc := range []struct {
			link string
			want bool
		}{
			{"https://bgm.tv/subject/400602", true},
			{"https://bangumi.tv/ep/1227087", true},
			{"https://www.chii.in/subject/400602", true},
			{"https://bgm.tv/subject/abc", false},
			{"https://www.bilibili.com/bangumi/play/ss123", false},
		} {
			if got := a.MatchCollectionLink(tc.link); got != tc.want {
				t.Errorf("MatchCollectionLink(%q) = %v, want %v", tc.link, got, tc.want)
			}
		}
	})
}

func TestDescribeAndDescribeCollection(t *testing.T) {
	t.Parallel()
	a := testAdapter(t, "")

	if a.ID() != "animeko" || a.Name() != "Animeko" {
		t.Fatalf("ID/Name = (%q, %q), want (animeko, Animeko)", a.ID(), a.Name())
	}
	if _, ok := any(a).(source.Authenticator); ok {
		t.Fatal("Animeko 不应实现 Authenticator")
	}

	d, err := a.Describe(source.Ref(`{"episodeId":1227087}`))
	if err != nil {
		t.Fatalf("Describe error = %v", err)
	}
	if d.URL != "" || d.Label != "Animeko ep1227087" {
		t.Errorf("Describe = %+v, want empty URL and label Animeko ep1227087", d)
	}
	if _, err := a.Describe(source.Ref(`{"episodeId":0}`)); err == nil {
		t.Error("Describe invalid ref should error")
	}

	for _, tt := range []struct {
		ref       string
		wantURL   string
		wantLabel string
	}{
		{`{"subjectId":400602,"type":"MAIN"}`, "", "Animeko 本篇"},
		{`{"subjectId":400602,"type":"SPECIAL"}`, "", "Animeko 特别篇"},
	} {
		cd, err := a.DescribeCollection(source.CollectionRef(tt.ref))
		if err != nil {
			t.Fatalf("DescribeCollection(%s) error = %v", tt.ref, err)
		}
		if cd.URL != tt.wantURL || cd.Label != tt.wantLabel {
			t.Errorf("DescribeCollection(%s) = %+v, want {%q %q}", tt.ref, cd, tt.wantURL, tt.wantLabel)
		}
	}
	for _, bad := range []string{`{"subjectId":0,"type":"MAIN"}`, `{"subjectId":400602,"type":"OP"}`, `{}`} {
		if _, err := a.DescribeCollection(source.CollectionRef(bad)); err == nil {
			t.Errorf("DescribeCollection(%s) should error", bad)
		}
	}
}
