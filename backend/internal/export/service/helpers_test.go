package service_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmaku/bilifmt"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/export/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding"
	seasonbindingsvc "github.com/kzw200015/danfuse/backend/internal/seasonbinding/service"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

// newService 新库里写入 testenv.SeedEpisodes 的剧（第 1 季，集 1、2），返回导出的 service。
func newService(t *testing.T) (*service.Service, *pgxpool.Pool) {
	t.Helper()
	env := testenv.New(t)
	testenv.SeedEpisodes(t, env.Pool)
	return env.Export, env.Pool
}

func assertStrings(t *testing.T, what string, got, want []string) {
	t.Helper()
	if diff := cmp.Diff(want, got, cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("%s (-want +got):\n%s", what, diff)
	}
}

// insertBinding 给集 episodeID 写入一个远端绑定和它的弹幕（danmaku_count、max_time_ms 与弹幕一致），返回绑定 ID。
// ref 每次都不同，同一集里可以有标题相同的绑定。
func insertBinding(t *testing.T, pool *pgxpool.Pool, episodeID int64, title string, offset float64, ds ...danmaku.Danmaku) int64 {
	t.Helper()
	var maxMs int32
	for _, d := range ds {
		maxMs = max(maxMs, d.TimeMs)
	}
	offsetMs, ok := danmaku.OffsetToMs(offset)
	if !ok {
		t.Fatalf("invalid offset %v", offset)
	}
	var id int64
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		now := time.Now().UTC()
		if err := tx.QueryRow(t.Context(), `
			INSERT INTO bindings (episode_id, kind, title, offset_ms, danmaku_count, max_time_ms, created_at)
			VALUES ($1, 'remote', $2, $3, $4, $5, $6)
			RETURNING id`, episodeID, title, offsetMs, len(ds), maxMs, now).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `
			INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, duration, last_fetched_at, fetch_attempted_at)
			VALUES ($1, $2, 'remote', 'fake', jsonb_build_object('name', gen_random_uuid()), 1420, $3, $3)`,
			id, episodeID, now); err != nil {
			return err
		}
		for _, d := range ds {
			if _, err := tx.Exec(t.Context(), `
				INSERT INTO danmaku (binding_id, platform, source_id, time_ms, mode, color, text)
				VALUES ($1, $2, $3, $4, $5, $6, $7)`,
				id, string(d.Platform), d.SourceID, d.TimeMs, int16(d.Mode), int32(d.Color), d.Text); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// createFolderSeasonBinding 在季 1 上用 files 建一个文件夹的季绑定（默认集号规则，第 1 集 = 本地第 1 集），
// 当场为对得上的各集建出文件绑定，标题为条目名称。
func createFolderSeasonBinding(t *testing.T, pool *pgxpool.Pool, files ...danmakufile.File) {
	t.Helper()
	form := seasonbindingsvc.FolderForm{Mapping: seasonbinding.Mapping{From: 1, To: 1}, Rule: seasonbinding.DefaultEpisodeRule()}
	if _, err := testenv.NewWithPool(t, pool).SeasonBindings.CreateFolder(t.Context(), 1, files, form); err != nil {
		t.Fatal(err)
	}
}

// decodeXML 读回导出的一份 XML：每条弹幕一行"时间 模式 颜色 ID 正文"，按 XML 里的顺序。
func decodeXML(t *testing.T, data []byte) []string {
	t.Helper()
	items, err := bilifmt.Decode(data, danmaku.PlatformNone)
	if err != nil {
		t.Fatalf("导出的 XML 解不开：%v\n%s", err, data)
	}
	got := make([]string, len(items))
	for i, d := range items {
		got[i] = fmt.Sprintf("%d %d %06x %s %s", d.TimeMs, d.Mode, d.Color, d.SourceID, d.Text)
	}
	return got
}

// exportedZip 导出的一个 zip：给出的文件名，zip 里的文件路径（按写入的顺序），每份文件读回的弹幕（decodeXML）与修改时间。
type exportedZip struct {
	Name     string
	Paths    []string
	Danmaku  map[string][]string
	Modified map[string]time.Time
}

// capture 调用 export（三种导出之一），返回给出的文件名和写出的内容。
// 检查文件名恰好给出一次、内容写在给出文件名之后。
func capture(t *testing.T, export func(open service.Open) error) (string, []byte) {
	t.Helper()
	var names []string
	var buf bytes.Buffer
	err := export(func(name string) io.Writer {
		if buf.Len() > 0 {
			t.Error("给出文件名之前已经写了内容")
		}
		names = append(names, name)
		return &buf
	})
	if err != nil {
		t.Fatalf("导出：%v", err)
	}
	if len(names) != 1 {
		t.Fatalf("文件名给出了 %d 次：%q", len(names), names)
	}
	return names[0], buf.Bytes()
}

// exportZip 调用 export（集、季的导出，capture）并读回 zip（readZip）。
// 检查 zip 里每份文件的修改时间都是同一个、在导出期间（zip 里精确到秒）。
func exportZip(t *testing.T, export func(open service.Open) error) exportedZip {
	t.Helper()
	before := time.Now().Truncate(time.Second)
	name, data := capture(t, export)
	after := time.Now()
	got := readZip(t, name, data)
	var first time.Time
	for _, path := range got.Paths {
		m := got.Modified[path]
		if m.Before(before) || m.After(after) {
			t.Errorf("%s：修改时间 = %v, want 在导出期间 [%v, %v]", path, m, before, after)
		}
		if first.IsZero() {
			first = m
		} else if !m.Equal(first) {
			t.Errorf("%s：修改时间 = %v, want 与第一份文件相同 %v", path, m, first)
		}
	}
	return got
}

// readZip 读回导出的名为 name 的 zip，检查每份文件都用 Deflate 压缩。
func readZip(t *testing.T, name string, data []byte) exportedZip {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("导出的 zip 解不开：%v", err)
	}
	got := exportedZip{Name: name, Paths: []string{}, Danmaku: map[string][]string{}, Modified: map[string]time.Time{}}
	for _, f := range zr.File {
		if f.Method != zip.Deflate {
			t.Errorf("%s：压缩方式 = %d, want Deflate", f.Name, f.Method)
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatalf("%s：%v", f.Name, err)
		}
		got.Paths = append(got.Paths, f.Name)
		got.Danmaku[f.Name] = decodeXML(t, data)
		got.Modified[f.Name] = f.Modified
	}
	return got
}
