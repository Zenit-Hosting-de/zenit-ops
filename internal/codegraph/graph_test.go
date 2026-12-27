package codegraph

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func createFixtureRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()

	files := map[string]string{
		"go.mod": "module example.com/demo\n\ngo 1.24.0\n",
		"internal/core/store.go": `package core

type Item struct {
	ID   string
	Name string
}

type Store interface {
	List() []Item
}

type MemoryStore struct{}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{}
}

func (m *MemoryStore) List() []Item {
	return nil
}
`,
		"internal/server/http.go": `package server

import (
	"net/http"

	"example.com/demo/internal/core"
)

type Server struct {
	store core.Store
}

func NewServer(s core.Store) *Server {
	return &Server{store: s}
}

func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/items", s.handleListItems)
	mux.HandleFunc("POST /api/items", s.handleCreateItem)
}

func (s *Server) handleListItems(w http.ResponseWriter, r *http.Request) {}
func (s *Server) handleCreateItem(w http.ResponseWriter, r *http.Request) {}
`,
		"frontend/src/app/core/api.service.ts": `import { Injectable } from '@angular/core';

export interface ItemDTO {
  id: string;
  name: string;
}

@Injectable({ providedIn: 'root' })
export class ApiService {
  fetchItems() {
    return fetch('/api/items');
  }
}
`,
		"frontend/src/app/features/items.component.ts": `import { Component } from '@angular/core';
import { ApiService, ItemDTO } from '../core/api.service';

@Component({ selector: 'app-items', template: '' })
export class ItemsComponent {
  items: ItemDTO[] = [];
  constructor(private api: ApiService) {}
}
`,
		"frontend/src/app/app.routes.ts": `export const routes = [
  { path: 'items', loadComponent: () => import('./features/items.component') },
];
`,
		"migrations/001_items.sql": `CREATE TABLE items (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL
);
`,
		"migrations/002_audit.sql": `CREATE TABLE audit_logs (
  id TEXT PRIMARY KEY,
  item_id TEXT REFERENCES items(id)
);
`,
		"docs/architecture.md": `# Demo Architecture

## Overview
HTTP endpoints live in [HTTP Server](../internal/server/http.go).
Frontend calls are handled by ` + "`api.service.ts`" + `.
`,
		// Protected files that MUST never be indexed or modified
		".env":          "SECRET_TOKEN=keep-intact\n",
		".access_token": "do-not-touch-token\n",
		// Noise files that MUST be skipped
		"node_modules/leftpad/index.js": "export const pad = () => {};\n",
		"package-lock.json":             `{"name": "demo", "lockfileVersion": 3}` + "\n",
	}

	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	return root
}

func TestBuildGraphAndArtifacts(t *testing.T) {
	root := createFixtureRepo(t)

	// Before building, RenderPromptGraphBlock must return "" with zero latency penalty.
	if block := RenderPromptGraphBlock(root, "items", 1500); block != "" {
		t.Fatalf("expected empty prompt block for unindexed repo, got %q", block)
	}

	g, err := BuildGraph(root)
	if err != nil {
		t.Fatalf("BuildGraph failed: %v", err)
	}

	if g.FileCount < 8 {
		t.Fatalf("expected at least 8 indexed files, got %d", g.FileCount)
	}
	if g.NodeCount == 0 || g.EdgeCount == 0 {
		t.Fatalf("expected non-empty graph, got nodes=%d edges=%d", g.NodeCount, g.EdgeCount)
	}
	if len(g.GodNodes) == 0 {
		t.Fatalf("expected non-empty GodNodes")
	}
	if len(g.Subsystems) < 3 {
		t.Fatalf("expected at least 3 subsystems, got %d", len(g.Subsystems))
	}
	if g.EstimatedTokenSavings == "" {
		t.Fatalf("expected EstimatedTokenSavings to be populated")
	}

	nodeByID := make(map[string]GraphNode, len(g.Nodes))
	for _, n := range g.Nodes {
		nodeByID[n.ID] = n
		if config.IsProtectedPath(n.ID) || config.IsProtectedPath(n.File) {
			t.Fatalf("protected path leaked into graph: %+v", n)
		}
		if strings.Contains(n.ID, "node_modules") || strings.Contains(n.ID, "package-lock.json") {
			t.Fatalf("ignored noise file leaked into graph: %+v", n)
		}
	}

	// Verify Go AST extraction
	storeNode, ok := nodeByID["internal/core/store.go"]
	if !ok {
		t.Fatalf("missing Go file node internal/core/store.go")
	}
	assertContains(t, storeNode.Symbols, "Store")
	assertContains(t, storeNode.Symbols, "NewMemoryStore")
	assertContains(t, storeNode.Symbols, "MemoryStore.List")

	// Verify TS extraction
	apiNode, ok := nodeByID["frontend/src/app/core/api.service.ts"]
	if !ok {
		t.Fatalf("missing TS file node frontend/src/app/core/api.service.ts")
	}
	assertContains(t, apiNode.Symbols, "ApiService")
	assertContains(t, apiNode.Symbols, "ItemDTO")

	// Verify Route extraction
	if _, ok := nodeByID["route:GET /api/items"]; !ok {
		t.Fatalf("missing Go HTTP route node route:GET /api/items")
	}

	// Verify extracted edges
	assertHasEdge(t, g.Edges, "internal/server/http.go", "pkg:internal/core", "IMPORTS", "EXTRACTED")
	assertHasEdge(t, g.Edges, "pkg:internal/core", "internal/core/store.go", "DEFINES", "EXTRACTED")
	assertHasEdge(t, g.Edges, "internal/server/http.go", "route:GET /api/items", "ROUTES_TO", "EXTRACTED")
	assertHasEdge(t, g.Edges, "frontend/src/app/features/items.component.ts", "frontend/src/app/core/api.service.ts", "IMPORTS", "EXTRACTED")
	assertHasEdge(t, g.Edges, "frontend/src/app/core/api.service.ts", "route:GET /api/items", "CALLS", "INFERRED")
	assertHasEdge(t, g.Edges, "docs/architecture.md", "internal/server/http.go", "DOCUMENTS", "EXTRACTED")
	assertHasEdge(t, g.Edges, "docs/architecture.md", "frontend/src/app/core/api.service.ts", "DOCUMENTS", "INFERRED")
	assertHasEdge(t, g.Edges, "migrations/002_audit.sql", "migrations/001_items.sql", "REFERENCES", "EXTRACTED")

	// Verify WriteArtifacts & LoadOrBuild
	graphPath, reportPath, err := WriteArtifacts(root, g)
	if err != nil {
		t.Fatalf("WriteArtifacts failed: %v", err)
	}
	rawJSON, err := os.ReadFile(graphPath)
	if err != nil {
		t.Fatalf("read graph.json: %v", err)
	}
	if !strings.Contains(string(rawJSON), `"estimatedTokenSavings"`) || !strings.Contains(string(rawJSON), `"godNodes"`) {
		t.Fatalf("graph.json missing expected camelCase JSON keys")
	}
	rawReport, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read GRAPH_REPORT.md: %v", err)
	}
	if !strings.Contains(string(rawReport), "God Nodes") || !strings.Contains(string(rawReport), "Subsysteme") {
		t.Fatalf("GRAPH_REPORT.md missing expected sections")
	}

	loaded, err := LoadOrBuild(root)
	if err != nil {
		t.Fatalf("LoadOrBuild failed: %v", err)
	}
	if loaded.NodeCount != g.NodeCount || loaded.EdgeCount != g.EdgeCount {
		t.Fatalf("loaded graph mismatch: got nodes=%d edges=%d, want nodes=%d edges=%d",
			loaded.NodeCount, loaded.EdgeCount, g.NodeCount, g.EdgeCount)
	}

	// Verify Query
	qr := Query(loaded, "ApiService", 10)
	if len(qr.MatchedNodes) == 0 {
		t.Fatalf("Query('ApiService') returned no matched nodes")
	}
	if qr.MatchedNodes[0].ID != "frontend/src/app/core/api.service.ts" {
		t.Fatalf("expected top match to be api.service.ts, got %s", qr.MatchedNodes[0].ID)
	}
	if len(qr.RelatedEdges) == 0 {
		t.Fatalf("expected 1-hop related edges for ApiService query")
	}
	if !strings.Contains(qr.ContextSnippet, "api.service.ts") {
		t.Fatalf("expected ContextSnippet to reference api.service.ts, got %q", qr.ContextSnippet)
	}

	// Verify TracePath (Go directed path + cross-stack frontend->backend path)
	goPath := TracePath(loaded, "internal/server/http.go", "internal/core/store.go")
	if !goPath.Found || goPath.Hops < 1 || goPath.Hops > 2 || len(goPath.Nodes) != goPath.Hops+1 || len(goPath.Edges) != goPath.Hops {
		t.Fatalf("unexpected Go TracePath result: %+v", goPath)
	}

	crossPath := TracePath(loaded, "items.component.ts", "store.go")
	if !crossPath.Found || crossPath.Hops < 3 {
		t.Fatalf("expected cross-stack path from items.component.ts to store.go, got: %+v", crossPath)
	}

	// Verify Explain
	exp, found := Explain(loaded, "api.service.ts")
	if !found {
		t.Fatalf("Explain('api.service.ts') returned not found")
	}
	if len(exp.Incoming) == 0 || len(exp.Outgoing) == 0 || len(exp.Neighbors) == 0 {
		t.Fatalf("expected incoming, outgoing, and neighbors for api.service.ts, got %+v", exp)
	}

	// Verify RenderPromptGraphBlock respects maxChars bound
	block := RenderPromptGraphBlock(root, "ApiService", 600)
	if block == "" {
		t.Fatalf("expected non-empty prompt block after WriteArtifacts")
	}
	if len(block) > 600 {
		t.Fatalf("expected prompt block len <= 600, got %d", len(block))
	}
}

func TestAuditAndOptimizeRepo(t *testing.T) {
	root := createFixtureRepo(t)

	// Simulate an existing git repository with an existing custom post-commit hook
	hooksDir := filepath.Join(root, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatalf("mkdir .git/hooks: %v", err)
	}
	existingHook := "#!/bin/sh\necho custom-existing-hook\n"
	postCommitPath := filepath.Join(hooksDir, "post-commit")
	if err := os.WriteFile(postCommitPath, []byte(existingHook), 0o755); err != nil {
		t.Fatalf("write existing post-commit: %v", err)
	}

	// Pre-create .agent/HANDOFF.md with custom content to ensure OptimizeRepo never overwrites it
	existingHandoff := "# Custom Handoff\nKeep this intact!\n"
	handoffPath := filepath.Join(root, ".agent", "HANDOFF.md")
	if err := os.MkdirAll(filepath.Dir(handoffPath), 0o755); err != nil {
		t.Fatalf("mkdir .agent: %v", err)
	}
	if err := os.WriteFile(handoffPath, []byte(existingHandoff), 0o644); err != nil {
		t.Fatalf("write existing HANDOFF.md: %v", err)
	}

	// Record original protected file contents
	origEnv, err := os.ReadFile(filepath.Join(root, ".env"))
	if err != nil {
		t.Fatalf("read .env: %v", err)
	}
	origToken, err := os.ReadFile(filepath.Join(root, ".access_token"))
	if err != nil {
		t.Fatalf("read .access_token: %v", err)
	}

	// Initial audit should score 20 (only HANDOFF.md exists)
	before := AuditRepo("ws-demo", "backend", root)
	if before.Score != 20 || before.Grade != "D" {
		t.Fatalf("expected initial score=20 grade=D, got score=%d grade=%s", before.Score, before.Grade)
	}
	if before.GraphExists {
		t.Fatalf("expected GraphExists=false before optimization")
	}
	if len(before.Checks) != 6 {
		t.Fatalf("expected 6 readiness checks, got %d", len(before.Checks))
	}
	if len(before.Recommendations) < 4 {
		t.Fatalf("expected concrete recommendations for failed checks, got %v", before.Recommendations)
	}

	// Run 1-Click OptimizeRepo with git hook installation
	opt, err := OptimizeRepo("ws-demo", "backend", root, OptimizeOptions{
		InstallGitHook: true,
		RebuildGraph:   true,
	})
	if err != nil {
		t.Fatalf("OptimizeRepo failed: %v", err)
	}

	if opt.Audit.Score != 100 || opt.Audit.Grade != "A" {
		t.Fatalf("expected optimized score=100 grade=A, got score=%d grade=%s checks=%+v",
			opt.Audit.Score, opt.Audit.Grade, opt.Audit.Checks)
	}
	if !opt.Audit.GraphExists {
		t.Fatalf("expected GraphExists=true after OptimizeRepo")
	}
	if opt.Graph == nil || opt.Graph.NodeCount == 0 {
		t.Fatalf("expected populated Graph in RepoOptimizeResult")
	}
	if !strings.Contains(opt.Message, "100/100") {
		t.Fatalf("expected German summary message with 100/100, got %q", opt.Message)
	}

	// Existing HANDOFF.md must be preserved and reported in Skipped
	assertContains(t, opt.Skipped, ".agent/HANDOFF.md")
	gotHandoff, err := os.ReadFile(handoffPath)
	if err != nil || string(gotHandoff) != existingHandoff {
		t.Fatalf("existing HANDOFF.md was modified! got %q", string(gotHandoff))
	}

	// Existing post-commit hook must be preserved AND updated with zenit-ops marker
	assertContains(t, opt.Updated, ".git/hooks/post-commit")
	gotHook, err := os.ReadFile(postCommitPath)
	if err != nil {
		t.Fatalf("read post-commit: %v", err)
	}
	if !strings.Contains(string(gotHook), "echo custom-existing-hook") || !strings.Contains(string(gotHook), "zenit-ops") {
		t.Fatalf("post-commit hook did not preserve existing content or add zenit-ops marker: %q", string(gotHook))
	}

	// Strictly verify protected files (.env and .access_token) were NEVER touched
	afterEnv, err := os.ReadFile(filepath.Join(root, ".env"))
	if err != nil || string(afterEnv) != string(origEnv) {
		t.Fatalf(".env was modified!")
	}
	afterToken, err := os.ReadFile(filepath.Join(root, ".access_token"))
	if err != nil || string(afterToken) != string(origToken) {
		t.Fatalf(".access_token was modified!")
	}
	for _, list := range [][]string{opt.Created, opt.Updated} {
		for _, p := range list {
			if p != ".git/hooks/post-commit" && config.IsProtectedPath(p) {
				t.Fatalf("protected path reported as created/updated: %s", p)
			}
		}
	}

	// Second idempotent run (RebuildGraph=false) should not create or update anything
	second, err := OptimizeRepo("ws-demo", "backend", root, OptimizeOptions{
		InstallGitHook: true,
		RebuildGraph:   false,
	})
	if err != nil {
		t.Fatalf("second OptimizeRepo failed: %v", err)
	}
	if len(second.Created) != 0 || len(second.Updated) != 0 {
		t.Fatalf("expected second OptimizeRepo to be idempotent, created=%v updated=%v", second.Created, second.Updated)
	}
	if second.Audit.Score != 100 {
		t.Fatalf("expected score=100 on second run, got %d", second.Audit.Score)
	}

	// Verify JSON contract serialization matches frontend/src/app/core/models.ts
	rawOpt, err := json.Marshal(opt)
	if err != nil {
		t.Fatalf("marshal RepoOptimizeResult: %v", err)
	}
	s := string(rawOpt)
	for _, key := range []string{
		`"repoPath"`, `"created"`, `"updated"`, `"skipped"`, `"audit"`, `"message"`,
		`"workspaceId"`, `"score"`, `"grade"`, `"checks"`, `"graphifyInstalled"`,
		`"graphExists"`, `"recommendations"`,
	} {
		if !strings.Contains(s, key) {
			t.Fatalf("expected JSON key %s in RepoOptimizeResult", key)
		}
	}
}

func assertContains(t *testing.T, list []string, want string) {
	t.Helper()
	for _, item := range list {
		if item == want {
			return
		}
	}
	t.Fatalf("expected %q in %v", want, list)
}

func assertHasEdge(t *testing.T, edges []GraphEdge, from, to, rel, conf string) {
	t.Helper()
	for _, e := range edges {
		if e.From == from && e.To == to && e.Relation == rel && e.Confidence == conf {
			return
		}
	}
	t.Fatalf("expected edge %s --%s (%s)--> %s not found in %+v", from, rel, conf, to, edges)
}

func TestMultiLanguageAndIgnoreSupport(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		".agentignore": "generated/\n*.gen.py\n",
		"pyapp/models.py": `class User:
    pass

def load_user(uid):
    return User()
`,
		"pyapp/main.py": `from .models import load_user

@app.get("/api/users")
def list_users():
    return load_user(1)
`,
		"generated/skip_me.py":  "def should_not_appear():\n    pass\n",
		"pyapp/noise.gen.py":    "def also_ignored():\n    pass\n",
		"rustsvc/src/lib.rs":    "pub mod engine;\npub fn boot() {}\n",
		"rustsvc/src/engine.rs": "pub struct Engine;\npub fn run() {}\n",
		"specs/openapi.yaml": `openapi: 3.0.3
info:
  title: Demo API
paths:
  /api/health:
    get:
      summary: Health
components:
  schemas:
    HealthStatus:
      type: object
`,
	}

	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	g, err := BuildGraph(root)
	if err != nil {
		t.Fatalf("BuildGraph failed: %v", err)
	}

	nodeByID := make(map[string]GraphNode, len(g.Nodes))
	for _, n := range g.Nodes {
		nodeByID[n.ID] = n
		if strings.Contains(n.ID, "skip_me.py") || strings.Contains(n.ID, "noise.gen.py") {
			t.Fatalf(".agentignore file was not respected: %s", n.ID)
		}
	}

	assertHasEdge(t, g.Edges, "pyapp/main.py", "pyapp/models.py", "IMPORTS", "EXTRACTED")
	assertHasEdge(t, g.Edges, "pyapp/main.py", "route:GET /api/users", "ROUTES_TO", "EXTRACTED")
	assertHasEdge(t, g.Edges, "rustsvc/src/lib.rs", "rustsvc/src/engine.rs", "IMPORTS", "EXTRACTED")
	assertHasEdge(t, g.Edges, "specs/openapi.yaml", "route:GET /api/health", "ROUTES_TO", "EXTRACTED")

	specNode, ok := nodeByID["specs/openapi.yaml"]
	if !ok || specNode.Kind != "schema" {
		t.Fatalf("expected specs/openapi.yaml to be indexed as schema node, got %+v", specNode)
	}
	assertContains(t, specNode.Symbols, "HealthStatus")
}

func TestBuildGraphOnZenitOpsRepo(t *testing.T) {
	// Smoke test read-only graph build on the actual Zenit Ops repository.
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	g, err := BuildGraph(repoRoot)
	if err != nil {
		t.Fatalf("BuildGraph on zenit-ops failed: %v", err)
	}
	if g.FileCount < 20 || g.NodeCount < 30 || g.EdgeCount < 30 {
		t.Fatalf("expected rich graph for zenit-ops, got files=%d nodes=%d edges=%d",
			g.FileCount, g.NodeCount, g.EdgeCount)
	}
	if len(g.GodNodes) == 0 || len(g.Subsystems) < 5 {
		t.Fatalf("expected GodNodes and >=5 Subsystems for zenit-ops, got god=%d sub=%d",
			len(g.GodNodes), len(g.Subsystems))
	}
	for _, n := range g.Nodes {
		if config.IsProtectedPath(n.ID) || config.IsProtectedPath(n.File) {
			t.Fatalf("protected path indexed in zenit-ops: %s", n.ID)
		}
	}
}

func TestBuildGraphV2_IncrementalCacheCallGraphAndAnalytics(t *testing.T) {
	root := t.TempDir()

	files := map[string]string{
		"go.mod": "module example.com/zenitv2\n\ngo 1.24.0\n",
		"internal/store/repo.go": `package store

type User struct {
	ID   string
	Name string
}

type Repository struct {
	users []User
}

func NewRepository() *Repository {
	return &Repository{}
}

func (r *Repository) FindUser(id string) User {
	for _, u := range r.users {
		if u.ID == id {
			return u
		}
	}
	return User{}
}
`,
		"internal/store/repo_test.go": `package store

import "testing"

func TestRepositoryFindUser(t *testing.T) {
	r := NewRepository()
	_ = r.FindUser("u1")
}
`,
		"internal/api/handler.go": `package api

import (
	"net/http"

	"example.com/zenitv2/internal/store"
)

type UserHandler struct {
	repo *store.Repository
}

func NewUserHandler() *UserHandler {
	return &UserHandler{repo: store.NewRepository()}
}

func (h *UserHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/users", h.listUsers)
}

func (h *UserHandler) listUsers(w http.ResponseWriter, r *http.Request) {
	var u store.User
	_ = u
}
`,
		"frontend/src/app/core/user.service.ts": `import { Injectable } from '@angular/core';

export interface UserDTO {
  id: string;
  name: string;
}

@Injectable({ providedIn: 'root' })
export class UserService {
  listUsers() {
    return fetch('/api/users');
  }
}
`,
		"frontend/src/app/features/users.component.ts": `import { Component, inject } from '@angular/core';
import { UserService, UserDTO } from '../core/user.service';

@Component({ selector: 'app-users', template: '' })
export class UsersComponent {
  private readonly userService = inject(UserService);
  users: UserDTO[] = [];

  load() {
    return this.userService.listUsers();
  }
}
`,
		"frontend/src/app/features/users.component.spec.ts": `import { UsersComponent } from './users.component';

describe('UsersComponent', () => {
  it('creates', () => {
    const c = new UsersComponent();
    expect(c).toBeTruthy();
  });
});
`,
	}

	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	// 1st build: cold parse -> deep call/test/inject edges, PageRank, and Architecture Analytics.
	g1, err := BuildGraph(root)
	if err != nil {
		t.Fatalf("1st BuildGraph failed: %v", err)
	}

	if g1.BuildStats == nil {
		t.Fatalf("expected non-nil BuildStats on 1st build")
	}
	if g1.BuildStats.EngineVersion != "v2.0" {
		t.Fatalf("expected EngineVersion=v2.0, got %q", g1.BuildStats.EngineVersion)
	}
	if g1.BuildStats.WorkersUsed < 2 {
		t.Fatalf("expected WorkersUsed >= 2, got %d", g1.BuildStats.WorkersUsed)
	}

	if g1.Analytics == nil {
		t.Fatalf("expected non-nil Analytics on 1st build")
	}
	if g1.Analytics.HealthScore <= 0 || g1.Analytics.HealthGrade == "" {
		t.Fatalf("expected valid Analytics health score/grade, got score=%d grade=%q",
			g1.Analytics.HealthScore, g1.Analytics.HealthGrade)
	}
	if g1.Analytics.TestCoverageHint <= 0 {
		t.Fatalf("expected positive TestCoverageHint, got %.1f", g1.Analytics.TestCoverageHint)
	}

	// Verify v2 semantic edges: CALLS, TESTS, INJECTS, USES_TYPE.
	assertHasEdge(t, g1.Edges, "internal/api/handler.go", "internal/store/repo.go", "CALLS", "EXTRACTED")
	assertHasEdge(t, g1.Edges, "internal/api/handler.go", "internal/store/repo.go", "USES_TYPE", "INFERRED")
	assertHasEdge(t, g1.Edges, "internal/store/repo_test.go", "internal/store/repo.go", "TESTS", "EXTRACTED")
	assertHasEdge(t, g1.Edges, "frontend/src/app/features/users.component.ts", "frontend/src/app/core/user.service.ts", "INJECTS", "EXTRACTED")
	assertHasEdge(t, g1.Edges, "frontend/src/app/features/users.component.spec.ts", "frontend/src/app/features/users.component.ts", "TESTS", "EXTRACTED")

	// Verify PageRank > 0 and v2 node metadata (ByteSize, SymbolDefs).
	hasPositivePR := false
	for _, n := range g1.Nodes {
		if n.PageRank > 0 {
			hasPositivePR = true
		}
		if n.ID == "internal/store/repo.go" {
			if n.ByteSize <= 0 || len(n.SymbolDefs) == 0 || n.Complexity <= 0 {
				t.Fatalf("expected v2 node metadata on repo.go, got byteSize=%d symbolDefs=%d complexity=%d",
					n.ByteSize, len(n.SymbolDefs), n.Complexity)
			}
		}
	}
	if !hasPositivePR {
		t.Fatalf("expected PageRank > 0 on built graph nodes")
	}

	// Verify GRAPH_REPORT.md v2 and RenderPromptGraphBlock v2.
	_, reportPath, err := WriteArtifacts(root, g1)
	if err != nil {
		t.Fatalf("WriteArtifacts failed: %v", err)
	}
	rawReport, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read GRAPH_REPORT.md: %v", err)
	}
	reportStr := string(rawReport)
	for _, want := range []string{"Engine v2 Metriken", "Architektur-Note", "God Nodes", "Subsysteme"} {
		if !strings.Contains(reportStr, want) {
			t.Fatalf("GRAPH_REPORT.md missing expected v2 section %q", want)
		}
	}

	promptBlock := RenderPromptGraphBlock(root, "UserService", 1200)
	if promptBlock == "" || len(promptBlock) > 1200 {
		t.Fatalf("unexpected RenderPromptGraphBlock len=%d", len(promptBlock))
	}
	if !strings.Contains(promptBlock, "Architektur-Note") || !strings.Contains(promptBlock, "user.service.ts") {
		t.Fatalf("expected RenderPromptGraphBlock to include Architektur-Note and user.service.ts, got:\n%s", promptBlock)
	}

	// 2nd build: incremental cache should achieve >= 80% cache hit rate (100% with unchanged files).
	g2, err := BuildGraph(root)
	if err != nil {
		t.Fatalf("2nd BuildGraph failed: %v", err)
	}
	if g2.BuildStats == nil {
		t.Fatalf("expected non-nil BuildStats on 2nd build")
	}
	if !g2.BuildStats.Incremental {
		t.Fatalf("expected 2nd build to be Incremental=true, got %+v", g2.BuildStats)
	}
	if g2.BuildStats.CacheHitRate < 80 {
		t.Fatalf("expected 2nd build CacheHitRate >= 80, got %d (%+v)", g2.BuildStats.CacheHitRate, g2.BuildStats)
	}
	if g2.NodeCount != g1.NodeCount || g2.EdgeCount != g1.EdgeCount {
		t.Fatalf("2nd incremental build mismatch: got nodes=%d edges=%d, want nodes=%d edges=%d",
			g2.NodeCount, g2.EdgeCount, g1.NodeCount, g1.EdgeCount)
	}
}

func TestQueryClampsMaxNodes(t *testing.T) {
	root := createFixtureRepo(t)
	g, err := BuildGraph(root)
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}
	res := Query(g, "Item", math.MaxInt)
	if len(res.MatchedNodes) == 0 {
		t.Fatalf("expected non-empty matches for Query with MaxInt")
	}
}
