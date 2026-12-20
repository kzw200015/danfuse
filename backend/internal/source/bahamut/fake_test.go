package bahamut

import (
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
)

type fakeResponse = testutil.FakeResponse

type fakeTransport struct {
	*testutil.FakeTransport
	t *testing.T
}

func newFakeTransport(t *testing.T, responses map[string][]fakeResponse) *fakeTransport {
	t.Helper()
	return &fakeTransport{FakeTransport: testutil.NewFakeTransport(t, responses), t: t}
}

func (f *fakeTransport) count(uri string) int { return f.Count(uri) }

func (f *fakeTransport) adapter() *Adapter {
	a := testAdapter(f.t, "")
	a.client.http.Transport = f
	return a
}

func loadFixture(t *testing.T, name string) []byte {
	t.Helper()
	return testutil.LoadFixture(t, name)
}

func jsonResp(body []byte) fakeResponse { return testutil.JSONResponse(body) }
