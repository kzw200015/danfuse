// Package testutil 测试用的断言，与业务无关；组装各领域的 service、假适配器在 testenv。基础设施的测试也用它，不经过 testenv。
// 比较结构体、切片和 map 直接用 cmp.Diff（github.com/google/go-cmp），这里只放它覆盖不到的。
package testutil

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
)

// AssertAppError err 是给定状态码与提示的 *apierr.Error。
func AssertAppError(t testing.TB, err error, status int, message string) {
	t.Helper()
	appErr, ok := errors.AsType[*apierr.Error](err)
	if !ok || appErr.HTTPStatus != status || appErr.Message != message {
		t.Errorf("err = %v, want %d %q", err, status, message)
	}
}

// AssertJSON 把 got 编码成 JSON，与 want 按语义比较：字段名与值都要一致，不管字段顺序与空白；不一致时输出逐字段的差异。
// got 是 []byte 或 json.RawMessage 时当作已经编码好的 JSON（例如响应体）。
func AssertJSON(t testing.TB, got any, want string) {
	t.Helper()
	var b []byte
	switch v := got.(type) {
	case []byte:
		b = v
	case json.RawMessage:
		b = v
	default:
		var err error
		if b, err = json.Marshal(got); err != nil {
			t.Fatal(err)
		}
	}
	var g, w any
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatalf("got 不是 JSON：%s", b)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("期望值不是 JSON：%v", err)
	}
	if diff := cmp.Diff(w, g); diff != "" {
		t.Errorf("JSON 不一致 (-want +got):\n%s", diff)
	}
}

// Static 返回始终产出固定值 v 的无锁读取回调，供测试替代动态系统设置或目录源。
func Static[T any](v T) func() T {
	return func() T { return v }
}
