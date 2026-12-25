package controller

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/launchs-org/logger/model"
)

// fakeAccessIngester は、受け取ったアクセスを記録する、Ingester の偽物。
type fakeAccessIngester struct {
	raws      []model.RawAccess
	malformed int
}

// Ingest は記録して、全部を受け取ったことにする。
func (fake *fakeAccessIngester) Ingest(_ context.Context, raws []model.RawAccess, malformed int) (model.IngestResult, error) {
	fake.raws, fake.malformed = raws, malformed
	return model.IngestResult{Accepted: len(raws), Dropped: malformed}, nil
}

// TestIngestController_Access は、アクセスログの受け口が、鍵を確かめ、型の違う1件だけを捨てて読むことを確かめる。
func TestIngestController_Access(test *testing.T) {
	access, logs, gate, refusals := &fakeAccessIngester{}, &fakeIngester{}, NewIngestGate(), NewRefusalWarner(time.Now)
	router := NewRouter(NewHealthController(fakePinger{}),
		NewIngestController[model.RawEntry](fakeAuthenticator{}, logs, gate, refusals),
		NewIngestController[model.RawAccess](fakeAuthenticator{}, access, gate, refusals))
	const body = `[{"route_name":"r-1","status":200,"duration_nanos":5},{"route_name":"r-2","status":"x"}]`
	if response := send(router, http.MethodPost, "/ingest/access", "", body); response.Code != http.StatusUnauthorized || access.raws != nil {
		test.Fatalf("鍵が無ければ 401 のはずが %d でした", response.Code)
	}
	if response := send(router, http.MethodPost, "/ingest/access", testKey, body); response.Code != http.StatusOK {
		test.Fatalf("200 のはずが %d でした", response.Code)
	}
	if len(access.raws) != 1 || access.raws[0].RouteName != "r-1" || access.malformed != 1 || logs.calls != 0 {
		test.Errorf("1 件だけを、アクセスログとして読むはずが %+v(捨てた %d、ログ %d)でした", access.raws, access.malformed, logs.calls)
	}
}
