package api

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"flowlab/internal/domain"
	"flowlab/internal/graph"
	"flowlab/internal/nodes"
	"flowlab/internal/scheduler"
	"flowlab/internal/storage"
)

type Server struct {
	store    storage.Store
	queue    *scheduler.Scheduler
	host     string
	session  string
	mu       sync.Mutex
	minute   int64
	requests int
	streams  chan struct{}
}

func token() string {
	var key [32]byte
	rand.Read(key[:])
	return hex.EncodeToString(key[:])
}

func New(store storage.Store, queue *scheduler.Scheduler, host string, frontend http.Handler) http.Handler {
	s := &Server{store: store, queue: queue, host: host, session: token(), streams: make(chan struct{}, streamLimit)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/session", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "flowlab", Value: s.session, Path: "/api/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		respond(w, 200, map[string]string{"csrf": s.session})
	})
	mux.HandleFunc("GET /api/runtime", func(w http.ResponseWriter, r *http.Request) {
		var memory runtime.MemStats
		runtime.ReadMemStats(&memory)
		active, queued := s.queue.Counts()
		respond(w, 200, map[string]any{
			"goroutines": runtime.NumGoroutine(), "heapBytes": memory.HeapAlloc,
			"activeRuns": active, "queuedRuns": queued, "sseClients": len(s.streams),
		})
	})
	mux.HandleFunc("GET /api/workflows", func(w http.ResponseWriter, r *http.Request) { data, err := s.store.Workflows(); result(w, data, err) })
	mux.HandleFunc("POST /api/workflows", s.save)
	mux.HandleFunc("GET /api/workflows/{id}/revisions", func(w http.ResponseWriter, r *http.Request) {
		data, err := s.store.Revisions(r.PathValue("id"))
		if err == nil && len(data) == 0 {
			err = sql.ErrNoRows
		}
		result(w, data, err)
	})
	mux.HandleFunc("PUT /api/workflows/{id}", s.save)
	mux.HandleFunc("DELETE /api/workflows/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		_, err := s.store.Exec("DELETE FROM workflows WHERE id=?", id)
		result(w, map[string]bool{"deleted": err == nil}, err)
	})
	mux.HandleFunc("POST /api/validate", func(w http.ResponseWriter, r *http.Request) {
		var workflow domain.Workflow
		if !read(w, r, &workflow) {
			return
		}
		_, issues := graph.Compile(workflow)
		if issues == nil {
			issues = []graph.Issue{}
		}
		respond(w, 200, issues)
	})
	mux.HandleFunc("GET /api/workflows/{id}/runs", func(w http.ResponseWriter, r *http.Request) {
		params := r.URL.Query()
		filter := storage.HistoryFilter{State: params.Get("state"), From: params.Get("from"), To: params.Get("to"), Limit: 100}
		for key, target := range map[string]*int{"offset": &filter.Offset, "limit": &filter.Limit} {
			if value := params.Get(key); value != "" {
				number, err := strconv.Atoi(value)
				if err != nil || number < 0 || number > 100 || (key == "limit" && number == 0) {
					fail(w, 400, "Paginação inválida")
					return
				}
				*target = number
			}
		}
		for _, date := range []string{filter.From, filter.To} {
			if date != "" {
				if _, err := time.Parse(time.DateOnly, date); err != nil {
					fail(w, 400, "Use datas no formato AAAA-MM-DD")
					return
				}
			}
		}
		data, err := s.store.History(r.PathValue("id"), filter)
		result(w, data, err)
	})
	mux.HandleFunc("DELETE /api/workflows/{id}/runs", func(w http.ResponseWriter, r *http.Request) {
		_, err := s.store.Exec("DELETE FROM runs WHERE workflow=? AND state NOT IN ('pending','running','paused')", r.PathValue("id"))
		result(w, map[string]bool{"deleted": err == nil}, err)
	})
	mux.HandleFunc("POST /api/workflows/{id}/runs", func(w http.ResponseWriter, r *http.Request) {
		var input json.RawMessage
		if !read(w, r, &input) {
			return
		}
		workflow, err := s.store.Workflow(r.PathValue("id"))
		if err != nil {
			result(w, nil, err)
			return
		}
		debugMode := r.URL.Query().Get("mode") == "debug"
		s.start(w, domain.WorkflowVersion{Workflow: workflow}, input, "manual", debugMode)
	})
	mux.HandleFunc("POST /api/runs/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		if !s.queue.Cancel(r.PathValue("id")) {
			fail(w, 409, "Execução já encerrada ou inexistente")
			return
		}
		respond(w, 202, map[string]bool{"cancelled": true})
	})
	mux.HandleFunc("POST /api/runs/{id}/debug/{command}", func(w http.ResponseWriter, r *http.Request) {
		if !s.queue.Debug(r.PathValue("id"), r.PathValue("command")) {
			fail(w, 409, "Comando indisponível no estado atual da sessão")
			return
		}
		respond(w, 202, map[string]bool{"accepted": true})
	})
	mux.HandleFunc("GET /api/runs/{id}/results", func(w http.ResponseWriter, r *http.Request) {
		data, err := s.store.Results(r.PathValue("id"))
		result(w, data, err)
	})
	mux.HandleFunc("GET /api/runs/{id}/events", s.events)
	mux.HandleFunc("POST /api/workflows/{id}/webhook", s.enableHook)
	mux.HandleFunc("DELETE /api/workflows/{id}/webhook", func(w http.ResponseWriter, r *http.Request) {
		_, err := s.store.Exec("DELETE FROM webhooks WHERE workflow=?", r.PathValue("id"))
		result(w, map[string]bool{"enabled": false}, err)
	})
	mux.HandleFunc("POST /webhooks/{id}", s.receiveHook)
	mux.Handle("/api/", http.NotFoundHandler())
	mux.Handle("/webhooks/", http.NotFoundHandler())
	mux.Handle("/", frontend)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'self'")
		origin := r.Header.Get("Origin")
		if r.Host != s.host || (origin != "" && origin != "http://"+s.host) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			fail(w, 403, "Origem ou host inválido")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/webhooks/") {
			w.Header().Set("Cache-Control", "no-store")
			if !s.allow() {
				fail(w, 429, "Limite de requisições atingido")
				return
			}
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/session" {
			cookie, err := r.Cookie("flowlab")
			if err != nil || !equals(cookie.Value, s.session) {
				fail(w, 401, "Sessão local necessária")
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead && (origin != "http://"+s.host || !equals(r.Header.Get("X-FlowLab-CSRF"), s.session)) {
				fail(w, 403, "Verificação CSRF falhou")
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) allow() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	minute := time.Now().Unix() / 60
	if s.minute != minute {
		s.minute, s.requests = minute, 0
	}
	s.requests++
	return s.requests <= 240
}

func equals(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func respond(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func fail(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}

func result(w http.ResponseWriter, data any, err error) {
	switch {
	case err == nil:
		respond(w, 200, data)
	case errors.Is(err, sql.ErrNoRows):
		fail(w, 404, "Registro inexistente")
	case errors.Is(err, storage.Conflict):
		fail(w, 409, err.Error())
	default:
		fail(w, 500, "Falha na persistência")
	}
}

func read(w http.ResponseWriter, r *http.Request, data any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		fail(w, 415, "Use application/json")
		return false
	}
	defer r.Body.Close()
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, domain.MaxPayload))
	decoder.DisallowUnknownFields()
	err = decoder.Decode(data)
	if err == nil {
		if end := decoder.Decode(new(any)); end != io.EOF {
			err = end
			if err == nil {
				err = errors.New("valores adicionais")
			}
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		fail(w, 413, "Corpo excede 256 KiB")
		return false
	}
	if err != nil {
		fail(w, 400, "JSON inválido")
		return false
	}
	return true
}

func (s *Server) save(w http.ResponseWriter, r *http.Request) {
	var workflow domain.Workflow
	if !read(w, r, &workflow) {
		return
	}
	_, issues := graph.Compile(workflow)
	if graph.HasErrors(issues) {
		respond(w, 422, map[string]any{"error": "Workflow inválido", "issues": issues})
		return
	}
	workflow.ID = r.PathValue("id")
	if r.Method == http.MethodPost {
		workflow.ID = token()
		workflow.Revision = 0
		workflow.Archived = false
	} else {
		current, err := s.store.Workflow(workflow.ID)
		if err != nil {
			result(w, nil, err)
			return
		}
		if workflow.Revision != current.Revision {
			result(w, nil, storage.Conflict)
			return
		}
		workflow.Created = current.Created
	}
	err := s.store.Save(&workflow)
	result(w, workflow, err)
}

func (s *Server) start(w http.ResponseWriter, version domain.WorkflowVersion, input json.RawMessage, kind string, debugMode bool) {
	if version.Archived {
		fail(w, 409, "Restaure o workflow arquivado para executá-lo")
		return
	}
	if _, err := nodes.Decode(input); err != nil {
		fail(w, 400, err.Error())
		return
	}
	plan, issues := graph.Compile(version.Workflow)
	if graph.HasErrors(issues) || plan.Nodes[plan.Trigger].Type != kind {
		fail(w, 422, "Grafo ou tipo de gatilho inválido")
		return
	}
	run := domain.Run{ID: token(), Version: version, State: "pending", Created: time.Now().UTC()}
	submit := s.queue.Submit
	if debugMode {
		submit = s.queue.SubmitDebug
	}
	run.Debug = debugMode
	err := submit(run, plan, input)
	if errors.Is(err, scheduler.Full) {
		fail(w, 503, err.Error())
		return
	}
	if err != nil {
		result(w, nil, err)
		return
	}
	respond(w, 202, run)
}

func (s *Server) enableHook(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	workflow, err := s.store.Workflow(id)
	if err != nil {
		result(w, nil, err)
		return
	}
	if workflow.Archived {
		fail(w, 409, "Restaure o workflow arquivado para ativar o webhook")
		return
	}
	plan, issues := graph.Compile(workflow)
	if graph.HasErrors(issues) || plan.Nodes[plan.Trigger].Type != "webhook" {
		fail(w, 422, "O workflow precisa de um gatilho webhook")
		return
	}
	secret := token()
	digest := sha256.Sum256([]byte(secret))
	if err := s.store.EnableWebhook(workflow, digest); err != nil {
		result(w, nil, err)
		return
	}
	respond(w, 200, map[string]string{"token": secret, "path": "/webhooks/" + id})
}

func (s *Server) receiveHook(w http.ResponseWriter, r *http.Request) {
	digest := sha256.Sum256([]byte(r.Header.Get("X-FlowLab-Token")))
	version, expected, err := s.store.Webhook(r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) || (err == nil && subtle.ConstantTimeCompare(expected, digest[:]) != 1) {
		fail(w, 401, "Webhook indisponível ou token inválido")
		return
	}
	if err != nil {
		result(w, nil, err)
		return
	}
	var input json.RawMessage
	if !read(w, r, &input) {
		return
	}
	s.start(w, version, input, "webhook", false)
}
