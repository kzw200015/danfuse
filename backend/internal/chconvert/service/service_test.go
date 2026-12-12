package service_test

import (
	"net/http"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	chconvertsvc "github.com/kzw200015/danfuse/backend/internal/chconvert/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
)

func TestMain(m *testing.M) {
	dbtest.Main(m)
}

func TestDefaultReadWriteAndMultiInstanceVisibility(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svcA := chconvertsvc.NewService(pool)
	svcB := chconvertsvc.NewService(pool) // 模拟另一个服务实例

	got, err := svcA.Default(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got != chconvert.ModeNone {
		t.Fatalf("initial Default() = %v, want ModeNone", got)
	}

	for _, mode := range []chconvert.Mode{chconvert.ModeSimplified, chconvert.ModeTraditional, chconvert.ModeNone} {
		updated, err := svcA.SetDefault(t.Context(), mode)
		if err != nil {
			t.Fatalf("SetDefault(%v) err = %v", mode, err)
		}
		if updated.Default != mode {
			t.Errorf("SetDefault(%v) = %+v", mode, updated)
		}
		// 另一个实例立即读到最新值
		gotB, err := svcB.Default(t.Context())
		if err != nil {
			t.Fatalf("svcB.Default() err = %v", err)
		}
		if gotB != mode {
			t.Errorf("svcB.Default() = %v, want %v", gotB, mode)
		}
	}

	_, err = svcA.SetDefault(t.Context(), chconvert.Mode(9))
	testutil.AssertAppError(t, err, http.StatusBadRequest, "简繁转换模式必须是 0、1 或 2")
}
