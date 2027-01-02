package service_test

import (
	"bytes"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/gokit/database/dbtest"
	"github.com/kzw200015/gokit/testutil"

	"github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// 同一个视频不同日期的两份快照（testenv.Snapshot1、Snapshot2）。
var (
	snapshot1       = testenv.Snapshot1("20130709.xml")
	snapshot2       = testenv.Snapshot2("20130711.xml")
	snapshotDanmaku = []danmaku.Danmaku{
		{SourceID: "1", TimeMs: 1500, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "前排"},
		{SourceID: "2", TimeMs: 61250, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "好看"},
		{SourceID: "3", TimeMs: 120000, Mode: danmaku.ModeTop, Color: 0xFF0000, Text: "顶部"},
	}
	notDanmaku = danmakufile.File{Name: "README.html", Data: []byte("<html><body>历史弹幕</body></html>")}
)

func TestCreateFromFiles(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	svc, pool := newBindingService(t, &fakeAdapter{}, testutil.SlogTo(&logs))

	got, err := svc.CreateFromFiles(t.Context(), 1, []danmakufile.File{snapshot1, snapshot2})
	if err != nil {
		t.Fatal(err)
	}

	want := service.View{
		ID:             1,
		Kind:           service.KindFile,
		SourceLabel:    "弹幕文件 · 2 份",
		Title:          "20130709",
		Status:         "active",
		DanmakuCount:   3,
		ContentVersion: 1,
		MaxTimeMs:      120000,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("CreateFromFiles() (-want +got):\n%s", diff)
	}
	if items := readDanmaku(t, pool, got.ID); !slices.Equal(items, snapshotDanmaku) {
		t.Errorf("落库的弹幕 = %+v\nwant %+v", items, snapshotDanmaku)
	}
	if names := testenv.FileNames(t, svc, got.ID); !slices.Equal(names, []string{"20130709.xml", "20130711.xml"}) {
		t.Errorf("弹幕文件 = %v", names)
	}
	if wantLog := `level=INFO msg="danmaku files added" binding_id=1 files=2 added=3`; !strings.Contains(logs.String(), wantLog) {
		t.Errorf("日志 = %q, want 含 %q", logs.String(), wantLog)
	}

	// 同一集可以再建一个用弹幕文件建的绑定，不查重
	if _, err := svc.CreateFromFiles(t.Context(), 1, []danmakufile.File{snapshot1}); err != nil {
		t.Errorf("同一集再建一个: %v", err)
	}
}

// TestCreateFromFilesSameContent 一次上传里内容相同的两份文件只存一份。
func TestCreateFromFilesSameContent(t *testing.T) {
	t.Parallel()
	svc, _ := newBindingService(t, &fakeAdapter{}, testutil.Logger(t))
	copied := danmakufile.File{Name: "副本.xml", Data: snapshot1.Data}

	got, err := svc.CreateFromFiles(t.Context(), 1, []danmakufile.File{snapshot1, copied})
	if err != nil {
		t.Fatal(err)
	}
	if got.SourceLabel != "弹幕文件 · 1 份" || got.DanmakuCount != 2 {
		t.Errorf("CreateFromFiles() = %+v, want 1 份、2 条", got)
	}
}

func TestCreateFromFilesErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		episodeID int64
		files     []danmakufile.File
		status    int
		message   string
	}{
		{"空文件切片", 1, nil, http.StatusBadRequest, "请选择要上传的文件"},
		{
			"有一份认不出：整次不创建", 1,
			[]danmakufile.File{snapshot1, notDanmaku},
			http.StatusUnprocessableEntity,
			"无法识别「README.html」：不支持的弹幕文件格式或文件不完整（支持：.xml、.json）",
		},
		{"集不存在", 99, []danmakufile.File{snapshot1}, http.StatusNotFound, "集不存在"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc, pool := newBindingService(t, &fakeAdapter{}, testutil.Logger(t))

			_, err := svc.CreateFromFiles(t.Context(), tt.episodeID, tt.files)

			testutil.AssertAppError(t, err, tt.status, tt.message)
			assertNothingWritten(t, pool)
			if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM file_set_files`); n != 0 {
				t.Errorf("存下了 %d 份文件", n)
			}
		})
	}
}

func TestAppendFiles(t *testing.T) {
	t.Parallel()
	svc, pool := newBindingService(t, &fakeAdapter{}, testutil.Logger(t))
	created, err := svc.CreateFromFiles(t.Context(), 1, []danmakufile.File{snapshot1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(t.Context(), created.ID, new(int32(2500)), nil); err != nil {
		t.Fatal(err)
	}

	// 一份新的、一份已有的：已有的跳过；新的那份与已有的重叠的弹幕按主键去重
	got, err := svc.AppendFiles(t.Context(), created.ID, []danmakufile.File{snapshot2, snapshot1})
	if err != nil {
		t.Fatal(err)
	}
	if got.Files != 1 || got.Skipped != 1 || got.Added != 1 {
		t.Errorf("AppendFiles() = files %d skipped %d added %d, want 1、1、1", got.Files, got.Skipped, got.Added)
	}
	b := got.Binding
	if b.SourceLabel != "弹幕文件 · 2 份" || b.DanmakuCount != 3 || b.Title != "20130709" || b.Offset != 2.5 {
		t.Errorf("绑定 = %+v, want 2 份、3 条，标题和偏移不变", b)
	}
	if items := readDanmaku(t, pool, created.ID); !slices.Equal(items, snapshotDanmaku) {
		t.Errorf("落库的弹幕 = %+v\nwant %+v", items, snapshotDanmaku)
	}
	if v := getBinding(t, pool, created.ID).Binding.ContentVersion; v != 2 {
		t.Errorf("content_version = %d, want 2", v)
	}

	// 全部已有：什么都不改
	got, err = svc.AppendFiles(t.Context(), created.ID, []danmakufile.File{snapshot1, snapshot2})
	if err != nil {
		t.Fatal(err)
	}
	if got.Files != 0 || got.Skipped != 2 || got.Added != 0 || got.Binding.SourceLabel != "弹幕文件 · 2 份" {
		t.Errorf("全部已有：AppendFiles() = %+v", got)
	}
	if v := getBinding(t, pool, created.ID).Binding.ContentVersion; v != 2 {
		t.Errorf("全部已有：content_version = %d, want 2", v)
	}

	// 有一份认不出：什么都不加
	_, err = svc.AppendFiles(t.Context(), created.ID, []danmakufile.File{testenv.XMLFile("新.xml", "1,1,25,0,0,0,x,9", "新"), notDanmaku})
	testutil.AssertAppError(t, err, http.StatusUnprocessableEntity, "无法识别「README.html」：不支持的弹幕文件格式或文件不完整（支持：.xml、.json）")
	if names := testenv.FileNames(t, svc, created.ID); len(names) != 2 {
		t.Errorf("有一份认不出：弹幕文件 = %v, want 仍是 2 份", names)
	}
}

func TestMaxTimeIgnoresSkippedDanmaku(t *testing.T) {
	t.Parallel()
	svc, _ := newBindingService(t, &fakeAdapter{}, testutil.Logger(t))
	first := testenv.XMLFile("first.xml", "10,1,25,0,0,0,x,42", "好看")
	later := testenv.XMLFile("later.xml", "90,1,25,0,0,0,x,42", "好看")
	b, err := svc.CreateFromFiles(t.Context(), 1, []danmakufile.File{first})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.AppendFiles(t.Context(), b.ID, []danmakufile.File{later})
	if err != nil {
		t.Fatal(err)
	}
	if got.Added != 0 || got.Binding.MaxTimeMs != 10000 || got.Binding.ContentVersion != b.ContentVersion {
		t.Errorf("追加同 ID 不同时间的弹幕后统计发生变化：%+v", got)
	}
	reparsed, err := svc.Reparse(t.Context(), b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reparsed.DanmakuCount != 1 || reparsed.MaxTimeMs != 10000 {
		t.Errorf("重新解析后应只保留首份文件中 10 秒的弹幕：%+v", reparsed)
	}
}

// TestFileBindingKind 只对一种绑定有效的操作，用在另一种上时返回 400；绑定不存在时 404。
func TestFileBindingKind(t *testing.T) {
	t.Parallel()
	adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": video}}
	svc, _ := newBindingService(t, adapter, testutil.Logger(t))
	remote, err := svc.Create(t.Context(), 1, "fake/s1")
	if err != nil {
		t.Fatal(err)
	}
	file, err := svc.CreateFromFiles(t.Context(), 1, []danmakufile.File{snapshot1})
	if err != nil {
		t.Fatal(err)
	}

	const notFile = "这个绑定不是用弹幕文件建的"
	_, err = svc.AppendFiles(t.Context(), remote.ID, []danmakufile.File{snapshot2})
	testutil.AssertAppError(t, err, http.StatusBadRequest, notFile)
	_, err = svc.Reparse(t.Context(), remote.ID)
	testutil.AssertAppError(t, err, http.StatusBadRequest, notFile)
	_, err = svc.ListFiles(t.Context(), remote.ID)
	testutil.AssertAppError(t, err, http.StatusBadRequest, notFile)
	_, _, err = svc.Refetch(t.Context(), file.ID, false)
	testutil.AssertAppError(t, err, http.StatusBadRequest, "用弹幕文件建的绑定不能重新拉取")

	_, err = svc.AppendFiles(t.Context(), 99, []danmakufile.File{snapshot2})
	testutil.AssertAppError(t, err, http.StatusNotFound, "绑定不存在")
	_, err = svc.Reparse(t.Context(), 99)
	testutil.AssertAppError(t, err, http.StatusNotFound, "绑定不存在")
	_, err = svc.ListFiles(t.Context(), 99)
	testutil.AssertAppError(t, err, http.StatusNotFound, "绑定不存在")

	// 偏移、删除两种绑定都能用
	if _, err := svc.Update(t.Context(), file.ID, new(int32(-1000)), nil); err != nil {
		t.Errorf("Update offset: %v", err)
	}
	if err := svc.Delete(t.Context(), file.ID); err != nil {
		t.Errorf("Delete: %v", err)
	}
}

// TestReparse 重新解析按保存的文件重建弹幕：解析规则改了以后（这里用直接改库模拟），弹幕回到按文件解析出的样子。
func TestReparse(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	svc, pool := newBindingService(t, &fakeAdapter{}, testutil.SlogTo(&logs))
	created, err := svc.CreateFromFiles(t.Context(), 1, []danmakufile.File{snapshot1, snapshot2})
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(t.Context(), `
		DELETE FROM danmaku WHERE binding_id = 1 AND source_id = '3';
		INSERT INTO danmaku (binding_id, platform, source_id, time_ms, mode, color, text) VALUES (1, '', '4', 0, 1, 0, '旧规则解析出的');
		UPDATE bindings SET offset_ms = 3000 WHERE id = 1;`)
	if err != nil {
		t.Fatal(err)
	}

	got, err := svc.Reparse(t.Context(), created.ID)
	if err != nil {
		t.Fatal(err)
	}

	if got.DanmakuCount != 3 || got.SourceLabel != "弹幕文件 · 2 份" || got.Offset != 3 {
		t.Errorf("Reparse() = %+v, want 3 条、2 份，偏移不变", got)
	}
	if items := readDanmaku(t, pool, created.ID); !slices.Equal(items, snapshotDanmaku) {
		t.Errorf("落库的弹幕 = %+v\nwant %+v", items, snapshotDanmaku)
	}
	if v := getBinding(t, pool, created.ID).Binding.ContentVersion; v != 2 {
		t.Errorf("content_version = %d, want 2", v)
	}
	if wantLog := `level=INFO msg="danmaku files reparsed" binding_id=1 files=2 added=3`; !strings.Contains(logs.String(), wantLog) {
		t.Errorf("日志 = %q, want 含 %q", logs.String(), wantLog)
	}
}

// TestReparseUnparsable 存下的文件按现在的规则解析不了：返回 422，弹幕不动。
func TestReparseUnparsable(t *testing.T) {
	t.Parallel()
	svc, pool := newBindingService(t, &fakeAdapter{}, testutil.Logger(t))
	created, err := svc.CreateFromFiles(t.Context(), 1, []danmakufile.File{snapshot1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE file_set_files SET content = '<html></html>'::bytea, size = octet_length('<html></html>'::bytea)`); err != nil {
		t.Fatal(err)
	}

	_, err = svc.Reparse(t.Context(), created.ID)

	testutil.AssertAppError(t, err, http.StatusUnprocessableEntity, "无法识别「20130709.xml」：不支持的弹幕文件格式或文件不完整（支持：.xml、.json）")
	if items := readDanmaku(t, pool, created.ID); len(items) != 2 {
		t.Errorf("弹幕 = %+v, want 原来的 2 条", items)
	}
}

// TestFileBindingConcurrentWrites 同一独立文件绑定上的并发写操作（追加、重新解析、删除绑定）
// 经绑定对象咨询锁确定性串行执行，不死锁且满足全部持久化不变量（由 newBindingService 自动断言 AssertInvariants）。
func TestFileBindingConcurrentWrites(t *testing.T) {
	t.Parallel()

	t.Run("AppendFiles_vs_Reparse", func(t *testing.T) {
		t.Parallel()
		svc, pool := newBindingService(t, &fakeAdapter{}, testutil.Logger(t))
		created, err := svc.CreateFromFiles(t.Context(), 1, []danmakufile.File{snapshot1})
		if err != nil {
			t.Fatal(err)
		}

		// 锁住绑定行：AppendFiles 拿到绑定咨询锁后停在写弹幕的外键/更新行锁上，Reparse 确定性在咨询锁上排队
		release := dbtest.HoldRowLock(t, pool, `SELECT id FROM bindings WHERE id = $1 FOR UPDATE`, created.ID)
		errAppend, errReparse := make(chan error, 1), make(chan error, 1)
		go func() {
			_, err := svc.AppendFiles(t.Context(), created.ID, []danmakufile.File{snapshot2})
			errAppend <- err
		}()
		dbtest.WaitLockWaiters(t, pool, 1)
		go func() {
			_, err := svc.Reparse(t.Context(), created.ID)
			errReparse <- err
		}()
		dbtest.WaitLockWaiters(t, pool, 2)
		release()

		if err := <-errAppend; err != nil {
			t.Fatalf("AppendFiles: %v", err)
		}
		if err := <-errReparse; err != nil {
			t.Fatalf("Reparse: %v", err)
		}
		if items := readDanmaku(t, pool, created.ID); !slices.Equal(items, snapshotDanmaku) {
			t.Errorf("弹幕 = %+v, want %+v", items, snapshotDanmaku)
		}
	})

	t.Run("AppendFiles_vs_Delete", func(t *testing.T) {
		t.Parallel()
		svc, pool := newBindingService(t, &fakeAdapter{}, testutil.Logger(t))
		created, err := svc.CreateFromFiles(t.Context(), 1, []danmakufile.File{snapshot1})
		if err != nil {
			t.Fatal(err)
		}

		// 锁住绑定行：Delete 拿到绑定咨询锁后停在 DELETE 行锁，AppendFiles 读完事务外快照后在咨询锁上排队
		release := dbtest.HoldRowLock(t, pool, `SELECT id FROM bindings WHERE id = $1 FOR UPDATE`, created.ID)
		errAppend, errDelete := make(chan error, 1), make(chan error, 1)
		go func() {
			errDelete <- svc.Delete(t.Context(), created.ID)
		}()
		dbtest.WaitLockWaiters(t, pool, 1)
		go func() {
			_, err := svc.AppendFiles(t.Context(), created.ID, []danmakufile.File{snapshot2})
			errAppend <- err
		}()
		dbtest.WaitLockWaiters(t, pool, 2)
		release()

		if err := <-errDelete; err != nil {
			t.Fatalf("Delete: %v", err)
		}
		testutil.AssertAppError(t, <-errAppend, http.StatusNotFound, "绑定已被删除")
		if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM file_sets`); n != 0 {
			t.Errorf("file_sets = %d, want 0", n)
		}
	})
}
