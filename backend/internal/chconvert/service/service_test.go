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

func TestPolicyReadWriteAndMultiInstanceVisibility(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	svcA := chconvertsvc.NewService(pool)
	svcB := chconvertsvc.NewService(pool) // 模拟另一个服务实例

	got, err := svcA.Policy(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got != chconvert.PolicyFollow {
		t.Fatalf("initial Policy() = %q, want %q", got, chconvert.PolicyFollow)
	}

	policies := []chconvert.Policy{
		chconvert.PolicyNone,
		chconvert.PolicySimplified,
		chconvert.PolicyTraditional,
		chconvert.PolicyFollow,
	}
	for _, policy := range policies {
		updated, err := svcA.SetPolicy(t.Context(), policy)
		if err != nil {
			t.Fatalf("SetPolicy(%q) err = %v", policy, err)
		}
		if updated.Mode != policy {
			t.Errorf("SetPolicy(%q) = %+v", policy, updated)
		}
		// 另一个实例立即读到最新值
		gotB, err := svcB.Policy(t.Context())
		if err != nil {
			t.Fatalf("svcB.Policy() err = %v", err)
		}
		if gotB != policy {
			t.Errorf("svcB.Policy() = %q, want %q", gotB, policy)
		}
	}

	_, err = svcA.SetPolicy(t.Context(), chconvert.Policy("invalid"))
	testutil.AssertAppError(t, err, http.StatusBadRequest, "简繁转换模式必须是 follow、none、simplified 或 traditional")
}
