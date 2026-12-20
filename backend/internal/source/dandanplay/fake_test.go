package dandanplay

import (
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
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

func (f *fakeTransport) count(uri string) int                  { return f.Count(uri) }
func (f *fakeTransport) totalCalls() int                       { return f.TotalCalls() }
func (f *fakeTransport) lastRequest() testutil.RecordedRequest { return f.LastRequest() }

func (f *fakeTransport) adapter() *Adapter { return f.adapterWith(nil) }

func (f *fakeTransport) adapterWith(mutate func(*config.DandanplaySource)) *Adapter {
	a := testAdapter(f.t, mutate)
	a.client.http.Transport = f
	return a
}

func loadFixture(t *testing.T, name string) []byte {
	t.Helper()
	return testutil.LoadFixture(t, name)
}

func jsonResp(body []byte) fakeResponse { return testutil.JSONResponse(body) }
