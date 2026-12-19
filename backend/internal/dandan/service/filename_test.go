package service_test

import (
	"fmt"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/dandan/service"
	"github.com/kzw200015/danfuse/backend/internal/naming"
)

func describeParsed(p naming.Parsed) string {
	number := func(n *int) string {
		if n == nil {
			return "-"
		}
		return fmt.Sprint(*n)
	}
	return fmt.Sprintf("%s | %s | %s | %s", p.Title, number(p.Season), number(p.Episode), number(p.Year))
}

func TestParseFileName(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{"星海旅人 S01E02.mkv", "星海旅人 | 1 | 2 | -"},
		{"[字幕组] 星海旅人 第01话 [1080p].mkv", "星海旅人 | - | 1 | -"},
		{"[ANi] 星海旅人 - 13 [1080P][Baha][WEB-DL][AAC AVC][CHT].mp4", "星海旅人 | - | 13 | -"},
		{"星海旅人 [02][1080p].mkv", "星海旅人 | - | 2 | -"},
		{"[字幕组][星海旅人][01][1080p].mkv", "星海旅人 | - | 1 | -"},
		{"[字幕组][星海旅人 第2季][01].mkv", "星海旅人 | 2 | 1 | -"},
		{"[LoliHouse][星海旅人 / ほしうみの旅人][13][1080p].mkv", "星海旅人 / ほしうみの旅人 | - | 13 | -"},
		{"[字幕组][星海旅人第01话 副标题][1080p].mkv", "星海旅人 | - | 1 | -"},
		{"[星海旅人][01][简日双语].mkv", "星海旅人 | - | 1 | -"},
		{"[VCB-Studio][星海旅人][01][简日双语].mkv", "星海旅人 | - | 1 | -"},
		{"星海旅人 Season 00 E01.mkv", "星海旅人 | 0 | 1 | -"},
		{"[字幕组][星海旅人][12 完][1080p][1F56D642].mkv", "星海旅人 | - | 12 | -"},
		{"[星海旅人][01][1080p][1F56D642].mkv", "星海旅人 | - | 1 | -"},
		{"星海旅人第01话 副标题.mkv", "星海旅人 | - | 1 | -"},
		{"Blade Runner 2049 (2017).mkv", "Blade Runner 2049 | - | - | 2017"},
		{"Night.Watch.S02E01.1080p.WEB-DL.x.265.DDP2.0.mkv", "Night Watch | 2 | 1 | -"},
		{"Night.Watch.S02E01.5.1ch.mkv", "Night Watch | 2 | 1 | -"},
		{"Night_Watch_S02E01_1080p.mkv", "Night Watch | 2 | 1 | -"},
		{"星海旅人 (1080p) S01E01.mkv", "星海旅人 | 1 | 1 | -"},
		{"Raw (2016).mkv", "Raw | - | - | 2016"},
		{"Ma (2019).mkv", "Ma | - | - | 2019"},
		{"Opus (2025) 1080p.mkv", "Opus | - | - | 2025"},
		{"Title - 2020 - 01.mkv", "Title | - | 1 | 2020"},
		{"长夜灯塔.2020.1080p.H.265.DDP5.1.mkv", "长夜灯塔 | - | - | 2020"},
		{"长夜灯塔 (2020) [tmdbid=12345] 2160p BluRay x265.mkv", "长夜灯塔 | - | - | 2020"},
		{"[LoliHouse] 葬送的芙莉莲 / Sousou no Frieren - 01 [WebRip 1080p HEVC-10bit AAC ASSx2].mkv", "葬送的芙莉莲 / Sousou no Frieren | - | 1 | -"},
		{"星海旅人 E05 1080p.mp4", "星海旅人 | - | 5 | -"},
	}
	for _, tt := range tests {
		if got := describeParsed(service.ParseFileName(tt.name)); got != tt.want {
			t.Errorf("ParseFileName(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
}
