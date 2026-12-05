package api_test

import (
	"context"
	"time"

	"flowlab/internal/domain"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"flowlab/internal/api"
	"flowlab/internal/scheduler"
	"flowlab/internal/storage"
)

func TestLocalSecurity(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	queue := scheduler.New(store, scheduler.DefaultLimits())
	defer queue.Close()
	const host = "127.0.0.1:8077"
	handler := api.New(store, queue, host, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	call := func(method, url, origin, csrf, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("X-FlowLab-CSRF", csrf)
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	base := "http://" + host
	session := call("GET", base+"/api/session", "", "", "", nil)
	if session.Code != 200 {
		t.Fatal(session.Code)
	}
	cookie := session.Result().Cookies()[0]
	for _, test := range []struct {
		name, method, url, origin, csrf, body string
		cookie                                *http.Cookie
		want                                  int
	}{
		{"navigation", "GET", base + "/", "", "", "", nil, 200},
		{"host", "GET", "http://other.test/", "", "", "", nil, 403},
		{"origin", "GET", base + "/api/session", "http://other.test", "", "", nil, 403},
		{"session", "GET", base + "/api/workflows", "", "", "", nil, 401},
		{"csrf", "POST", base + "/api/validate", base, "", "{}", cookie, 403},
		{"validate", "POST", base + "/api/validate", base, cookie.Value, "{}", cookie, 200},
		{"malformed", "POST", base + "/api/validate", base, cookie.Value, "{} {}", cookie, 400},
		{"size", "POST", base + "/api/validate", base, cookie.Value, strings.Repeat(" ", 263000) + "{}", cookie, 413},
	} {
		t.Run(test.name, func(t *testing.T) {
			rec := call(test.method, test.url, test.origin, test.csrf, test.body, test.cookie)
			if rec.Code != test.want {
				t.Fatalf("status %d, want %d: %s", rec.Code, test.want, rec.Body)
			}
		})
	}
}

type flushRecorder struct {
	*httptest.ResponseRecorder
	stop func()
}

func (r flushRecorder) SetWriteDeadline(time.Time) error { return nil }

func (r flushRecorder) Flush() {
	r.ResponseRecorder.Flush()
	r.stop()
}

func TestSSEReplay(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "sse.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	run := domain.Run{ID: "run", State: "pending", Version: domain.WorkflowVersion{Workflow: domain.Workflow{ID: "flow"}}, Created: time.Now()}
	if err := store.AddRun(run); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"running", "completed"} {
		if err := store.Event(run.ID, state, nil); err != nil {
			t.Fatal(err)
		}
	}
	queue := scheduler.New(store, scheduler.DefaultLimits())
	defer queue.Close()
	const base = "http://127.0.0.1:8077"
	handler := api.New(store, queue, "127.0.0.1:8077", http.NotFoundHandler())
	session := httptest.NewRecorder()
	handler.ServeHTTP(session, httptest.NewRequest("GET", base+"/api/session", nil))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	request := httptest.NewRequestWithContext(ctx, "GET", base+"/api/runs/run/events", nil)
	request.AddCookie(session.Result().Cookies()[0])
	request.Header.Set("Last-Event-ID", "1")
	rec := flushRecorder{ResponseRecorder: httptest.NewRecorder(), stop: cancel}
	handler.ServeHTTP(rec, request)
	if got := rec.Body.String(); !strings.Contains(got, "id: 2") || strings.Contains(got, "id: 1") || !strings.Contains(got, "completed") {
		t.Fatalf("bad replay: %s", got)
	}
}
