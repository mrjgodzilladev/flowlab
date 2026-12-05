package api_test

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"flowlab/internal/api"
	"flowlab/internal/domain"
	"flowlab/internal/storage"
)

type streamOptions struct {
	slow     bool
	socket   func(host string, cookie *http.Cookie)
	finished chan time.Time
}

type smallSendBuffer struct{ *net.TCPListener }

func (l smallSendBuffer) Accept() (net.Conn, error) {
	conn, err := l.AcceptTCP()
	if err == nil {
		if err = conn.SetWriteBuffer(2048); err != nil {
			conn.Close()
		}
	}
	return conn, err
}

func streamFixture(t *testing.T, options ...streamOptions) (storage.Store, func(context.Context, string) *http.Response) {
	t.Helper()
	store, err := storage.Open(filepath.Join(t.TempDir(), "streams.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	run := domain.Run{ID: "stream", State: "pending", Created: time.Now()}
	if err := store.AddRun(run); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	host := listener.Addr().String()
	handler := api.New(store, nil, host, http.NotFoundHandler())
	if len(options) != 0 && options[0].slow {
		listener = smallSendBuffer{listener.(*net.TCPListener)}
		base := handler
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			base.ServeHTTP(w, r)
			if strings.HasSuffix(r.URL.Path, "/events") {
				options[0].finished <- time.Now()
			}
		})
	}
	server := &httptest.Server{Listener: listener, Config: &http.Server{Handler: handler}}
	server.Start()
	t.Cleanup(server.Close)
	client := server.Client()
	session, err := client.Get(server.URL + "/api/session")
	if err != nil {
		t.Fatal(err)
	}
	cookie := session.Cookies()[0]
	session.Body.Close()
	if len(options) != 0 && options[0].socket != nil {
		options[0].socket(host, cookie)
	}
	return store, func(ctx context.Context, cursor string) *http.Response {
		t.Helper()
		request, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/api/runs/stream/events", nil)
		if err != nil {
			t.Fatal(err)
		}
		request.AddCookie(cookie)
		request.Header.Set("Last-Event-ID", cursor)
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { response.Body.Close() })
		return response
	}
}

func TestSSETerminalEOF(t *testing.T) {
	store, stream := streamFixture(t)
	for _, state := range []string{"running", "completed"} {
		if err := store.Event("stream", state, nil); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	response := stream(ctx, "1")
	body, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != 200 || !strings.Contains(string(body), "id: 2\n") || !strings.Contains(string(body), "completed") {
		t.Fatalf("replay and EOF: HTTP %d, %q, %v", response.StatusCode, body, err)
	}
}

func TestSSELiveCompletionAndDisconnect(t *testing.T) {
	store, stream := streamFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	streams := make([]*http.Response, 8)
	for i := range streams {
		streams[i] = stream(ctx, "")
		if streams[i].StatusCode != 200 {
			t.Fatalf("stream %d: HTTP %d", i, streams[i].StatusCode)
		}
	}
	if extra := stream(ctx, ""); extra.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("saturated: HTTP %d", extra.StatusCode)
	}
	streams[0].Body.Close()
	var replacement *http.Response
	for range 10 {
		replacement = stream(ctx, "")
		if replacement.StatusCode == 200 {
			break
		}
		replacement.Body.Close()
		time.Sleep(25 * time.Millisecond)
	}
	if replacement.StatusCode != 200 {
		t.Fatal("disconnected stream did not release its slot")
	}
	streams[0] = replacement

	if err := store.Event("stream", "completed", nil); err != nil {
		t.Fatal(err)
	}
	for i, response := range streams {
		body, err := io.ReadAll(response.Body)
		if err != nil || !strings.Contains(string(body), "completed") {
			t.Fatalf("stream %d: %q, %v", i, body, err)
		}
	}
	for range 8 {
		reconnected := stream(ctx, "1")
		body, err := io.ReadAll(reconnected.Body)
		if err != nil || reconnected.StatusCode != 200 || !strings.Contains(string(body), "event: snapshot") || !strings.Contains(string(body), `"gap":false`) {
			t.Fatalf("terminal reconnect: HTTP %d, %q, %v", reconnected.StatusCode, body, err)
		}
	}
}

func TestSSEGapAndSubscriptionDuringCompletion(t *testing.T) {
	store, stream := streamFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	if err := store.Event("stream", "running", nil); err != nil {
		t.Fatal(err)
	}
	if err := store.Event("stream", "completed", &domain.NodeExecution{Node: "manual", State: "completed"}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- store.Event("stream", "completed", nil) }()
	response := stream(ctx, "999")
	body, err := io.ReadAll(response.Body)
	if err != nil || !strings.Contains(string(body), `"gap":true`) || !strings.Contains(string(body), `"node":"manual"`) || !strings.Contains(string(body), "completed") {
		t.Fatalf("gap recovery: %q, %v", body, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"sequence":3`) {
		t.Fatalf("missing terminal watermark: %q", body)
	}
}

func TestSSESlowReaderDoesNotHoldSQLite(t *testing.T) {
	var conn *net.TCPConn
	var host string
	var cookie *http.Cookie
	finished := make(chan time.Time, 1)
	store, _ := streamFixture(t, streamOptions{
		slow: true, finished: finished,
		socket: func(address string, session *http.Cookie) { host, cookie = address, session },
	})

	if err := store.Event("stream", "running", nil); err != nil {
		t.Fatal(err)
	}
	for i := range 190 {
		node := fmt.Sprintf("node-%058d", i)
		for _, state := range []string{"ready", "running", "completed"} {
			if err := store.Event("stream", state, &domain.NodeExecution{Node: node, State: state}); err != nil {
				t.Fatal(err)
			}
		}
	}
	address, err := net.ResolveTCPAddr("tcp4", host)
	if err != nil {
		t.Fatal(err)
	}
	conn, err = net.DialTCP("tcp4", nil, address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetReadBuffer(1024); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if _, err := fmt.Fprintf(conn, "GET /api/runs/stream/events HTTP/1.1\r\nHost: %s\r\nCookie: %s=%s\r\n\r\n", host, cookie.Name, cookie.Value); err != nil {
		t.Fatal(err)
	}

	time.Sleep(200 * time.Millisecond)
	persisted := make(chan error, 1)
	go func() { persisted <- store.Event("stream", "completed", nil) }()
	select {
	case err := <-persisted:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("stream blocked terminal persistence")
	}
	select {
	case end := <-finished:
		if elapsed := end.Sub(started); elapsed < 2*time.Second {
			t.Fatalf("socket did not exercise the write deadline: %v", elapsed)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("slow stream outlived the write deadline")
	}
}
