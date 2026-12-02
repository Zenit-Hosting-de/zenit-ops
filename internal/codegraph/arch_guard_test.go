package codegraph

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestDefaultArchRules_TailoredToRepoStructure(t *testing.T) {
	t.Run("minimal graph returns base 3 rules", func(t *testing.T) {
		g := &CodeGraphSummary{
			Nodes: []GraphNode{
				{ID: "cmd/app/main.go", Kind: "file", File: "cmd/app/main.go", Subsystem: "cmd/app"},
			},
		}
		rules := DefaultArchRules(g)
		if len(rules) != 3 {
			t.Fatalf("expected 3 base rules, got %d", len(rules))
		}
		ids := map[string]ArchRule{}
		for _, r := range rules {
			ids[r.ID] = r
		}
		if r, ok := ids["no-circular-deps"]; !ok || r.Kind != "max_cycles" || r.Threshold != 0 || r.Severity != "critical" || !r.Enabled {
			t.Fatalf("unexpected no-circular-deps rule: %+v", r)
		}
		if r, ok := ids["max-file-fan-out"]; !ok || r.Kind != "max_fan_out" || r.Threshold != 35 || r.Severity != "warning" || !r.Enabled {
			t.Fatalf("unexpected max-file-fan-out rule: %+v", r)
		}
		if r, ok := ids["max-file-complexity"]; !ok || r.Kind != "max_complexity" || r.Threshold != 80 || r.Severity != "warning" || !r.Enabled {
			t.Fatalf("unexpected max-file-complexity rule: %+v", r)
		}
	})

	t.Run("go layering and angular feature rules added conditionally", func(t *testing.T) {
		g := &CodeGraphSummary{
			Nodes: []GraphNode{
				{ID: "internal/server/http.go", Kind: "file", File: "internal/server/http.go", Subsystem: "internal/server"},
				{ID: "internal/config/config.go", Kind: "file", File: "internal/config/config.go", Subsystem: "internal/config"},
				{ID: "frontend/src/app/core/api.service.ts", Kind: "file", File: "frontend/src/app/core/api.service.ts", Subsystem: "frontend/core"},
				{ID: "frontend/src/app/features/graph/graph.component.ts", Kind: "file", File: "frontend/src/app/features/graph/graph.component.ts", Subsystem: "frontend/features"},
			},
		}
		rules := DefaultArchRules(g)
		if len(rules) != 5 {
			t.Fatalf("expected 5 tailored rules, got %d", len(rules))
		}

		byID := map[string]ArchRule{}
		for _, r := range rules {
			byID[r.ID] = r
		}

		goRule, ok := byID["no-domain-to-server"]
		if !ok {
			t.Fatalf("expected no-domain-to-server rule")
		}
		if goRule.Kind != "forbid_edge" || goRule.FromPattern != "internal/config/**" || goRule.ToPattern != "internal/server/**" || goRule.Severity != "critical" {
			t.Fatalf("unexpected no-domain-to-server rule: %+v", goRule)
		}

		ngRule, ok := byID["no-core-to-features"]
		if !ok {
			t.Fatalf("expected no-core-to-features rule")
		}
		if ngRule.Kind != "forbid_edge" || ngRule.FromPattern != "frontend/src/app/core/**" || ngRule.ToPattern != "frontend/src/app/features/**" || ngRule.Severity != "warning" {
			t.Fatalf("unexpected no-core-to-features rule: %+v", ngRule)
		}
	})

	t.Run("internal/memory also enables go clean layering rule", func(t *testing.T) {
		g := &CodeGraphSummary{
			Nodes: []GraphNode{
				{ID: "internal/server/http.go", Kind: "file", File: "internal/server/http.go"},
				{ID: "internal/memory/store.go", Kind: "file", File: "internal/memory/store.go"},
			},
		}
		rules := DefaultArchRules(g)
		if len(rules) != 4 {
			t.Fatalf("expected 4 rules, got %d", len(rules))
		}
		found := false
		for _, r := range rules {
			if r.ID == "no-domain-to-server" {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected no-domain-to-server rule when internal/server and internal/memory exist")
		}
	})
}

func TestLoadAndSaveArchRules_RoundTripAndProtection(t *testing.T) {
	tmpDir := t.TempDir()
	g := &CodeGraphSummary{
		Nodes: []GraphNode{
			{ID: "internal/server/http.go", Kind: "file", File: "internal/server/http.go"},
			{ID: "internal/config/config.go", Kind: "file", File: "internal/config/config.go"},
		},
	}

	// 1. Fallback to smart defaults when no .agent/arch-rules.json exists
	loaded, source, cfgPath := LoadArchRules(tmpDir, g)
	if source != "smart_defaults" {
		t.Fatalf("expected source=smart_defaults, got %q", source)
	}
	expectedPath := filepath.Join(tmpDir, ".agent", "arch-rules.json")
	if cfgPath != expectedPath {
		t.Fatalf("expected configPath=%q, got %q", expectedPath, cfgPath)
	}
	if len(loaded) != 4 {
		t.Fatalf("expected 4 smart default rules, got %d", len(loaded))
	}

	// 2. Round-trip save & load
	customRules := []ArchRule{
		{
			ID:          "custom-no-cycles",
			Name:        "Keine Zyklen",
			Description: "Strenge Zyklusfreiheit",
			Kind:        "max_cycles",
			Severity:    "critical",
			Threshold:   0,
			Enabled:     true,
		},
		{
			ID:          "custom-layer-guard",
			Name:        "Layer-Schutz",
			Kind:        "forbid_edge",
			Severity:    "warning",
			FromPattern: "internal/domain/**",
			ToPattern:   "internal/transport/**",
			Relations:   []string{"IMPORTS", "CALLS"},
			Enabled:     true,
		},
	}

	savedPath, err := SaveArchRules(tmpDir, customRules)
	if err != nil {
		t.Fatalf("SaveArchRules failed: %v", err)
	}
	if savedPath != expectedPath {
		t.Fatalf("expected savedPath=%q, got %q", expectedPath, savedPath)
	}
	if _, err := os.Stat(savedPath); err != nil {
		t.Fatalf("expected rules file to exist on disk: %v", err)
	}

	reloaded, source2, cfgPath2 := LoadArchRules(tmpDir, g)
	if source2 != "project_file" {
		t.Fatalf("expected source=project_file, got %q", source2)
	}
	if cfgPath2 != expectedPath {
		t.Fatalf("expected configPath=%q, got %q", expectedPath, cfgPath2)
	}
	if len(reloaded) != len(customRules) {
		t.Fatalf("expected %d reloaded rules, got %d", len(customRules), len(reloaded))
	}
	if reloaded[0].ID != "custom-no-cycles" || reloaded[1].FromPattern != "internal/domain/**" {
		t.Fatalf("reloaded rules mismatch: %+v", reloaded)
	}

	// 3. Invalid JSON falls back gracefully to smart_defaults
	if err := os.WriteFile(expectedPath, []byte("{not-valid-json"), 0o644); err != nil {
		t.Fatalf("write invalid json: %v", err)
	}
	_, source3, _ := LoadArchRules(tmpDir, g)
	if source3 != "smart_defaults" {
		t.Fatalf("expected fallback to smart_defaults on corrupt JSON, got %q", source3)
	}

	// 4. Rejects protected .git/, .env, and .access_token paths
	protectedPaths := []string{
		filepath.Join(tmpDir, ".git"),
		filepath.Join(tmpDir, ".git", "hooks"),
		".git",
		filepath.Join(tmpDir, ".env"),
		filepath.Join(tmpDir, ".access_token"),
	}
	for _, p := range protectedPaths {
		if _, err := SaveArchRules(p, customRules); !errors.Is(err, config.ErrProtectedPath) {
			t.Fatalf("expected ErrProtectedPath for %q, got %v", p, err)
		}
		_, src, _ := LoadArchRules(p, g)
		if src != "smart_defaults" {
			t.Fatalf("expected LoadArchRules to avoid protected path %q and return smart_defaults, got %q", p, src)
		}
	}

	// 5. Validation rejects malformed rules
	invalidCases := []struct {
		name string
		rule ArchRule
	}{
		{"empty ID", ArchRule{Name: "Test", Kind: "max_cycles", Severity: "critical"}},
		{"empty Name", ArchRule{ID: "r1", Kind: "max_cycles", Severity: "critical"}},
		{"invalid Kind", ArchRule{ID: "r1", Name: "Test", Kind: "unknown_kind", Severity: "critical"}},
		{"invalid Severity", ArchRule{ID: "r1", Name: "Test", Kind: "max_cycles", Severity: "blocker"}},
	}
	for _, tc := range invalidCases {
		if _, err := SaveArchRules(tmpDir, []ArchRule{tc.rule}); err == nil {
			t.Fatalf("expected validation error for case %q, got nil", tc.name)
		}
	}
}

func TestEvaluateArchRules_AllFiveRuleKinds(t *testing.T) {
	t.Run("forbid_edge with ** globs and relation filter", func(t *testing.T) {
		g := &CodeGraphSummary{
			Nodes: []GraphNode{
				{ID: "internal/config/settings.go", Kind: "file", File: "internal/config/settings.go", Subsystem: "internal/config"},
				{ID: "internal/config/sub/loader.go", Kind: "file", File: "internal/config/sub/loader.go", Subsystem: "internal/config"},
				{ID: "internal/server/handlers.go", Kind: "file", File: "internal/server/handlers.go", Subsystem: "internal/server"},
				{ID: "internal/config_extra/other.go", Kind: "file", File: "internal/config_extra/other.go", Subsystem: "internal/config_extra"},
			},
			Edges: []GraphEdge{
				{From: "internal/config/settings.go", To: "internal/server/handlers.go", Relation: "IMPORTS"},
				{From: "internal/config/sub/loader.go", To: "internal/server/handlers.go", Relation: "CALLS"},
				// Non-structural edge must be ignored when Relations is empty
				{From: "internal/config/settings.go", To: "internal/server/handlers.go", Relation: "CO_CHANGES_WITH"},
				// Prefix boundary must NOT match internal/config_extra
				{From: "internal/config_extra/other.go", To: "internal/server/handlers.go", Relation: "IMPORTS"},
			},
		}

		rules := []ArchRule{
			{
				ID:          "no-config-to-server",
				Name:        "Domain-Grenze",
				Kind:        "forbid_edge",
				Severity:    "critical",
				FromPattern: "internal/config/**",
				ToPattern:   "internal/server/**",
				Enabled:     true,
			},
			{
				ID:          "imports-only-rule",
				Name:        "Nur Imports prüfen",
				Kind:        "forbid_edge",
				Severity:    "warning",
				FromPattern: "internal/config/**",
				ToPattern:   "internal/server/**",
				Relations:   []string{"IMPORTS"},
				Enabled:     true,
			},
		}

		report := EvaluateArchRules(t.TempDir(), g, rules)
		if report.Passed {
			t.Fatalf("expected Passed=false due to critical violations")
		}
		if report.CriticalCount != 2 {
			t.Fatalf("expected 2 critical violations (IMPORTS + CALLS), got %d: %+v", report.CriticalCount, report.Violations)
		}
		if report.WarningCount != 1 {
			t.Fatalf("expected 1 warning violation (IMPORTS only), got %d: %+v", report.WarningCount, report.Violations)
		}
		if len(report.Violations) != 3 {
			t.Fatalf("expected 3 total violations, got %d", len(report.Violations))
		}
		// Score: 100 - 2*15 - 1*5 = 65 => Grade D
		if report.ComplianceScore != 65 || report.Grade != "D" {
			t.Fatalf("expected score=65 grade=D, got score=%d grade=%s", report.ComplianceScore, report.Grade)
		}
		if report.TotalRules != 2 || report.FailedRules != 2 || report.PassedRules != 0 {
			t.Fatalf("unexpected rule stats: total=%d passed=%d failed=%d", report.TotalRules, report.PassedRules, report.FailedRules)
		}
		for _, v := range report.Violations {
			if v.Message == "" || v.Suggestion == "" {
				t.Fatalf("expected non-empty message and suggestion on violation: %+v", v)
			}
		}
	})

	t.Run("max_cycles detects excess cycles via Tarjan SCC", func(t *testing.T) {
		g := &CodeGraphSummary{
			Nodes: []GraphNode{
				{ID: "pkg/a/a.go", Kind: "file", File: "pkg/a/a.go", Language: "go", Subsystem: "pkg/a"},
				{ID: "pkg/b/b.go", Kind: "file", File: "pkg/b/b.go", Language: "go", Subsystem: "pkg/b"},
				{ID: "pkg/c/c.go", Kind: "file", File: "pkg/c/c.go", Language: "go", Subsystem: "pkg/c"},
				{ID: "pkg/d/d.go", Kind: "file", File: "pkg/d/d.go", Language: "go", Subsystem: "pkg/d"},
			},
			Edges: []GraphEdge{
				// Cycle 1: a <-> b
				{From: "pkg/a/a.go", To: "pkg/b/b.go", Relation: "IMPORTS"},
				{From: "pkg/b/b.go", To: "pkg/a/a.go", Relation: "IMPORTS"},
				// Cycle 2: c <-> d
				{From: "pkg/c/c.go", To: "pkg/d/d.go", Relation: "IMPORTS"},
				{From: "pkg/d/d.go", To: "pkg/c/c.go", Relation: "IMPORTS"},
			},
		}

		// Threshold 0 => 2 violations
		report0 := EvaluateArchRules("", g, []ArchRule{
			{ID: "no-cycles", Name: "Keine Zyklen", Kind: "max_cycles", Severity: "critical", Threshold: 0, Enabled: true},
		})
		if report0.Passed || report0.CriticalCount != 2 || len(report0.Violations) != 2 {
			t.Fatalf("expected 2 critical cycle violations and Passed=false, got passed=%v critical=%d len=%d",
				report0.Passed, report0.CriticalCount, len(report0.Violations))
		}
		if !strings.Contains(report0.Violations[0].Message, "Zirkuläre Abhängigkeit") {
			t.Fatalf("unexpected cycle violation message: %s", report0.Violations[0].Message)
		}

		// Threshold 1 => 1 excess cycle violation
		report1 := EvaluateArchRules("", g, []ArchRule{
			{ID: "max-one-cycle", Name: "Max 1 Zyklus", Kind: "max_cycles", Severity: "warning", Threshold: 1, Enabled: true},
		})
		if !report1.Passed || report1.WarningCount != 1 || len(report1.Violations) != 1 {
			t.Fatalf("expected 1 warning cycle violation and Passed=true, got passed=%v warnings=%d len=%d",
				report1.Passed, report1.WarningCount, len(report1.Violations))
		}
	})

	t.Run("max_fan_out checks non-test file nodes structural outgoing edges", func(t *testing.T) {
		nodes := []GraphNode{
			{ID: "internal/app/hub.go", Kind: "file", File: "internal/app/hub.go"},
			{ID: "internal/app/hub_test.go", Kind: "file", File: "internal/app/hub_test.go"}, // test file must be ignored
			{ID: "pkg:internal/app", Kind: "package"},                                        // non-file node must be ignored
			{ID: "internal/app/clean.go", Kind: "file", File: "internal/app/clean.go"},
		}
		edges := make([]GraphEdge, 0)
		for i := 0; i < 6; i++ {
			target := fmt.Sprintf("internal/dep/d%d.go", i)
			nodes = append(nodes, GraphNode{ID: target, Kind: "file", File: target})
			edges = append(edges,
				GraphEdge{From: "internal/app/hub.go", To: target, Relation: "IMPORTS"},
				GraphEdge{From: "internal/app/hub_test.go", To: target, Relation: "IMPORTS"},
				GraphEdge{From: "pkg:internal/app", To: target, Relation: "IMPORTS"},
			)
		}
		// Non-structural edges on clean.go should not trigger fan-out
		for i := 0; i < 6; i++ {
			edges = append(edges, GraphEdge{From: "internal/app/clean.go", To: fmt.Sprintf("internal/dep/d%d.go", i), Relation: "CO_CHANGES_WITH"})
		}

		g := &CodeGraphSummary{Nodes: nodes, Edges: edges}
		report := EvaluateArchRules("", g, []ArchRule{
			{ID: "fan-out", Name: "Fan-Out Limit", Kind: "max_fan_out", Severity: "warning", Threshold: 5, Enabled: true},
		})
		if !report.Passed {
			t.Fatalf("expected Passed=true for warning-only violation")
		}
		if len(report.Violations) != 1 || report.Violations[0].From != "internal/app/hub.go" {
			t.Fatalf("expected 1 violation for hub.go, got %+v", report.Violations)
		}
		if report.ComplianceScore != 95 || report.Grade != "A" {
			t.Fatalf("expected score=95 grade=A, got score=%d grade=%s", report.ComplianceScore, report.Grade)
		}
	})

	t.Run("max_complexity checks non-test file nodes complexity", func(t *testing.T) {
		g := &CodeGraphSummary{
			Nodes: []GraphNode{
				{ID: "internal/engine/complex.go", Kind: "file", File: "internal/engine/complex.go", Complexity: 95},
				{ID: "internal/engine/complex_test.go", Kind: "file", File: "internal/engine/complex_test.go", Complexity: 150},
				{ID: "internal/engine/simple.go", Kind: "file", File: "internal/engine/simple.go", Complexity: 20},
				{ID: "docs/README.md", Kind: "doc", File: "docs/README.md", Complexity: 200},
			},
		}
		report := EvaluateArchRules("", g, []ArchRule{
			{ID: "max-cplx", Name: "Komplexität", Kind: "max_complexity", Severity: "warning", Threshold: 80, Enabled: true},
		})
		if len(report.Violations) != 1 || report.Violations[0].From != "internal/engine/complex.go" {
			t.Fatalf("expected 1 violation for complex.go, got %+v", report.Violations)
		}
	})

	t.Run("require_tests flags untested matching files with degree>=3 or exported symbols", func(t *testing.T) {
		g := &CodeGraphSummary{
			Nodes: []GraphNode{
				// Matches pattern, Degree>=3, NO TESTS edge -> VIOLATION
				{ID: "internal/core/service.go", Kind: "file", File: "internal/core/service.go", Degree: 4},
				// Matches pattern, Degree<3, Exported SymbolDef, NO TESTS edge -> VIOLATION
				{
					ID: "internal/core/exported.go", Kind: "file", File: "internal/core/exported.go", Degree: 1,
					SymbolDefs: []SymbolDef{{Name: "Run", Kind: "func", Exported: true}},
				},
				// Matches pattern, Degree>=3, HAS TESTS edge -> OK
				{ID: "internal/core/covered.go", Kind: "file", File: "internal/core/covered.go", Degree: 5},
				// Test file itself -> ignored
				{ID: "internal/core/covered_test.go", Kind: "file", File: "internal/core/covered_test.go", Degree: 5},
				// Matches pattern, Degree<3, only unexported symbols -> ignored
				{
					ID: "internal/core/tiny.go", Kind: "file", File: "internal/core/tiny.go", Degree: 1,
					SymbolDefs: []SymbolDef{{Name: "helper", Kind: "func", Exported: false}},
				},
				// Outside pattern -> ignored
				{ID: "internal/other/untested.go", Kind: "file", File: "internal/other/untested.go", Degree: 10},
			},
			Edges: []GraphEdge{
				{From: "internal/core/covered_test.go", To: "internal/core/covered.go", Relation: "TESTS"},
			},
		}

		report := EvaluateArchRules("", g, []ArchRule{
			{
				ID:          "core-tests",
				Name:        "Core Testpflicht",
				Kind:        "require_tests",
				Severity:    "info",
				FromPattern: "internal/core/**",
				Enabled:     true,
			},
		})
		if !report.Passed {
			t.Fatalf("expected Passed=true for info-only violations")
		}
		if len(report.Violations) != 2 {
			t.Fatalf("expected 2 require_tests violations, got %d: %+v", len(report.Violations), report.Violations)
		}
		if report.Violations[0].From != "internal/core/exported.go" || report.Violations[1].From != "internal/core/service.go" {
			t.Fatalf("unexpected violation targets: %+v", report.Violations)
		}
		// Score: 100 - 2*1 = 98 => Grade A
		if report.ComplianceScore != 98 || report.Grade != "A" {
			t.Fatalf("expected score=98 grade=A, got score=%d grade=%s", report.ComplianceScore, report.Grade)
		}
	})

	t.Run("compliant graph passes with grade A and non-nil slices", func(t *testing.T) {
		g := &CodeGraphSummary{
			Nodes: []GraphNode{
				{ID: "internal/server/http.go", Kind: "file", File: "internal/server/http.go", Complexity: 15, Degree: 3},
				{ID: "internal/config/config.go", Kind: "file", File: "internal/config/config.go", Complexity: 12, Degree: 2},
				{ID: "internal/config/config_test.go", Kind: "file", File: "internal/config/config_test.go"},
			},
			Edges: []GraphEdge{
				{From: "internal/server/http.go", To: "internal/config/config.go", Relation: "IMPORTS"},
				{From: "internal/config/config_test.go", To: "internal/config/config.go", Relation: "TESTS"},
			},
		}

		report := EvaluateArchRules(t.TempDir(), g, nil)
		if !report.Passed {
			t.Fatalf("expected compliant graph to pass, violations: %+v", report.Violations)
		}
		if report.ComplianceScore != 100 || report.Grade != "A" {
			t.Fatalf("expected score=100 grade=A, got score=%d grade=%s", report.ComplianceScore, report.Grade)
		}
		if report.Rules == nil || report.Violations == nil {
			t.Fatalf("expected non-nil Rules and Violations slices")
		}
		if report.PassedRules != report.TotalRules || report.FailedRules != 0 {
			t.Fatalf("expected all rules passed: passed=%d total=%d failed=%d", report.PassedRules, report.TotalRules, report.FailedRules)
		}
		if report.Summary == "" || report.CheckedAt.IsZero() {
			t.Fatalf("expected non-empty summary and checkedAt timestamp")
		}
	})

	t.Run("disabled rules are skipped", func(t *testing.T) {
		g := &CodeGraphSummary{
			Nodes: []GraphNode{
				{ID: "internal/config/a.go", Kind: "file", File: "internal/config/a.go", Complexity: 500},
			},
		}
		report := EvaluateArchRules("", g, []ArchRule{
			{ID: "disabled-cplx", Name: "Deaktiviert", Kind: "max_complexity", Severity: "critical", Threshold: 10, Enabled: false},
		})
		if !report.Passed || len(report.Violations) != 0 || report.TotalRules != 0 {
			t.Fatalf("expected disabled rule to be skipped, got passed=%v violations=%d total=%d",
				report.Passed, len(report.Violations), report.TotalRules)
		}
	})
}
