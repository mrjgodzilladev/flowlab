package engine_test

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"testing"
	"time"

	"flowlab/internal/domain"
	"flowlab/internal/engine"
	"flowlab/internal/graph"
)

func workflow() domain.Workflow {
	return domain.Workflow{Name: "teste", Schema: 1, Nodes: []domain.Node{
		{ID: "start", Type: "manual"},
		{ID: "condition", Type: "condition", Config: json.RawMessage(`{"predicate":{"path":"ok","op":"eq","value":true}}`)},
		{ID: "yes", Type: "constant", Config: json.RawMessage(`{"value":1}`)},
		{ID: "no", Type: "constant", Config: json.RawMessage(`{"value":2}`)},
		{ID: "join", Type: "join"},
	}, Edges: []domain.Edge{
		{Source: "start", Target: "condition", Port: "out"},
		{Source: "condition", Target: "yes", Port: "true"},
		{Source: "condition", Target: "no", Port: "false"},
		{Source: "yes", Target: "join", Port: "out"},
		{Source: "no", Target: "join", Port: "out"},
	}}
}

func TestBranches(t *testing.T) {
	plan, issues := graph.Compile(workflow())
	if len(issues) != 0 {
		t.Fatal(issues)
	}
	for _, test := range []struct{ input, skip, want string }{
		{`{"ok":true}`, "no", "[1]"},
		{`{"ok":false}`, "yes", "[2]"},
	} {
		t.Run(test.skip, func(t *testing.T) {
			results := map[string]domain.NodeExecution{}
			state := engine.Run(t.Context(), plan, json.RawMessage(test.input), 4, func(e domain.NodeExecution) { results[e.Node] = e })
			if state != "completed" || results[test.skip].State != "skipped" || string(results["join"].Output) != test.want {
				t.Fatalf("state=%s results=%+v", state, results)
			}
		})
	}
}

func TestValidation(t *testing.T) {
	for _, test := range []struct {
		name string
		edit func(*domain.Workflow)
	}{
		{"cycle", func(w *domain.Workflow) {
			w.Edges = append(w.Edges, domain.Edge{Source: "join", Target: "join", Port: "out"})
		}},
		{"missing", func(w *domain.Workflow) { w.Edges[0].Target = "missing" }},
		{"port", func(w *domain.Workflow) { w.Edges[0].Port = "true" }},
		{"duplicate", func(w *domain.Workflow) { w.Nodes = append(w.Nodes, w.Nodes[0]) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := workflow()
			test.edit(&w)
			_, issues := graph.Compile(w)
			if !graph.HasErrors(issues) {
				t.Fatal("expected an invalid graph")
			}
		})
	}
}

func TestCancelAndTimeout(t *testing.T) {
	for _, reason := range []string{"cancelled", "expired"} {
		t.Run(reason, func(t *testing.T) {
			w := domain.Workflow{Name: "wait", Schema: 1, Nodes: []domain.Node{{ID: "start", Type: "manual"}, {ID: "wait", Type: "wait", Config: json.RawMessage(`{"milliseconds":20000}`)}}, Edges: []domain.Edge{{Source: "start", Target: "wait", Port: "out"}}}
			plan, issues := graph.Compile(w)
			if len(issues) > 0 {
				t.Fatal(issues)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if reason == "expired" {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, 10*time.Millisecond)
				defer stop()
			}
			state := engine.Run(ctx, plan, json.RawMessage("null"), 2, func(e domain.NodeExecution) {
				if e.Node == "wait" && e.State == "running" && reason == "cancelled" {
					cancel()
				}
			})
			if state != reason {
				t.Fatalf("got %s, want %s", state, reason)
			}
		})
	}
}

func BenchmarkEngine(b *testing.B) {
	for _, size := range []struct {
		name  string
		count int
	}{{"small", 4}, {"medium", 30}, {"large", 100}, {"nodes-10", 10}, {"nodes-50", 50}, {"nodes-200", 200}} {
		b.Run(size.name, func(b *testing.B) {
			w := domain.Workflow{Name: "benchmark", Schema: 1, Nodes: []domain.Node{{ID: "start", Type: "manual"}}}
			for i := 1; i < size.count; i++ {
				id := fmt.Sprintf("node-%03d", i)
				w.Edges = append(w.Edges, domain.Edge{Source: w.Nodes[len(w.Nodes)-1].ID, Target: id, Port: "out"})
				w.Nodes = append(w.Nodes, domain.Node{ID: id, Type: "log"})
			}
			plan, issues := graph.Compile(w)
			if len(issues) > 0 {
				b.Fatal(issues)
			}
			b.ReportAllocs()
			input := json.RawMessage("{}")
			for b.Loop() {
				engine.Run(context.Background(), plan, input, 4, func(domain.NodeExecution) {})
			}
		})
	}
}

func TestRepeatedRunsReleaseWorkers(t *testing.T) {
	plan, issues := graph.Compile(workflow())
	if len(issues) != 0 {
		t.Fatal(issues)
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	workers := runtime.NumGoroutine()
	for range 500 {
		if state := engine.Run(t.Context(), plan, json.RawMessage(`{"ok":true}`), 4, func(domain.NodeExecution) {}); state != "completed" {
			t.Fatal(state)
		}
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	remaining := runtime.NumGoroutine()
	t.Logf("goroutines: %d -> %d, heap in use: %d -> %d bytes", workers, remaining, before.HeapInuse, after.HeapInuse)
	if remaining > workers+1 {
		t.Fatal("workers remained after executions completed")
	}
}
