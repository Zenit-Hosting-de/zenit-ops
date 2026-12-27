package codegraph

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func writeTestFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
}

func hasGraphEdge(g *CodeGraphSummary, from, to, rel string) bool {
	if g == nil {
		return false
	}
	for _, e := range g.Edges {
		if e.From == from && e.To == to && e.Relation == rel {
			return true
		}
	}
	return false
}

func hasGraphNode(g *CodeGraphSummary, id string) bool {
	if g == nil {
		return false
	}
	for _, n := range g.Nodes {
		if n.ID == id {
			return true
		}
	}
	return false
}

func TestIsLikelyBinaryUTF8Boundary(t *testing.T) {
	t.Parallel()

	multiByteChars := []struct {
		name string
		ch   string
	}{
		{name: "2byte_umlaut", ch: "ä"},
		{name: "3byte_emdash", ch: "—"},
		{name: "4byte_rocket", ch: "🚀"},
	}

	for _, tc := range multiByteChars {
		charBytes := []byte(tc.ch)
		// Split the multi-byte character across every possible offset overlapping binarySniffSize (8192).
		for leadCount := 1; leadCount < len(charBytes); leadCount++ {
			prefixLen := binarySniffSize - leadCount
			buf := make([]byte, 0, prefixLen+len(charBytes)+64)
			buf = append(buf, []byte(strings.Repeat("a", prefixLen))...)
			buf = append(buf, charBytes...)
			buf = append(buf, []byte(" // gültiger Kommentar nach 8192 Bytes\n")...)

			if !utf8.Valid(buf) {
				t.Fatalf("%s (lead=%d): test buffer itself must be valid UTF-8", tc.name, leadCount)
			}
			if isLikelyBinary(buf) {
				t.Errorf("%s (lead=%d): valid UTF-8 source file with multi-byte rune across byte %d was misclassified as binary",
					tc.name, leadCount, binarySniffSize)
			}
		}
	}

	// Genuine binary payloads MUST still be rejected.
	withNul := append([]byte("package main\n"), 0x00, 0x01, 0x02)
	if !isLikelyBinary(withNul) {
		t.Errorf("expected payload containing NUL byte to be classified as binary")
	}

	invalidMidUTF8 := []byte(strings.Repeat("x", 100) + "\xff\xfe\xfd" + strings.Repeat("y", 100))
	if !isLikelyBinary(invalidMidUTF8) {
		t.Errorf("expected invalid UTF-8 bytes in middle of buffer to be classified as binary")
	}
}

func TestGoMethodCallgraphGenericsAndNestedModules(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	writeTestFiles(t, repo, map[string]string{
		"go.mod": "module example.com/calldemo\n\ngo 1.22\n",
		"internal/util/generics.go": `package util

func MapSlice[T any, R any](in []T, fn func(T) R) []R {
	out := make([]R, 0, len(in))
	for _, item := range in {
		out = append(out, fn(item))
	}
	return out
}

func Identity[T any](v T) T {
	return v
}
`,
		"internal/orders/store.go": `package orders

type Order struct {
	ID string
}

type OrderStore struct{}

func NewOrderStore() *OrderStore {
	return &OrderStore{}
}

func (os *OrderStore) ListOrders() []Order {
	return []Order{{ID: "ord-1"}}
}
`,
		"internal/server/routes.go": `package server

import (
	"net/http"

	"example.com/calldemo/internal/orders"
)

type Server struct {
	store *orders.OrderStore
}

func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/orders", s.HandleListOrders)
	s.Warmup()
}

func (s *Server) Warmup() {
	_ = s.HandleListOrders
}
`,
		"internal/server/handlers.go": `package server

import (
	"net/http"

	"example.com/calldemo/internal/orders"
	"example.com/calldemo/internal/util"
)

func (s *Server) HandleListOrders(w http.ResponseWriter, r *http.Request) {
	items := s.store.ListOrders()
	ids := util.MapSlice[orders.Order, string](items, func(o orders.Order) string {
		return util.Identity[orders.Order](o).ID
	})
	if len(ids) > 0 {
		_, _ = w.Write([]byte(ids[0]))
	}
}
`,
		"internal/server/handlers_test.go": `package server

import (
	"net/http/httptest"
	"testing"

	"example.com/calldemo/internal/orders"
)

func TestHandleListOrders(t *testing.T) {
	s := &Server{store: orders.NewOrderStore()}
	req := httptest.NewRequest("GET", "/api/orders", nil)
	rec := httptest.NewRecorder()
	s.HandleListOrders(rec, req)
}
`,
	})

	g, err := BuildGraph(repo)
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}

	// Receiver method call across files in the same Go package.
	if !hasGraphEdge(g, "internal/server/routes.go", "internal/server/handlers.go", "CALLS") {
		t.Errorf("expected CALLS edge routes.go -> handlers.go via Go receiver method s.HandleListOrders")
	}
	// Struct-field receiver call across packages: s.store.ListOrders() -> orders.OrderStore.ListOrders.
	if !hasGraphEdge(g, "internal/server/handlers.go", "internal/orders/store.go", "CALLS") {
		t.Errorf("expected CALLS edge handlers.go -> store.go via struct field receiver s.store.ListOrders()")
	}
	// Generic function calls: util.MapSlice[T, R](...) and util.Identity[T](...).
	if !hasGraphEdge(g, "internal/server/handlers.go", "internal/util/generics.go", "CALLS") {
		t.Errorf("expected CALLS edge handlers.go -> generics.go via Go generic calls")
	}
	// Test file calling receiver method s.HandleListOrders -> TESTS edge.
	if !hasGraphEdge(g, "internal/server/handlers_test.go", "internal/server/handlers.go", "TESTS") {
		t.Errorf("expected TESTS edge handlers_test.go -> handlers.go via receiver method call")
	}

	// Verify nested go.mod + go.work resolution.
	workRepo := t.TempDir()
	writeTestFiles(t, workRepo, map[string]string{
		"go.work":           "go 1.22\n\nuse (\n\t./services/billing\n\t./libs/money\n)\n",
		"libs/money/go.mod": "module example.com/libs/money\n\ngo 1.22\n",
		"libs/money/euro/format.go": `package euro

func FormatCents(c int) string {
	return "EUR"
}
`,
		"services/billing/go.mod": "module example.com/services/billing\n\ngo 1.22\n",
		"services/billing/calc.go": `package billing

import "example.com/libs/money/euro"

func RenderPrice(c int) string {
	return euro.FormatCents(c)
}
`,
	})

	wg, err := BuildGraph(workRepo)
	if err != nil {
		t.Fatalf("BuildGraph go.work repo: %v", err)
	}
	if !hasGraphEdge(wg, "services/billing/calc.go", "pkg:libs/money/euro", "IMPORTS") {
		t.Errorf("expected nested go.work IMPORTS edge services/billing/calc.go -> pkg:libs/money/euro")
	}
	if !hasGraphEdge(wg, "services/billing/calc.go", "libs/money/euro/format.go", "CALLS") {
		t.Errorf("expected nested go.work CALLS edge services/billing/calc.go -> libs/money/euro/format.go")
	}
}

func TestBackendJSTSHttpRouteExtraction(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	writeTestFiles(t, repo, map[string]string{
		"src/express-routes.ts": `import express from 'express';
const app = express();
const router = express.Router();

app.get('/api/users', listUsers);
router.post('/api/users/:id', updateUser);
router.route('/api/items').put(replaceItem).delete(deleteItem);

function listUsers(req: any, res: any) { return res.json([]); }
function updateUser(req: any, res: any) { return res.json({}); }
function replaceItem(req: any, res: any) { return res.json({}); }
function deleteItem(req: any, res: any) { return res.json({}); }
`,
		"src/fastify-routes.ts": `export function registerFastify(fastify: any) {
  fastify.get('/v1/orders', getOrders);
  fastify.route({
    method: 'PATCH',
    url: '/v1/orders/:id',
    handler: patchOrder,
  });
}
function getOrders() {}
function patchOrder() {}
`,
		"src/nest.controller.ts": `import { Controller, Get, Post } from '@nestjs/common';

@Controller('api/invoices')
export class InvoicesController {
  @Get(':id')
  findOne() {
    return {};
  }

  @Post()
  createInvoice() {
    return {};
  }
}
`,
		"src/hono-routes.ts": `import { Hono } from 'hono';
const hono = new Hono();
hono.delete('/api/sessions/:id', (c: any) => c.text('ok'));
`,
	})

	g, err := BuildGraph(repo)
	if err != nil {
		t.Fatalf("BuildGraph JS/TS backend: %v", err)
	}

	expectedRoutes := []string{
		"route:GET /api/users",
		"route:POST /api/users/:id",
		"route:PUT /api/items",
		"route:DELETE /api/items",
		"route:GET /v1/orders",
		"route:PATCH /v1/orders/:id",
		"route:GET /api/invoices/:id",
		"route:POST /api/invoices",
		"route:DELETE /api/sessions/:id",
	}
	for _, rID := range expectedRoutes {
		if !hasGraphNode(g, rID) {
			t.Errorf("expected JS/TS backend route node %q to be extracted", rID)
		}
	}

	// Backend route declaration files must NOT be misclassified as frontend HTTP callers.
	drift := AnalyzeContractDrift(g, repo)
	if drift.BrokenCallCount != 0 {
		t.Errorf("expected 0 broken frontend calls in pure JS/TS backend repo, got %d: %+v", drift.BrokenCallCount, drift.BrokenCalls)
	}
	if drift.MethodMismatchCount != 0 {
		t.Errorf("expected 0 method mismatches in pure JS/TS backend repo, got %d: %+v", drift.MethodMismatchCount, drift.MethodMismatches)
	}
}

func TestPythonRelativeImportsAndRustWorkspaceResolution(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	writeTestFiles(t, repo, map[string]string{
		// Python relative imports
		"pkg/__init__.py":     "",
		"pkg/core/engine.py":  "def run_engine():\n    return True\n",
		"pkg/sub/__init__.py": "",
		"pkg/sub/utils.py":    "def helper():\n    return 42\n",
		"pkg/sub/worker.py": `from . import utils
from ..core import engine

def execute():
    return engine.run_engine() and utils.helper()
`,
		// Rust Cargo workspace with self::, crate::, and cross-crate imports
		"Cargo.toml":                       "[workspace]\nmembers = [\"crates/app\", \"crates/shared-core\"]\n",
		"crates/shared-core/Cargo.toml":    "[package]\nname = \"shared-core\"\nversion = \"0.1.0\"\n",
		"crates/shared-core/src/lib.rs":    "pub mod models;\n",
		"crates/shared-core/src/models.rs": "pub struct Order { pub id: String }\n",
		"crates/app/Cargo.toml":            "[package]\nname = \"app\"\nversion = \"0.1.0\"\n",
		"crates/app/src/lib.rs":            "pub mod config;\npub mod api;\n",
		"crates/app/src/config.rs":         "pub struct Settings;\n",
		"crates/app/src/api/handler.rs":    "pub fn serve() {}\n",
		"crates/app/src/api/mod.rs": `pub mod handler;
use self::handler::serve;
use crate::config::Settings;
use shared_core::models::Order;

pub fn boot() {
    serve();
}
`,
	})

	g, err := BuildGraph(repo)
	if err != nil {
		t.Fatalf("BuildGraph python+rust: %v", err)
	}

	if !hasGraphEdge(g, "pkg/sub/worker.py", "pkg/sub/utils.py", "IMPORTS") {
		t.Errorf("expected Python relative IMPORTS edge worker.py -> pkg/sub/utils.py")
	}
	if !hasGraphEdge(g, "pkg/sub/worker.py", "pkg/core/engine.py", "IMPORTS") {
		t.Errorf("expected Python parent relative IMPORTS edge worker.py -> pkg/core/engine.py")
	}
	if !hasGraphEdge(g, "crates/app/src/api/mod.rs", "crates/app/src/api/handler.rs", "IMPORTS") {
		t.Errorf("expected Rust self:: IMPORTS edge api/mod.rs -> api/handler.rs")
	}
	if !hasGraphEdge(g, "crates/app/src/api/mod.rs", "crates/app/src/config.rs", "IMPORTS") {
		t.Errorf("expected Rust crate:: IMPORTS edge api/mod.rs -> crates/app/src/config.rs")
	}
	if !hasGraphEdge(g, "crates/app/src/api/mod.rs", "crates/shared-core/src/models.rs", "IMPORTS") {
		t.Errorf("expected Rust workspace cross-crate IMPORTS edge api/mod.rs -> crates/shared-core/src/models.rs")
	}
}

func TestTSConfigPathsAndBaseURLResolution(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	writeTestFiles(t, repo, map[string]string{
		"tsconfig.base.json": `{
  // Base TypeScript path aliases (JSONC with trailing commas)
  "compilerOptions": {
    "baseUrl": "src",
    "paths": {
      "@/*": ["*"],
      "~/*": ["shared/*"],
    },
  },
}
`,
		"tsconfig.json": `{
  "extends": "./tsconfig.base.json",
  "compilerOptions": {
    "paths": {
      "@/*": ["*"],
      "~/*": ["shared/*"],
      "@api/*": ["services/api/*"]
    }
  }
}
`,
		"src/models/order.ts":                "export interface Order { id: string; }\n",
		"src/shared/money.ts":                "export function formatEuro(v: number): string { return `${v} EUR`; }\n",
		"src/services/api/orders.service.ts": "export class OrdersService { load() { return []; } }\n",
		"src/pages/orders.component.ts": `import { Order } from '@/models/order';
import { formatEuro } from '~/money';
import { OrdersService } from '@api/orders.service';

export class OrdersComponent {
  constructor(private orders: OrdersService) {}
  render(o: Order) {
    return formatEuro(o.id.length) + this.orders.load().length;
  }
}
`,
	})

	g, err := BuildGraph(repo)
	if err != nil {
		t.Fatalf("BuildGraph tsconfig: %v", err)
	}

	if !hasGraphEdge(g, "src/pages/orders.component.ts", "src/models/order.ts", "IMPORTS") {
		t.Errorf("expected @/* alias IMPORTS edge orders.component.ts -> src/models/order.ts")
	}
	if !hasGraphEdge(g, "src/pages/orders.component.ts", "src/shared/money.ts", "IMPORTS") {
		t.Errorf("expected ~/* alias IMPORTS edge orders.component.ts -> src/shared/money.ts")
	}
	if !hasGraphEdge(g, "src/pages/orders.component.ts", "src/services/api/orders.service.ts", "IMPORTS") {
		t.Errorf("expected @api/* alias IMPORTS edge orders.component.ts -> src/services/api/orders.service.ts")
	}
}

func TestContractDriftHTTPVerbMismatchNonAPIRoutesAndDTOs(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	writeTestFiles(t, repo, map[string]string{
		"go.mod": "module example.com/contractdemo\n\ngo 1.22\n",
		"server/routes.go": `package server

import "net/http"

func Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/orders", handleListOrders)
	mux.HandleFunc("POST /v1/deployments", handleCreateDeploy)
	mux.HandleFunc("POST /graphql", handleGraphQL)
	mux.HandleFunc("POST /auth/login", handleLogin)
	mux.HandleFunc("GET /health", handleHealth)
	mux.HandleFunc("GET /api/legacy", handleLegacy)
}

func handleListOrders(w http.ResponseWriter, r *http.Request) {}
func handleCreateDeploy(w http.ResponseWriter, r *http.Request) {}
func handleGraphQL(w http.ResponseWriter, r *http.Request) {}
func handleLogin(w http.ResponseWriter, r *http.Request) {}
func handleHealth(w http.ResponseWriter, r *http.Request) {}
func handleLegacy(w http.ResponseWriter, r *http.Request) {}
`,
		"web/src/api.service.ts": `export interface OrderDTO { id: string; }
export interface DeployResult { ok: boolean; }

export class ApiService {
  constructor(private http: any) {}

  listOrders() {
    return this.http.get<OrderDTO>('/api/orders?search=abc&limit=10');
  }

  // HTTP verb mismatch: backend only exposes GET /api/orders!
  removeOrders() {
    return this.http.delete<void>('/api/orders');
  }

  deploy() {
    return this.http.post<DeployResult>('/v1/deployments', { env: 'prod' });
  }

  runGraphQL() {
    return fetch('/graphql', { method: 'POST' });
  }

  login() {
    return fetch('/auth/login', { method: 'POST' });
  }

  checkHealth() {
    return fetch('/health');
  }

  brokenEndpoint() {
    return this.http.get('/api/does-not-exist');
  }
}
`,
	})

	g, err := BuildGraph(repo)
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}

	report := AnalyzeContractDrift(g, repo)

	// 1. DELETE /api/orders MUST be classified as method_mismatch, NOT matched!
	if report.MethodMismatchCount != 1 || len(report.MethodMismatches) != 1 {
		t.Fatalf("expected 1 HTTP method mismatch (DELETE /api/orders vs GET), got count=%d items=%+v",
			report.MethodMismatchCount, report.MethodMismatches)
	}
	mm := report.MethodMismatches[0]
	if mm.Status != "method_mismatch" || mm.Method != "DELETE" || mm.BackendMethod != "GET" {
		t.Errorf("unexpected method mismatch entry: %+v", mm)
	}
	for _, matched := range report.MatchedContracts {
		if matched.Method == "DELETE" && matched.Route == "/api/orders" {
			t.Errorf("DELETE /api/orders must NEVER appear in MatchedContracts: %+v", matched)
		}
	}

	// 2. Non-/api/ routes (/v1/deployments, /graphql, /auth/login, /health) must be retained and matched.
	matchedPaths := make(map[string]ContractLink)
	for _, m := range report.MatchedContracts {
		matchedPaths[m.Route] = m
	}
	for _, wantPath := range []string{"/api/orders", "/v1/deployments", "/graphql", "/auth/login", "/health"} {
		if _, ok := matchedPaths[wantPath]; !ok {
			t.Errorf("expected route %q to be matched in MatchedContracts; matched=%+v", wantPath, report.MatchedContracts)
		}
	}

	// 3. Query params & response DTO extracted on GET /api/orders.
	ordMatch := matchedPaths["/api/orders"]
	if ordMatch.ResponseType != "OrderDTO" {
		t.Errorf("expected ResponseType=OrderDTO on /api/orders, got %q", ordMatch.ResponseType)
	}
	joinedQP := strings.Join(ordMatch.QueryParams, ",")
	if !strings.Contains(joinedQP, "search") || !strings.Contains(joinedQP, "limit") {
		t.Errorf("expected QueryParams [limit, search] on /api/orders, got %v", ordMatch.QueryParams)
	}

	// 4. Broken call & unused route accounted for.
	if report.BrokenCallCount != 1 {
		t.Errorf("expected 1 broken call (/api/does-not-exist), got %d: %+v", report.BrokenCallCount, report.BrokenCalls)
	}
	if report.UnusedRouteCount != 1 {
		t.Errorf("expected 1 unused route (/api/legacy), got %d: %+v", report.UnusedRouteCount, report.UnusedRoutes)
	}
	if report.HealthGrade == "A" {
		t.Errorf("expected HealthGrade degraded below A due to broken call + method mismatch, got %q", report.HealthGrade)
	}
}

func TestAnalyzeAPIConnectionsDeepAndSubgraph(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	writeTestFiles(t, repo, map[string]string{
		"go.mod": "module example.com/apimapdemo\n\ngo 1.22\n",
		"internal/api/orders_handler.go": `package api

import "net/http"

func RegisterOrderRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/orders", handleGetOrders)
	mux.HandleFunc("GET /api/orders/{id}", handleGetOrderByID)
	mux.HandleFunc("GET /api/orphan", handleOrphan)
}

func handleGetOrders(w http.ResponseWriter, r *http.Request) {
	_ = r.URL.Query().Get("q")
	_ = r.URL.Query().Get("status")
}

func handleGetOrderByID(w http.ResponseWriter, r *http.Request) {}
func handleOrphan(w http.ResponseWriter, r *http.Request) {}
`,
		"web/src/orders.service.ts": `export interface OrderListResponse { items: any[]; }

export class OrdersApiService {
  constructor(private http: any) {}

  fetchOrders() {
    return this.http.get<OrderListResponse>('/api/orders?search=test&status=open');
  }

  deleteOrdersWrongVerb() {
    return this.http.delete('/api/orders');
  }

  callMissing() {
    return this.http.post('/api/missing-endpoint', {});
  }
}
`,
		"web/src/orders.component.ts": `import { OrdersApiService } from './orders.service';

export class OrdersPageComponent {
  constructor(private api: OrdersApiService) {}
  ngOnInit() {
    this.api.fetchOrders();
  }
}
`,
	})

	g, err := BuildGraph(repo)
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}

	apiMap := AnalyzeAPIConnections(g, repo)

	if apiMap.Summary.TotalBackendRoutes != 3 {
		t.Errorf("expected 3 backend routes, got %d", apiMap.Summary.TotalBackendRoutes)
	}
	if apiMap.Summary.MethodMismatchCount != 1 {
		t.Errorf("expected 1 method mismatch, got %d", apiMap.Summary.MethodMismatchCount)
	}
	if apiMap.Summary.BrokenCallCount != 1 {
		t.Errorf("expected 1 broken call, got %d", apiMap.Summary.BrokenCallCount)
	}
	if apiMap.Summary.UnusedRouteCount != 2 {
		// /api/orders/{id} and /api/orphan are unused
		t.Errorf("expected 2 unused routes, got %d", apiMap.Summary.UnusedRouteCount)
	}
	if len(apiMap.Summary.Groups) == 0 {
		t.Errorf("expected grouped API summary to be non-empty")
	}

	var ordersEP *APIEndpointConnection
	var deleteMismatchEP *APIEndpointConnection
	for i := range apiMap.Endpoints {
		ep := &apiMap.Endpoints[i]
		if ep.Method == "GET" && ep.Path == "/api/orders" {
			ordersEP = ep
		}
		if ep.Method == "DELETE" && ep.NormPath == "/api/orders" && ep.Status == "method_mismatch" {
			deleteMismatchEP = ep
		}
	}
	if ordersEP == nil {
		t.Fatalf("expected GET /api/orders endpoint in APIConnectionMap; got %+v", apiMap.Endpoints)
	}
	if ordersEP.BackendFile != "internal/api/orders_handler.go" {
		t.Errorf("expected BackendFile=internal/api/orders_handler.go, got %q", ordersEP.BackendFile)
	}
	if ordersEP.BackendHandler != "handleGetOrders" {
		t.Errorf("expected BackendHandler=handleGetOrders, got %q", ordersEP.BackendHandler)
	}
	backendQPs := strings.Join(ordersEP.BackendQueryParams, ",")
	if !strings.Contains(backendQPs, "q") || !strings.Contains(backendQPs, "status") {
		t.Errorf("expected BackendQueryParams containing q and status, got %v", ordersEP.BackendQueryParams)
	}
	if len(ordersEP.FrontendCallers) != 1 || ordersEP.FrontendCallers[0].ResponseType != "OrderListResponse" {
		t.Fatalf("expected 1 matched caller with ResponseType=OrderListResponse on GET /api/orders, got %+v", ordersEP.FrontendCallers)
	}

	foundQueryMismatch := false
	for _, detail := range ordersEP.MismatchDetails {
		if strings.Contains(detail, "search") && strings.Contains(detail, "q") {
			foundQueryMismatch = true
		}
	}
	if !foundQueryMismatch {
		t.Errorf("expected query parameter mismatch diagnostic (search vs q) in MismatchDetails, got %v", ordersEP.MismatchDetails)
	}

	if deleteMismatchEP == nil {
		t.Fatalf("expected dedicated method_mismatch endpoint for DELETE /api/orders; got %+v", apiMap.Endpoints)
	}
	foundVerbMismatch := false
	for _, detail := range deleteMismatchEP.MismatchDetails {
		if strings.Contains(detail, "DELETE") && strings.Contains(detail, "GET") {
			foundVerbMismatch = true
		}
	}
	if !foundVerbMismatch {
		t.Errorf("expected HTTP verb mismatch diagnostic (DELETE vs GET) in MismatchDetails, got %v", deleteMismatchEP.MismatchDetails)
	}

	// Verify 3-tier API Flow Subgraph: Component -> Service -> API Endpoint --HANDLED_BY--> Backend Handler.
	subNodes := make(map[string]GraphNode, len(apiMap.GraphNodes))
	for _, n := range apiMap.GraphNodes {
		subNodes[n.ID] = n
	}
	hasEdge := func(from, to, rel string) bool {
		for _, e := range apiMap.GraphEdges {
			if e.From == from && e.To == to && e.Relation == rel {
				return true
			}
		}
		return false
	}

	if _, ok := subNodes["web/src/orders.component.ts"]; !ok {
		t.Errorf("expected frontend component node web/src/orders.component.ts in 3-tier subgraph")
	}
	if _, ok := subNodes["web/src/orders.service.ts"]; !ok {
		t.Errorf("expected frontend service node web/src/orders.service.ts in 3-tier subgraph")
	}
	if _, ok := subNodes[ordersEP.ID]; !ok {
		t.Errorf("expected API endpoint node %q in 3-tier subgraph", ordersEP.ID)
	}
	if _, ok := subNodes["internal/api/orders_handler.go"]; !ok {
		t.Errorf("expected backend handler node internal/api/orders_handler.go in 3-tier subgraph")
	}
	if !hasEdge("web/src/orders.component.ts", "web/src/orders.service.ts", "IMPORTS") &&
		!hasEdge("web/src/orders.component.ts", "web/src/orders.service.ts", "INJECTS") &&
		!hasEdge("web/src/orders.component.ts", "web/src/orders.service.ts", "CALLS") {
		t.Errorf("expected component -> service edge in 3-tier subgraph; edges=%+v", apiMap.GraphEdges)
	}
	if !hasEdge("web/src/orders.service.ts", ordersEP.ID, "CALLS") {
		t.Errorf("expected service -> endpoint CALLS edge in 3-tier subgraph; edges=%+v", apiMap.GraphEdges)
	}
	if !hasEdge("web/src/orders.service.ts", deleteMismatchEP.ID, "METHOD_MISMATCH") {
		t.Errorf("expected service -> mismatch endpoint METHOD_MISMATCH edge in 3-tier subgraph; edges=%+v", apiMap.GraphEdges)
	}
	if !hasEdge(ordersEP.ID, "internal/api/orders_handler.go", "HANDLED_BY") {
		t.Errorf("expected endpoint -> backend HANDLED_BY edge in 3-tier subgraph; edges=%+v", apiMap.GraphEdges)
	}
}

func TestBackgroundIntelWorkspaceIDAndBriefUTF8(t *testing.T) {
	// 1. UTF-8 safe truncation & reuse of g.Analytics in GenerateAgentBrief.
	repo := createIntelTestFixture(t)
	g, err := BuildGraph(repo)
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}
	// Inject a German-umlaut architectural finding into g.Analytics to prove reuse AND UTF-8 truncation safety.
	if g.Analytics == nil {
		t.Fatalf("expected g.Analytics to be populated")
	}
	g.Analytics.Findings = append(g.Analytics.Findings, ArchitectureFinding{
		Severity: "warning",
		Category: "coupling",
		Title:    "Übersicht: Übermäßige Abhängigkeiten — Prüfung erforderlich 🚀",
		Detail:   strings.Repeat("Änderungsrisiko für Übergangsmodule — ", 40),
	})

	brief := GenerateAgentBrief(g, nil, repo, 250) // tight budget triggers truncation
	if !utf8.ValidString(brief.BriefMarkdown) {
		t.Errorf("GenerateAgentBrief produced invalid UTF-8 markdown after truncation")
	}
	if !strings.Contains(brief.BriefMarkdown, "gekürzt auf Token-Budget") {
		t.Errorf("expected tight budget brief to be truncated cleanly; len=%d", len(brief.BriefMarkdown))
	}

	// 2. publishCriticalIntelAlerts resolves real WorkspaceID from config.Store instead of "global".
	dataDir := t.TempDir()
	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := store.AddWorkspace("Custom Workspace", repo, "dev", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	eventBus := bus.New(t.TempDir())
	eng := NewEngine(store, eventBus)
	if _, err := eng.Rebuild(repo); err != nil {
		t.Fatalf("eng.Rebuild: %v", err)
	}

	ch, unsub := eventBus.Subscribe(ws.ID)
	defer unsub()

	if _, err := eng.RunBackgroundIntelSweep(repo); err != nil {
		t.Fatalf("RunBackgroundIntelSweep: %v", err)
	}

	gotWorkspaceEvent := false
	deadline := time.After(500 * time.Millisecond)
	for !gotWorkspaceEvent {
		select {
		case ev := <-ch:
			if ev.Type == bus.EventTask && ev.AgentName == "graph-intel" {
				if ev.WorkspaceID != ws.ID {
					t.Fatalf("expected alert WorkspaceID=%q, got %q", ws.ID, ev.WorkspaceID)
				}
				gotWorkspaceEvent = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for graph-intel alert on workspace %q", ws.ID)
		}
	}
}

func TestBuildMultiWorkspaceGraphAndFederatedAPIConnectionsAndImpact(t *testing.T) {
	t.Parallel()

	sharedDir := t.TempDir()
	writeTestFiles(t, sharedDir, map[string]string{
		"package.json": `{"name":"@acme/shared-types","version":"1.0.0","main":"src/index.ts"}`,
		"src/index.ts": `export * from './models';
export * from './currency';
`,
		"src/models.ts": `export interface OrderDTO {
  id: string;
  amountCents: number;
}
`,
		"src/currency.ts": `export function formatCurrency(cents: number): string {
  return (cents / 100).toFixed(2) + ' EUR';
}
`,
	})

	backendDir := t.TempDir()
	writeTestFiles(t, backendDir, map[string]string{
		"go.mod": "module example.com/acme-backend\n\ngo 1.22\n",
		"internal/orders/store.go": `package orders

type Order struct {
	ID string
}

func ListAll() []Order {
	return []Order{{ID: "ord-1"}}
}
`,
		"internal/orders/handler.go": `package orders

import "net/http"

func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/orders", handleListOrders)
	mux.HandleFunc("POST /api/orders", handleCreateOrder)
	mux.HandleFunc("GET /api/unused", handleUnused)
}

func handleListOrders(w http.ResponseWriter, r *http.Request) {
	_ = r.URL.Query().Get("q")
	_ = ListAll()
}

func handleCreateOrder(w http.ResponseWriter, r *http.Request) {}
func handleUnused(w http.ResponseWriter, r *http.Request) {}
`,
	})

	frontendDir := t.TempDir()
	writeTestFiles(t, frontendDir, map[string]string{
		"package.json": `{"name":"@acme/frontend","version":"1.0.0"}`,
		"src/api/orders.service.ts": `import { OrderDTO } from '@acme/shared-types';

export class OrdersService {
  constructor(private http: any) {}

  listOrders() {
    return this.http.get<OrderDTO[]>('/api/orders?search=open');
  }

  deleteOrdersMismatch() {
    return this.http.delete('/api/orders');
  }
}
`,
		"src/pages/orders.component.ts": `import { OrdersService } from '../api/orders.service';

export class OrdersPageComponent {
  constructor(private orders: OrdersService) {}

  load() {
    return this.orders.listOrders();
  }
}
`,
	})

	workspaces := []config.Workspace{
		{ID: "ws-shared", Name: "Shared Types", Path: sharedDir, Tags: []string{"shared"}},
		{ID: "ws-backend", Name: "Orders Backend", Path: backendDir, Tags: []string{"backend"}},
		{ID: "ws-frontend", Name: "Orders Frontend", Path: frontendDir, Tags: []string{"frontend"}},
	}

	fed, err := BuildMultiWorkspaceGraph(workspaces, nil)
	if err != nil {
		t.Fatalf("BuildMultiWorkspaceGraph: %v", err)
	}

	if fed.LayerCount != 3 {
		t.Fatalf("expected 3 layers, got %d", fed.LayerCount)
	}
	if len(fed.WorkspaceIDs) != 3 {
		t.Errorf("expected 3 WorkspaceIDs, got %v", fed.WorkspaceIDs)
	}
	if fed.Unified == nil || fed.Unified.Analytics == nil {
		t.Fatalf("expected Unified graph and Unified.Analytics to be computed")
	}
	if fed.Unified.Analytics.HealthScore <= 0 {
		t.Errorf("expected positive Unified.Analytics.HealthScore, got %d", fed.Unified.Analytics.HealthScore)
	}

	// Verify PageRank was computed on Unified graph.
	maxPR := 0.0
	for _, n := range fed.Unified.Nodes {
		if n.PageRank > maxPR {
			maxPR = n.PageRank
		}
	}
	if maxPR <= 0 {
		t.Errorf("expected non-zero PageRank values on Unified multi-workspace graph")
	}

	// Verify specific cross-layer import resolution targeted src/models.ts (exporter of OrderDTO).
	foundSpecificImport := false
	for _, cl := range fed.CrossLayerLinks {
		if cl.FromLayer == "ws-frontend" && cl.ToLayer == "ws-shared" && cl.Relation == "IMPORTS" &&
			cl.ToNode == "ws-shared::src/models.ts" && cl.Package == "@acme/shared-types" {
			foundSpecificImport = true
			break
		}
	}
	if !foundSpecificImport {
		t.Errorf("expected specific cross-layer IMPORTS link to ws-shared::src/models.ts; got CrossLayerLinks=%+v", fed.CrossLayerLinks)
	}

	// Verify ProjectMatrix has both ws-frontend -> ws-backend (API) and ws-frontend -> ws-shared (IMPORTS).
	foundFEtoBE := false
	foundFEtoShared := false
	for _, pm := range fed.ProjectMatrix {
		if pm.FromLayer == "ws-frontend" && pm.ToLayer == "ws-backend" && pm.APILinkCount > 0 {
			foundFEtoBE = true
		}
		if pm.FromLayer == "ws-frontend" && pm.ToLayer == "ws-shared" && pm.ImportLinkCount > 0 {
			foundFEtoShared = true
		}
	}
	if !foundFEtoBE {
		t.Errorf("expected ProjectMatrix entry ws-frontend -> ws-backend with APILinkCount > 0; matrix=%+v", fed.ProjectMatrix)
	}
	if !foundFEtoShared {
		t.Errorf("expected ProjectMatrix entry ws-frontend -> ws-shared with ImportLinkCount > 0; matrix=%+v", fed.ProjectMatrix)
	}

	// Verify Federated APIConnections.
	if fed.APIConnections == nil {
		t.Fatalf("expected fed.APIConnections to be populated")
	}
	if fed.APIConnections.Summary.CrossRepoConnections == 0 {
		t.Errorf("expected CrossRepoConnections > 0, got %+v", fed.APIConnections.Summary)
	}
	if fed.APIConnections.Summary.MethodMismatchCount != 1 {
		t.Errorf("expected 1 cross-repo method mismatch (DELETE /api/orders), got %+v", fed.APIConnections.Summary)
	}
	if fed.APIConnections.Summary.UnusedRouteCount < 1 {
		t.Errorf("expected at least 1 unused backend route (/api/unused), got %+v", fed.APIConnections.Summary)
	}

	// Verify SimulateFederatedImpact propagates across repositories:
	// Changing backend handler -> backend route -> frontend API service -> frontend page component!
	impact := SimulateFederatedImpact(fed, "ws-backend::internal/orders/handler.go", 4)
	if len(impact.ResolvedSeeds) == 0 {
		t.Fatalf("expected resolved seed for ws-backend::internal/orders/handler.go")
	}
	affectedIDs := make(map[string]bool, len(impact.AffectedNodes))
	for _, a := range impact.AffectedNodes {
		affectedIDs[a.Node.ID] = true
	}
	for _, wantID := range []string{
		"ws-backend::route:GET /api/orders",
		"ws-frontend::src/api/orders.service.ts",
		"ws-frontend::src/pages/orders.component.ts",
	} {
		if !affectedIDs[wantID] {
			t.Errorf("expected SimulateFederatedImpact to reach %q across projects; affected=%v", wantID, affectedIDs)
		}
	}
	if !strings.Contains(impact.Summary, "Cross-Projekt Impact") {
		t.Errorf("expected Cross-Projekt Impact in summary, got %q", impact.Summary)
	}
	for _, cmd := range impact.RecommendedCmds {
		if strings.Contains(cmd, "::") {
			t.Errorf("recommended command must not leak layer namespace '::': %q", cmd)
		}
	}

	// Also test simulating directly by un-namespaced HTTP route ("GET /api/orders").
	routeImpact := SimulateFederatedImpact(fed, "GET /api/orders", 3)
	routeAffected := make(map[string]bool, len(routeImpact.AffectedNodes))
	for _, a := range routeImpact.AffectedNodes {
		routeAffected[a.Node.ID] = true
	}
	if !routeAffected["ws-frontend::src/api/orders.service.ts"] || !routeAffected["ws-frontend::src/pages/orders.component.ts"] {
		t.Errorf("expected route-targeted SimulateFederatedImpact('GET /api/orders') to reach frontend service & component; affected=%v", routeAffected)
	}
}

func TestMultiWorkspaceGraphEdgeCases(t *testing.T) {
	t.Parallel()

	// 1. Empty workspace list returns error.
	if _, err := BuildMultiWorkspaceGraph(nil, nil); err == nil {
		t.Errorf("expected error for empty workspace list")
	}

	// 2. Protected path (.git) is strictly rejected with config.ErrProtectedPath.
	repoA := t.TempDir()
	writeTestFiles(t, repoA, map[string]string{
		"go.mod":  "module example.com/repoa\n\ngo 1.22\n",
		"main.go": "package main\nfunc main() {}\n",
	})
	if _, err := BuildMultiWorkspaceGraph([]config.Workspace{
		{ID: "git-bad", Name: "Bad", Path: filepath.Join(repoA, ".git")},
	}, nil); err != config.ErrProtectedPath {
		t.Errorf("expected config.ErrProtectedPath for .git workspace, got %v", err)
	}

	// 3. Duplicate canonical repo paths are deduplicated into a single layer.
	fedDedup, err := BuildMultiWorkspaceGraph([]config.Workspace{
		{ID: "a1", Name: "Repo A", Path: repoA},
		{ID: "a2", Name: "Repo A Dup", Path: repoA},
	}, nil)
	if err != nil {
		t.Fatalf("BuildMultiWorkspaceGraph dedup: %v", err)
	}
	if fedDedup.LayerCount != 1 {
		t.Errorf("expected duplicate workspace path to be deduplicated to 1 layer, got %d", fedDedup.LayerCount)
	}

	// 4. SimulateFederatedImpact nil/empty/unknown target returns non-nil slices cleanly.
	nilRep := SimulateFederatedImpact(nil, "anything", 0)
	if nilRep.AffectedNodes == nil || nilRep.RecommendedCmds == nil || nilRep.ResolvedSeeds == nil {
		t.Errorf("expected non-nil slices on nil federated impact report: %+v", nilRep)
	}
	missRep := SimulateFederatedImpact(fedDedup, "nonexistent/file.go", 0)
	if len(missRep.ResolvedSeeds) != 0 || missRep.AffectedNodes == nil {
		t.Errorf("expected empty resolved seeds and non-nil slices on unmatched target: %+v", missRep)
	}
}

func TestBuildFederatedGraphSkipsOrchestratorHubLayer(t *testing.T) {
	t.Parallel()

	hostingRoot := t.TempDir()
	backendDir := filepath.Join(hostingRoot, "backend")
	daemonDir := filepath.Join(hostingRoot, "nodedaemon")
	writeTestFiles(t, backendDir, map[string]string{
		"go.mod":  "module example.com/backend\n\ngo 1.22\n",
		"main.go": "package main\nfunc main() {}\n",
	})
	writeTestFiles(t, daemonDir, map[string]string{
		"go.mod":  "module example.com/nodedaemon\n\ngo 1.22\n",
		"main.go": "package main\nfunc main() {}\n",
	})

	ws := config.Workspace{
		ID:   "ws-hub",
		Name: "Acme Platform",
		Path: backendDir,
		Layers: []config.LayerConfig{
			{ID: "steuerer", Name: "Hub Orchestrator (Steuerer)", Role: "orchestrator", Path: hostingRoot},
			{ID: "backend", Name: "Backend", Role: "backend", Path: backendDir},
			{ID: "daemon", Name: "Daemon", Role: "daemon", Path: daemonDir},
		},
	}

	fed, err := BuildFederatedGraph(ws, nil)
	if err != nil {
		t.Fatalf("BuildFederatedGraph: %v", err)
	}
	if fed.LayerCount != 2 {
		t.Fatalf("expected 2 concrete layers (orchestrator hub excluded), got %d", fed.LayerCount)
	}
	for _, lg := range fed.Layers {
		if lg.LayerID == "steuerer" {
			t.Fatalf("orchestrator hub layer must not be indexed into federated graph")
		}
	}
}
