package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"example.com/sandbox/backend/internal/models"
)

// fakeStore keeps creatives in memory and scopes every read to the caller's organization,
// as row-level security does in the database.
type fakeStore struct {
	fakeOrgs
	mu        sync.Mutex
	creatives []storedCreative
	reads     int
}

type storedCreative struct {
	org      string
	testUser bool
	c        models.Creative
}

func (f *fakeStore) ListCreatives(_ context.Context, org string) ([]models.Creative, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []models.Creative
	for i := len(f.creatives) - 1; i >= 0; i-- {
		if f.creatives[i].org == org {
			out = append(out, f.creatives[i].c)
		}
	}
	return out, nil
}

func (f *fakeStore) CreateCreative(_ context.Context, org, name string, testUser bool) (models.Creative, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := fmt.Sprintf("00000000-0000-4000-8000-%012d", len(f.creatives)+1)
	c := models.NewCreative(id, name, "pending", time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	f.creatives = append(f.creatives, storedCreative{org, testUser, *c})
	return *c, nil
}

func (f *fakeStore) GetCreative(_ context.Context, org, id string) (models.Creative, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	for _, s := range f.creatives {
		if s.c.Id == id && s.org == org {
			return s.c, nil
		}
	}
	return models.Creative{}, errNotFound
}

// taggedAt is when settle tags a creative.
var taggedAt = time.Date(2030, 1, 1, 0, 2, 0, 0, time.UTC)

// settle plays the worker's part: it tags a creative behind the backend's back, and records
// when, as the worker's write does.
func (f *fakeStore) settle(id, tag string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.creatives {
		if f.creatives[i].c.Id == id {
			f.creatives[i].c.Status = "tagged"
			f.creatives[i].c.Tag = &tag
			f.creatives[i].c.SetTaggedAt(taggedAt)
		}
	}
}

type testServer struct {
	*httptest.Server
	store *fakeStore
	redis *miniredis.Miniredis
}

func newTestServer(t *testing.T, withCache bool) *testServer {
	t.Helper()
	store := &fakeStore{fakeOrgs: fakeOrgs{"org_qa_test": orgB, "org_other": orgA}}
	clock := &fixedClock{time.Now()}
	sessions := newSessions(clock)
	srv := &Server{
		Store:      store,
		Auth:       &Authenticator{Local: true, Orgs: store, Sessions: sessions},
		Sessions:   sessions,
		CORSOrigin: "http://localhost:9000",
		Log:        slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	ts := &testServer{store: store}
	if withCache {
		ts.redis = miniredis.RunT(t)
		rdb := redis.NewClient(&redis.Options{Addr: ts.redis.Addr()})
		t.Cleanup(func() { rdb.Close() })
		srv.Cache = &RedisCache{Client: rdb, TTL: CacheTTL}
	}
	ts.Server = httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func (ts *testServer) do(t *testing.T, method, path, token, body string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

const testUser = "test-org_qa_test-user"

func TestHandlers(t *testing.T) {
	ts := newTestServer(t, false)

	var created models.Creative
	tests := []struct {
		name, method, path, token, body string
		wantStatus                      int
		wantHeaders                     map[string]string
		check                           func(t *testing.T, body string)
	}{
		{name: "healthz", method: "GET", path: "/healthz", wantStatus: 200,
			check: func(t *testing.T, body string) {
				if !strings.Contains(body, `"status":"ok"`) {
					t.Fatalf("body = %s", body)
				}
			}},
		{name: "healthz is never stored by a cache", method: "GET", path: "/healthz", wantStatus: 200,
			wantHeaders: map[string]string{"Cache-Control": "no-store"}},
		{name: "list without token", method: "GET", path: "/v1/creatives", wantStatus: 401},
		{name: "list as unauthorized role", method: "GET", path: "/v1/creatives",
			token: "test-org_qa_test-unauthorized", wantStatus: 403},
		{name: "add as unauthorized role", method: "POST", path: "/v1/creatives",
			token: "test-org_qa_test-unauthorized", body: `{"name":"x"}`, wantStatus: 403},
		{name: "empty list", method: "GET", path: "/v1/creatives", token: testUser, wantStatus: 200,
			check: func(t *testing.T, body string) {
				if strings.TrimSpace(body) != "[]" {
					t.Fatalf("body = %s, want []", body)
				}
			}},
		{name: "add without name", method: "POST", path: "/v1/creatives", token: testUser,
			body: `{}`, wantStatus: 400},
		{name: "add a blank name", method: "POST", path: "/v1/creatives", token: testUser,
			body: `{"name":"   "}`, wantStatus: 400},
		{name: "add a name too long", method: "POST", path: "/v1/creatives", token: testUser,
			body: `{"name":"` + strings.Repeat("n", 201) + `"}`, wantStatus: 400},
		{name: "add", method: "POST", path: "/v1/creatives", token: testUser,
			body: `{"name":"Spring launch banner"}`, wantStatus: 201,
			check: func(t *testing.T, body string) {
				if err := json.Unmarshal([]byte(body), &created); err != nil {
					t.Fatal(err)
				}
				if created.Name != "Spring launch banner" || created.Status != "pending" {
					t.Fatalf("created = %+v", created)
				}
				if s := ts.store.creatives[0]; !s.testUser || s.org != orgB {
					t.Fatalf("stored as test user %v in %s, want true in %s", s.testUser, s.org, orgB)
				}
			}},
		{name: "list after add", method: "GET", path: "/v1/creatives", token: "test-org_qa_test-admin",
			wantStatus: 200, check: func(t *testing.T, body string) {
				if !strings.Contains(body, "Spring launch banner") {
					t.Fatalf("body = %s", body)
				}
			}},
		{name: "other organization's list", method: "GET", path: "/v1/creatives",
			token: "test-org_other-user", wantStatus: 200, check: func(t *testing.T, body string) {
				if strings.TrimSpace(body) != "[]" {
					t.Fatalf("body = %s, want []", body)
				}
			}},
		{name: "get a malformed id", method: "GET", path: "/v1/creatives/nope", token: testUser, wantStatus: 404},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, body := ts.do(t, tt.method, tt.path, tt.token, tt.body)
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", resp.StatusCode, tt.wantStatus, body)
			}
			for k, want := range tt.wantHeaders {
				if got := resp.Header.Get(k); got != want {
					t.Fatalf("%s = %q, want %q", k, got, want)
				}
			}
			if tt.check != nil {
				tt.check(t, body)
			}
		})
	}

	t.Run("get own creative, no cache header without Redis", func(t *testing.T) {
		resp, body := ts.do(t, "GET", "/v1/creatives/"+created.Id, testUser, "")
		if resp.StatusCode != 200 || !strings.Contains(body, created.Id) {
			t.Fatalf("status %d body %s", resp.StatusCode, body)
		}
		if h := resp.Header.Get("X-Cache"); h != "" {
			t.Fatalf("X-Cache = %q without a cache", h)
		}
	})
	t.Run("other organization cannot read it", func(t *testing.T) {
		if resp, _ := ts.do(t, "GET", "/v1/creatives/"+created.Id, "test-org_other-user", ""); resp.StatusCode != 404 {
			t.Fatalf("status = %d, want 404", resp.StatusCode)
		}
	})
}

// TestCreativeName pins that POST /v1/creatives trims a name before checking and storing it,
// and counts its 1-to-200 limit in characters, as api/openapi.yaml's maxLength and the
// creatives table's CHECK (char_length(name) BETWEEN 1 AND 200) do, not in bytes.
func TestCreativeName(t *testing.T) {
	ts := newTestServer(t, false)
	name := strings.Repeat("é", 200) // 200 characters, 400 bytes

	resp, body := ts.do(t, "POST", "/v1/creatives", testUser, `{"name":"  `+name+`  "}`)
	if resp.StatusCode != 201 {
		t.Fatalf("200 two-byte characters: status = %d, want 201; body %s", resp.StatusCode, body)
	}
	var created models.Creative
	if err := json.Unmarshal([]byte(body), &created); err != nil {
		t.Fatal(err)
	}
	if created.Name != name {
		t.Fatalf("returned name = %q, want the 200 characters without the spaces", created.Name)
	}
	if len(ts.store.creatives) != 1 || ts.store.creatives[0].c.Name != name {
		t.Fatalf("stored %+v, want one creative named the 200 characters without the spaces", ts.store.creatives)
	}

	resp, body = ts.do(t, "POST", "/v1/creatives", testUser, `{"name":"`+name+"é"+`"}`)
	if resp.StatusCode != 400 {
		t.Fatalf("201 two-byte characters: status = %d, want 400; body %s", resp.StatusCode, body)
	}
}

// TestCreativeNameCollapsesWhitespace pins that POST /v1/creatives turns each run of
// whitespace inside a name into one space after trimming it, and counts the 1-to-200 limit on
// the collapsed name.
func TestCreativeNameCollapsesWhitespace(t *testing.T) {
	for _, tc := range []struct{ desc, jsonName, want string }{
		{"spaces and a tab", `  Summer \t  sale  `, "Summer sale"},
		{
			"over 200 characters only by its inner whitespace",
			strings.Repeat("a", 100) + ` \t\n` + strings.Repeat(" ", 60) + strings.Repeat("b", 99),
			strings.Repeat("a", 100) + " " + strings.Repeat("b", 99), // 200 characters
		},
	} {
		t.Run(tc.desc, func(t *testing.T) {
			ts := newTestServer(t, false)
			resp, body := ts.do(t, "POST", "/v1/creatives", testUser, `{"name":"`+tc.jsonName+`"}`)
			if resp.StatusCode != 201 {
				t.Fatalf("status = %d, want 201; body %s", resp.StatusCode, body)
			}
			var created models.Creative
			if err := json.Unmarshal([]byte(body), &created); err != nil {
				t.Fatal(err)
			}
			if created.Name != tc.want {
				t.Fatalf("returned name = %q, want %q", created.Name, tc.want)
			}
			if len(ts.store.creatives) != 1 || ts.store.creatives[0].c.Name != tc.want {
				t.Fatalf("stored %+v, want one creative named %q", ts.store.creatives, tc.want)
			}
		})
	}
}

func TestStandinSessionEndpoint(t *testing.T) {
	ts := newTestServer(t, false)
	if resp, _ := ts.do(t, "POST", "/v1/session", "", `{"username":"qa-tester@example.test","password":"nope"}`); resp.StatusCode != 401 {
		t.Fatalf("wrong password: status %d", resp.StatusCode)
	}
	resp, body := ts.do(t, "POST", "/v1/session", "", `{"username":"qa-tester@example.test","password":"a-long-test-password"}`)
	if resp.StatusCode != 200 {
		t.Fatalf("login: status %d body %s", resp.StatusCode, body)
	}
	var s models.Session
	if err := json.Unmarshal([]byte(body), &s); err != nil || s.Token == "" {
		t.Fatalf("session %s: %v", body, err)
	}
	if resp, _ := ts.do(t, "POST", "/v1/creatives", s.Token, `{"name":"From the UI"}`); resp.StatusCode != 201 {
		t.Fatalf("add with session: status %d", resp.StatusCode)
	}
	if got := ts.store.creatives[0]; got.testUser || got.org != orgA {
		t.Fatalf("stored as test user %v in %s, want false in %s", got.testUser, got.org, orgA)
	}
}

func TestSessionEndpointOffOutsideStandin(t *testing.T) {
	store := &fakeStore{}
	srv := &Server{Store: store, Auth: &Authenticator{Orgs: store, Verifier: fakeVerifier{}},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/session", strings.NewReader(`{}`)))
	if rec.Code != 404 {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestCORS(t *testing.T) {
	ts := newTestServer(t, false)
	req, _ := http.NewRequest("OPTIONS", ts.URL+"/v1/creatives", nil)
	req.Header.Set("Origin", "http://localhost:9000")
	req.Header.Set("Access-Control-Request-Method", "POST")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 204 || resp.Header.Get("Access-Control-Allow-Origin") != "http://localhost:9000" {
		t.Fatalf("preflight: %d %v", resp.StatusCode, resp.Header)
	}
	req, _ = http.NewRequest("GET", ts.URL+"/healthz", nil)
	req.Header.Set("Origin", "http://elsewhere.example.test")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("CORS header sent to another origin")
	}
}
