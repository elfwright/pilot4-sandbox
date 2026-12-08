package app

import (
	"encoding/json"
	"strings"
	"testing"

	"example.com/sandbox/backend/internal/models"
)

func xCache(t *testing.T, ts *testServer, id, token string) (string, int) {
	t.Helper()
	resp, _ := ts.do(t, "GET", "/v1/creatives/"+id, token, "")
	return resp.Header.Get("X-Cache"), resp.StatusCode
}

func TestReadThroughCache(t *testing.T) {
	ts := newTestServer(t, true)
	_, body := ts.do(t, "POST", "/v1/creatives", testUser, `{"name":"Spring launch banner"}`)
	var c models.Creative
	if err := json.Unmarshal([]byte(body), &c); err != nil {
		t.Fatal(err)
	}

	// A pending creative is never kept: the worker may tag it at any moment.
	for i := 0; i < 2; i++ {
		if got, code := xCache(t, ts, c.Id, testUser); got != "miss" || code != 200 {
			t.Fatalf("pending read %d: X-Cache %q status %d, want miss 200", i, got, code)
		}
	}
	if _, body := ts.do(t, "GET", "/v1/creatives/"+c.Id, testUser, ""); strings.Contains(body, "tagged_at") {
		t.Fatalf("pending read: body %s, want no tagged_at", body)
	}
	if ts.redis.Exists("creative:" + c.Id) {
		t.Fatal("pending creative was cached")
	}

	ts.store.settle(c.Id, "banner")
	if got, _ := xCache(t, ts, c.Id, testUser); got != "miss" {
		t.Fatalf("first settled read: X-Cache %q, want miss", got)
	}
	readsBefore := ts.store.reads
	resp, body := ts.do(t, "GET", "/v1/creatives/"+c.Id, testUser, "")
	if resp.Header.Get("X-Cache") != "hit" || !strings.Contains(body, `"tag":"banner"`) ||
		!strings.Contains(body, `"tagged_at":"2030-01-01T00:02:00Z"`) {
		t.Fatalf("second settled read: X-Cache %q body %s, want hit with the tag and its time", resp.Header.Get("X-Cache"), body)
	}
	if ts.store.reads != readsBefore {
		t.Fatal("a cache hit read the store")
	}
	if ttl := ts.redis.TTL("creative:" + c.Id); ttl != CacheTTL {
		t.Fatalf("TTL = %v, want %v", ttl, CacheTTL)
	}

	// Another organization's caller never gets the cached copy.
	if got, code := xCache(t, ts, c.Id, "test-org_other-user"); got != "miss" || code != 404 {
		t.Fatalf("other organization: X-Cache %q status %d, want miss 404", got, code)
	}

	ts.redis.FastForward(CacheTTL)
	if got, _ := xCache(t, ts, c.Id, testUser); got != "miss" {
		t.Fatalf("after the TTL: X-Cache %q, want miss", got)
	}
}

func TestCacheDownFallsBackToStore(t *testing.T) {
	ts := newTestServer(t, true)
	_, body := ts.do(t, "POST", "/v1/creatives", testUser, `{"name":"Spring launch banner"}`)
	var c models.Creative
	if err := json.Unmarshal([]byte(body), &c); err != nil {
		t.Fatal(err)
	}
	ts.redis.Close()
	if got, code := xCache(t, ts, c.Id, testUser); got != "miss" || code != 200 {
		t.Fatalf("Redis down: X-Cache %q status %d, want miss 200", got, code)
	}
}
