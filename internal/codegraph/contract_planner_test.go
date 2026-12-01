package codegraph

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestRepoFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestAnalyzeContractDrift_RealTempRepo(t *testing.T) {
	tmpDir := t.TempDir()

	writeTestRepoFile(t, tmpDir, "go.mod", "module example.com/shop\n\ngo 1.22\n")
	writeTestRepoFile(t, tmpDir, "internal/server/routes.go", `package server

import "net/http"

type Server struct {
	mux *http.ServeMux
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /api/orders", s.handleListOrders)
	s.mux.HandleFunc("GET /api/orders/{id}", s.handleGetOrder)
	s.mux.HandleFunc("GET /api/legacy", s.handleLegacy)
}

func (s *Server) handleListOrders(w http.ResponseWriter, r *http.Request) {}
func (s *Server) handleGetOrder(w http.ResponseWriter, r *http.Request) {}
func (s *Server) handleLegacy(w http.ResponseWriter, r *http.Request) {}
`)

	writeTestRepoFile(t, tmpDir, "frontend/src/app/core/api.service.ts", `import { Injectable } from '@angular/core';

@Injectable({ providedIn: 'root' })
export class ApiService {
  constructor(private http: any) {}

  listOrders() {
    return this.http.get('/api/orders?limit=20');
  }

  getOrder(id: string) {
    return this.http.get(`+"`/api/orders/${encodeURIComponent(id)}`"+`);
  }

  callBroken() {
    // Broken frontend call with no matching backend route:
    return this.http.post('/api/missing-endpoint', {});
  }

  ignoreNonAPICalls(req: any) {
    if (req.url.startsWith('/api/')) {
      return 'ok';
    }
    return fetch('https://external.example.com/status');
  }
}
`)

	// Protected .claude directory must be completely ignored.
	writeTestRepoFile(t, tmpDir, ".claude/notes.ts", `fetch('/api/secret-claude-route');`)

	g, err := BuildGraph(tmpDir)
	if err != nil {
		t.Fatalf("BuildGraph failed: %v", err)
	}

	report := AnalyzeContractDrift(g, tmpDir)

	if report.TotalBackendRoutes != 3 {
		t.Fatalf("expected 3 backend routes, got %d (unused=%+v matched=%+v)", report.TotalBackendRoutes, report.UnusedRoutes, report.MatchedContracts)
	}
	if report.MatchedCount < 2 {
		t.Fatalf("expected at least 2 matched contracts (/api/orders & /api/orders/{id}), got %d: %+v", report.MatchedCount, report.MatchedContracts)
	}
	if report.BrokenCallCount != 1 {
		t.Fatalf("expected exactly 1 broken call, got %d: %+v", report.BrokenCallCount, report.BrokenCalls)
	}
	if report.BrokenCalls[0].Status != "broken_frontend_call" {
		t.Fatalf("expected status broken_frontend_call, got %q", report.BrokenCalls[0].Status)
	}
	if report.BrokenCalls[0].Route != "/api/missing-endpoint" {
		t.Fatalf("expected broken route /api/missing-endpoint, got %q", report.BrokenCalls[0].Route)
	}
	if report.BrokenCalls[0].FrontendFile != "frontend/src/app/core/api.service.ts" {
		t.Fatalf("expected frontend file api.service.ts, got %q", report.BrokenCalls[0].FrontendFile)
	}

	if report.UnusedRouteCount != 1 {
		t.Fatalf("expected 1 unused route (/api/legacy), got %d: %+v", report.UnusedRouteCount, report.UnusedRoutes)
	}
	if report.UnusedRoutes[0].Status != "unused_backend_route" || report.UnusedRoutes[0].Route != "/api/legacy" {
		t.Fatalf("unexpected unused route: %+v", report.UnusedRoutes[0])
	}

	// 2 of 3 backend routes matched -> 66% coverage.
	if report.CoveragePercent != 66 {
		t.Fatalf("expected CoveragePercent=66, got %d", report.CoveragePercent)
	}
	if report.HealthGrade != "C" {
		t.Fatalf("expected HealthGrade=C (1 broken call <= 2), got %q", report.HealthGrade)
	}
	if report.Summary == "" {
		t.Fatalf("expected non-empty German summary")
	}

	// Verify matched contract captures backend metadata.
	foundOrderMatch := false
	for _, m := range report.MatchedContracts {
		if m.Route == "/api/orders" && m.BackendFile == "internal/server/routes.go" && m.Method == "GET" && m.BackendLine > 0 {
			foundOrderMatch = true
			if m.Handler == "" {
				t.Errorf("expected handler symbol to be populated for /api/orders, got empty")
			}
		}
	}
	if !foundOrderMatch {
		t.Fatalf("expected matched contract for GET /api/orders with backend file/line, got %+v", report.MatchedContracts)
	}
}

func TestAnalyzeContractDrift_Exact50PercentAndGrades(t *testing.T) {
	tmpDir := t.TempDir()
	writeTestRepoFile(t, tmpDir, "go.mod", "module example.com/mini\n\ngo 1.22\n")
	writeTestRepoFile(t, tmpDir, "internal/api/routes.go", `package api

import "net/http"

func Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/orders", listOrders)
	mux.HandleFunc("GET /api/legacy", legacyHandler)
}

func listOrders(w http.ResponseWriter, r *http.Request) {}
func legacyHandler(w http.ResponseWriter, r *http.Request) {}
`)
	writeTestRepoFile(t, tmpDir, "frontend/src/app/api.service.ts", `export class ApiService {
  load() {
    fetch('/api/orders');
    fetch('/api/missing-endpoint');
  }
}
`)

	g, err := BuildGraph(tmpDir)
	if err != nil {
		t.Fatalf("BuildGraph failed: %v", err)
	}

	report := AnalyzeContractDrift(g, tmpDir)
	if report.MatchedCount != 1 {
		t.Fatalf("expected MatchedCount=1, got %d", report.MatchedCount)
	}
	if report.BrokenCallCount != 1 {
		t.Fatalf("expected BrokenCallCount=1, got %d", report.BrokenCallCount)
	}
	if report.UnusedRouteCount != 1 {
		t.Fatalf("expected UnusedRouteCount=1, got %d", report.UnusedRouteCount)
	}
	if report.CoveragePercent != 50 {
		t.Fatalf("expected CoveragePercent=50, got %d", report.CoveragePercent)
	}

	// Verify nil graph & grade formula edge cases.
	empty := AnalyzeContractDrift(nil, "")
	if empty.CoveragePercent != 100 || empty.HealthGrade != "A" {
		t.Fatalf("expected empty graph 100%%/A, got %d%%/%s", empty.CoveragePercent, empty.HealthGrade)
	}
	if empty.BrokenCalls == nil || empty.UnusedRoutes == nil || empty.MatchedContracts == nil {
		t.Fatalf("expected all slices non-nil on empty graph")
	}

	if got := contractComputeHealthGrade(0, 85); got != "A" {
		t.Errorf("expected A, got %s", got)
	}
	if got := contractComputeHealthGrade(0, 65); got != "B" {
		t.Errorf("expected B, got %s", got)
	}
	if got := contractComputeHealthGrade(2, 90); got != "C" {
		t.Errorf("expected C, got %s", got)
	}
	if got := contractComputeHealthGrade(4, 90); got != "D" {
		t.Errorf("expected D, got %s", got)
	}
	if got := contractComputeHealthGrade(6, 90); got != "F" {
		t.Errorf("expected F, got %s", got)
	}
}

func TestPlanTaskFromGraph_MultiLayerTopologicalOrder(t *testing.T) {
	tmpDir := t.TempDir()

	writeTestRepoFile(t, tmpDir, "go.mod", "module example.com/ordersapp\n\ngo 1.22\n")

	// Phase 1: types_contracts (Go types + TS models)
	writeTestRepoFile(t, tmpDir, "internal/orders/types.go", `package orders

type Order struct {
	ID     string
	Amount int
	Status string
}

type OrderFilter struct {
	Status string
}
`)
	writeTestRepoFile(t, tmpDir, "frontend/src/app/core/models.ts", `export interface OrderModel {
  id: string;
  amount: number;
  status: string;
}
`)

	// Phase 2: backend_domain (store / domain engine)
	writeTestRepoFile(t, tmpDir, "internal/orders/store.go", `package orders

type OrderStore struct {
	items []Order
}

func NewOrderStore() *OrderStore {
	return &OrderStore{}
}

func (s *OrderStore) ListOrders(filter OrderFilter) []Order {
	return s.items
}

func (s *OrderStore) CreateOrder(o Order) Order {
	s.items = append(s.items, o)
	return o
}
`)

	// Phase 3: backend_api (HTTP handler & routes)
	writeTestRepoFile(t, tmpDir, "internal/server/orders_handler.go", `package server

import (
	"net/http"

	"example.com/ordersapp/internal/orders"
)

type OrderServer struct {
	store *orders.OrderStore
}

func (s *OrderServer) RegisterOrderRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/orders", s.HandleListOrders)
	mux.HandleFunc("POST /api/orders", s.HandleCreateOrder)
}

func (s *OrderServer) HandleListOrders(w http.ResponseWriter, r *http.Request) {
	_ = s.store.ListOrders(orders.OrderFilter{})
}

func (s *OrderServer) HandleCreateOrder(w http.ResponseWriter, r *http.Request) {
	_ = s.store.CreateOrder(orders.Order{ID: "1"})
}
`)

	// Phase 4: frontend_ui (API service + Angular component)
	writeTestRepoFile(t, tmpDir, "frontend/src/app/core/api.service.ts", `import { Injectable } from '@angular/core';
import { OrderModel } from './models';

@Injectable({ providedIn: 'root' })
export class OrderApiService {
  constructor(private http: any) {}

  listOrders(): Promise<OrderModel[]> {
    return this.http.get('/api/orders');
  }
}
`)
	writeTestRepoFile(t, tmpDir, "frontend/src/app/features/orders/orders.component.ts", `import { Component } from '@angular/core';
import { OrderApiService } from '../../core/api.service';
import { OrderModel } from '../../core/models';

@Component({ selector: 'app-orders', template: '' })
export class OrdersComponent {
  orders: OrderModel[] = [];
  constructor(private api: OrderApiService) {}

  async refresh() {
    this.orders = await this.api.listOrders();
  }
}
`)

	// Phase 5: verification (Go tests)
	writeTestRepoFile(t, tmpDir, "internal/orders/store_test.go", `package orders

import "testing"

func TestOrderStore(t *testing.T) {
	s := NewOrderStore()
	s.CreateOrder(Order{ID: "ord-1", Amount: 100})
	if len(s.ListOrders(OrderFilter{})) != 1 {
		t.Fatal("expected 1 order")
	}
}
`)
	writeTestRepoFile(t, tmpDir, "internal/server/orders_handler_test.go", `package server

import (
	"testing"

	"example.com/ordersapp/internal/orders"
)

func TestOrderServer(t *testing.T) {
	_ = &OrderServer{store: orders.NewOrderStore()}
}
`)

	g, err := BuildGraph(tmpDir)
	if err != nil {
		t.Fatalf("BuildGraph failed: %v", err)
	}
	idx := BuildIndex(g)

	plan := PlanTaskFromGraph(
		g,
		idx,
		tmpDir,
		"Add Order status filter to OrderStore, OrderServer API handler, OrderApiService and OrdersComponent",
		[]string{
			"internal/orders/types.go",
			"internal/orders/store.go",
			"internal/server/orders_handler.go",
			"frontend/src/app/core/api.service.ts",
			"frontend/src/app/features/orders/orders.component.ts",
		},
		12,
	)

	if len(plan.Steps) < 6 {
		t.Fatalf("expected at least 6 plan steps across layers, got %d: %+v", len(plan.Steps), plan.Steps)
	}
	if plan.EstimatedFiles != len(plan.Steps) {
		t.Errorf("EstimatedFiles (%d) != len(Steps) (%d)", plan.EstimatedFiles, len(plan.Steps))
	}

	// Verify strict monotonic phase order & sequential 1..N numbering.
	seenPhases := make(map[string]int)
	prevRank := 0
	for i, step := range plan.Steps {
		if step.Order != i+1 {
			t.Errorf("expected sequential Order=%d, got %d", i+1, step.Order)
		}
		rank := plannerPhaseRank(step.Phase)
		if rank < prevRank {
			t.Fatalf("phases out of topological order at step %d (%s): %s (rank %d) came after rank %d; steps=%+v",
				step.Order, step.File, step.Phase, rank, prevRank, plan.Steps)
		}
		prevRank = rank
		if _, exists := seenPhases[step.Phase]; !exists {
			seenPhases[step.Phase] = step.Order
		}
		if step.Action == "" || step.Reason == "" {
			t.Errorf("step %d (%s) missing Action or Reason", step.Order, step.File)
		}
		if step.Risk != "low" && step.Risk != "medium" && step.Risk != "high" {
			t.Errorf("step %d (%s) invalid risk %q", step.Order, step.File, step.Risk)
		}
	}

	for _, requiredPhase := range []string{
		phaseTypesContracts,
		phaseBackendDomain,
		phaseBackendAPI,
		phaseFrontendUI,
		phaseVerification,
	} {
		if _, ok := seenPhases[requiredPhase]; !ok {
			t.Fatalf("expected phase %q to be present in multi-layer plan; got phases=%v steps=%+v", requiredPhase, seenPhases, plan.Steps)
		}
	}

	// Verify api.service.ts comes before orders.component.ts within frontend_ui.
	apiOrder, compOrder := 0, 0
	for _, s := range plan.Steps {
		if s.File == "frontend/src/app/core/api.service.ts" {
			apiOrder = s.Order
		}
		if s.File == "frontend/src/app/features/orders/orders.component.ts" {
			compOrder = s.Order
		}
	}
	if apiOrder == 0 || compOrder == 0 || apiOrder >= compOrder {
		t.Errorf("expected api.service.ts (order %d) before orders.component.ts (order %d)", apiOrder, compOrder)
	}

	if len(plan.AffectedTests) == 0 {
		t.Fatalf("expected populated AffectedTests, got empty")
	}
	if len(plan.AffectedRoutes) == 0 {
		t.Fatalf("expected populated AffectedRoutes, got empty")
	}
	if len(plan.RecommendedCmds) == 0 {
		t.Fatalf("expected populated RecommendedCmds, got empty")
	}
	if plan.PlanMarkdown == "" || !strings.Contains(plan.PlanMarkdown, "Phase 1:") || !strings.Contains(plan.PlanMarkdown, "Phase 5:") {
		t.Fatalf("expected rich PlanMarkdown with numbered phases, got:\n%s", plan.PlanMarkdown)
	}
	if plan.Summary == "" {
		t.Fatalf("expected non-empty German summary")
	}
	if plan.CoChangeChecklist == nil {
		t.Fatalf("expected non-nil CoChangeChecklist")
	}

	// Verify maxSteps clamping (min 3).
	clamped := PlanTaskFromGraph(g, nil, tmpDir, "Order", nil, 1)
	if len(clamped.Steps) > 3 {
		t.Fatalf("expected maxSteps clamped to min 3, got %d steps", len(clamped.Steps))
	}

	// Verify nil graph returns valid non-nil slices.
	emptyPlan := PlanTaskFromGraph(nil, nil, "", "test", nil, 0)
	if emptyPlan.Steps == nil || emptyPlan.AffectedRoutes == nil || emptyPlan.AffectedTests == nil || emptyPlan.CoChangeChecklist == nil || emptyPlan.RecommendedCmds == nil {
		t.Fatalf("expected all slices non-nil on nil graph")
	}
}
