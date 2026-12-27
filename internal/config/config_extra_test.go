package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestNormalizePolicyEnforcesInvariantsAndDefaults(t *testing.T) {
	t.Run("zero value fills safe defaults", func(t *testing.T) {
		got := NormalizePolicy(PolicyConfig{})
		if !got.EnforceSPOC {
			t.Fatal("expected EnforceSPOC forced true")
		}
		if got.ResponseLanguage != "de" {
			t.Fatalf("ResponseLanguage = %q, want de", got.ResponseLanguage)
		}
		if got.CommitStyle != "conventional" {
			t.Fatalf("CommitStyle = %q, want conventional", got.CommitStyle)
		}
		if !slices.Equal(got.ProtectedPaths, []string{".env", ".access_token"}) {
			t.Fatalf("ProtectedPaths = %v, want [.env .access_token]", got.ProtectedPaths)
		}
		if got.BlockedCommands == nil || len(got.BlockedCommands) != 0 {
			t.Fatalf("BlockedCommands = %#v, want empty non-nil slice", got.BlockedCommands)
		}
		if got.CustomRules == nil || len(got.CustomRules) != 0 {
			t.Fatalf("CustomRules = %#v, want empty non-nil slice", got.CustomRules)
		}
	})

	t.Run("invalid language and commit style normalize while valid values stick", func(t *testing.T) {
		gotInvalid := NormalizePolicy(PolicyConfig{
			EnforceSPOC:      false,
			ResponseLanguage: "fr",
			CommitStyle:      "chaos",
		})
		if !gotInvalid.EnforceSPOC || gotInvalid.ResponseLanguage != "de" || gotInvalid.CommitStyle != "conventional" {
			t.Fatalf("unexpected normalized policy for invalid enums: %+v", gotInvalid)
		}

		gotValid := NormalizePolicy(PolicyConfig{
			ProtectClaudeFiles:     true,
			EnforceSPOC:            false,
			ResponseLanguage:       "en",
			CommitStyle:            "freeform",
			RequireTestsBeforeDone: false,
			RequireHandoffUpdate:   false,
			AllowDirectPush:        true,
			ProtectedPaths:         []string{"  secrets/ ", ".env", "", ".access_token", "secrets/"},
			BlockedCommands:        []string{"  rm -rf / ", "", "rm -rf /", "DROP TABLE"},
			CustomRules: []RuleItem{
				{
					ID:          "   ",
					Title:       "  First Rule  ",
					Category:    "",
					Severity:    "critical",
					Enabled:     true,
					Instruction: "  Do X  ",
				},
				{
					ID:          "  custom-2  ",
					Title:       "Second Rule",
					Category:    "security",
					Severity:    "should",
					Enabled:     false,
					Instruction: "Do Y",
				},
			},
		})
		if !gotValid.ProtectClaudeFiles || !gotValid.EnforceSPOC || !gotValid.AllowDirectPush {
			t.Fatalf("unexpected bool flags: %+v", gotValid)
		}
		if gotValid.ResponseLanguage != "en" || gotValid.CommitStyle != "freeform" {
			t.Fatalf("valid enums overwritten: lang=%q style=%q", gotValid.ResponseLanguage, gotValid.CommitStyle)
		}
		wantProtected := []string{".env", ".access_token", "secrets/"}
		if !slices.Equal(gotValid.ProtectedPaths, wantProtected) {
			t.Fatalf("ProtectedPaths = %v, want %v", gotValid.ProtectedPaths, wantProtected)
		}
		wantBlocked := []string{"rm -rf /", "DROP TABLE"}
		if !slices.Equal(gotValid.BlockedCommands, wantBlocked) {
			t.Fatalf("BlockedCommands = %v, want %v", gotValid.BlockedCommands, wantBlocked)
		}
		if len(gotValid.CustomRules) != 2 {
			t.Fatalf("len(CustomRules) = %d, want 2", len(gotValid.CustomRules))
		}
		r0 := gotValid.CustomRules[0]
		if r0.ID != "rule-1" || r0.Title != "First Rule" || r0.Category != "custom" || r0.Severity != "must" || r0.Instruction != "Do X" {
			t.Fatalf("unexpected normalized rule[0]: %+v", r0)
		}
		r1 := gotValid.CustomRules[1]
		if r1.ID != "custom-2" || r1.Category != "security" || r1.Severity != "should" || r1.Enabled {
			t.Fatalf("unexpected normalized rule[1]: %+v", r1)
		}
	})
}

func TestRulesHelpersAndEdgeCases(t *testing.T) {
	presets := BuiltinRulePresets()
	if len(presets) < 4 {
		t.Fatalf("expected multiple builtin rule presets, got %d", len(presets))
	}
	seenIDs := map[string]bool{}
	for _, p := range presets {
		if p.ID == "" || p.Title == "" || p.Instruction == "" {
			t.Fatalf("preset missing required field: %+v", p)
		}
		if seenIDs[p.ID] {
			t.Fatalf("duplicate preset ID %q", p.ID)
		}
		seenIDs[p.ID] = true
	}

	// CheckCommandAllowed edge cases
	pol := PolicyConfig{BlockedCommands: []string{"  ", "GIT PUSH --FORCE", "rm -rf /"}}
	if err := CheckCommandAllowed(pol, "   "); err != nil {
		t.Fatalf("empty command should be allowed: %v", err)
	}
	if err := CheckCommandAllowed(pol, "git push --force origin main"); err == nil {
		t.Fatal("expected case-insensitive blocked command match")
	}
	if err := CheckCommandAllowed(pol, "git status"); err != nil {
		t.Fatalf("safe command blocked: %v", err)
	}

	// RenderPolicyPromptBlock English + freeform + custom rules filtering
	block := RenderPolicyPromptBlock(PolicyConfig{
		ResponseLanguage:       "en",
		CommitStyle:            "freeform",
		RequireTestsBeforeDone: false,
		RequireHandoffUpdate:   false,
		AllowDirectPush:        true,
		BlockedCommands:        []string{"rm -rf /"},
		CustomRules: []RuleItem{
			{ID: "a", Title: "Must Rule", Category: "testing", Severity: "must", Enabled: true, Instruction: "Run tests"},
			{ID: "b", Title: "Should Rule", Category: "git", Severity: "should", Enabled: true, Instruction: "Small commits"},
			{ID: "c", Title: "Disabled Rule", Category: "git", Severity: "must", Enabled: false, Instruction: "Skip me"},
			{ID: "d", Title: "Empty Rule", Category: "git", Severity: "must", Enabled: true, Instruction: "   "},
		},
	})
	for _, want := range []string{
		"Englisch",
		"Verbotene Befehle: rm -rf /",
		"[MUSS · testing] Must Rule: Run tests",
		"[SOLL · git] Should Rule: Small commits",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("RenderPolicyPromptBlock missing %q:\n%s", want, block)
		}
	}
	for _, unwanted := range []string{
		"Conventional Commits",
		"Aktualisiere HANDOFF.md",
		"KEIN eigenständiges",
		"Disabled Rule",
		"Empty Rule",
	} {
		if strings.Contains(block, unwanted) {
			t.Errorf("RenderPolicyPromptBlock unexpectedly contained %q:\n%s", unwanted, block)
		}
	}

	// ListRuleFiles, SaveRuleFile, DeleteRuleFile edge cases
	wsDir := t.TempDir()
	if files, err := ListRuleFiles(filepath.Join(wsDir, ".ssh")); err != nil || len(files) != 0 {
		t.Fatalf("ListRuleFiles(.ssh) = %v, %v; want empty nil", files, err)
	}
	if files, err := ListRuleFiles(wsDir); err != nil || len(files) != 0 {
		t.Fatalf("ListRuleFiles(missing) = %v, %v; want empty nil", files, err)
	}

	rulesDir := filepath.Join(wsDir, AgentDirName, "rules")
	if err := os.MkdirAll(filepath.Join(rulesDir, "subdir.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "notes.txt"), []byte("ignore"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "00-single-point-of-contact.md"), []byte("spoc"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "20-zeta.md"), []byte("z"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveRuleFile(wsDir, "10-alpha", "a"); err != nil {
		t.Fatalf("SaveRuleFile auto .md: %v", err)
	}
	files, err := ListRuleFiles(wsDir)
	if err != nil {
		t.Fatalf("ListRuleFiles: %v", err)
	}
	if len(files) != 3 {
		t.Fatalf("expected 3 md rules, got %d: %+v", len(files), files)
	}
	if files[0].Name != "00-single-point-of-contact.md" || !files[0].Protected {
		t.Fatalf("expected protected rule 00 first, got %+v", files[0])
	}
	if files[1].Name != "10-alpha.md" || files[1].Protected || files[2].Name != "20-zeta.md" {
		t.Fatalf("unexpected sorted rule files: %+v", files)
	}

	for _, bad := range []string{"", "   ", ".", "..", "/", "a..b.md"} {
		if err := SaveRuleFile(wsDir, bad, "x"); err == nil {
			t.Errorf("SaveRuleFile(%q) expected error", bad)
		}
	}
	if err := DeleteRuleFile(wsDir, "does-not-exist.md"); err == nil {
		t.Fatal("DeleteRuleFile(missing) expected error")
	}
	if err := DeleteRuleFile(filepath.Join(wsDir, ".git"), "foo.md"); err == nil {
		t.Fatal("DeleteRuleFile(.git) expected error")
	}
	if err := DeleteRuleFile(wsDir, ".env"); err == nil {
		t.Fatal("DeleteRuleFile(.env) expected error")
	}
	if err := DeleteRuleFile(wsDir, "10-alpha.md"); err != nil {
		t.Fatalf("DeleteRuleFile(10-alpha.md): %v", err)
	}
}

func TestPRReviewPolicyResolutionAndStorePersistence(t *testing.T) {
	def := DefaultPRReviewPolicy()
	if !def.AutoReviewPipelinePRs || def.AutoReviewExternalPRs || !def.PostComment || def.AutoApproveIfClean || def.Effort != "high" {
		t.Fatalf("unexpected DefaultPRReviewPolicy: %+v", def)
	}

	modelCases := []struct {
		provider   string
		wantModel  string
		wantEffort string
	}{
		{"antigravity", "gemini-4-neon-xhigh", ""},
		{"  Claude-Code ", "claude-opus-4-6", "high"},
		{"CODEX", "o3", "high"},
		{"gemini-cli", "gemini-2.5-pro", "high"},
		{"custom", "", "high"},
	}
	for _, tc := range modelCases {
		m, e := DefaultStrongReviewModel(tc.provider)
		if m != tc.wantModel || e != tc.wantEffort {
			t.Errorf("DefaultStrongReviewModel(%q) = (%q, %q), want (%q, %q)", tc.provider, m, e, tc.wantModel, tc.wantEffort)
		}
	}

	// nil global + nil override -> defaults + fallback provider + strong model
	r1 := ResolvePRReviewPolicy(nil, nil, "codex")
	if r1.Provider != "codex" || r1.Model != "o3" || r1.Effort != "high" || !r1.AutoReviewPipelinePRs {
		t.Fatalf("ResolvePRReviewPolicy(nil, nil, codex) = %+v", r1)
	}

	// antigravity -xhigh model clears inherited non-empty effort
	global := &PRReviewPolicy{
		AutoReviewPipelinePRs: true,
		AutoReviewExternalPRs: true,
		Provider:              "claude-code",
		Model:                 "claude-sonnet-4",
		Effort:                "medium",
		PostComment:           true,
		ExtraInstructions:     "Check auth",
	}
	rGlobalXHigh := ResolvePRReviewPolicy(&PRReviewPolicy{Provider: "antigravity", Effort: "low"}, nil, "codex")
	if rGlobalXHigh.Model != "gemini-4-neon-xhigh" || rGlobalXHigh.Effort != "" {
		t.Fatalf("expected -xhigh model to override effort to empty, got %+v", rGlobalXHigh)
	}

	// workspace override inherits empty Provider, matching-provider Model, Effort, ExtraInstructions
	rInherit := ResolvePRReviewPolicy(global, &PRReviewPolicy{
		AutoReviewPipelinePRs: false,
		AutoReviewExternalPRs: true,
		PostComment:           false,
		AutoApproveIfClean:    true,
	}, "codex")
	if rInherit.AutoReviewPipelinePRs || !rInherit.AutoReviewExternalPRs || rInherit.PostComment || !rInherit.AutoApproveIfClean {
		t.Fatalf("override bools not respected: %+v", rInherit)
	}
	if rInherit.Provider != "claude-code" || rInherit.Model != "claude-sonnet-4" || rInherit.Effort != "medium" || rInherit.ExtraInstructions != "Check auth" {
		t.Fatalf("expected global inheritance, got %+v", rInherit)
	}

	// workspace override switches provider -> must NOT inherit global model for previous provider
	rSwitchProv := ResolvePRReviewPolicy(global, &PRReviewPolicy{
		Provider: "  codex  ",
		Model:    "   ",
		Effort:   "   ",
	}, "gemini-cli")
	if rSwitchProv.Provider != "codex" || rSwitchProv.Model != "o3" || rSwitchProv.Effort != "medium" || rSwitchProv.ExtraInstructions != "Check auth" {
		t.Fatalf("unexpected resolved policy when switching provider: %+v", rSwitchProv)
	}

	// explicit model prevents DefaultStrongReviewModel override
	rExplicit := ResolvePRReviewPolicy(global, &PRReviewPolicy{
		Provider:          "codex",
		Model:             "gpt-5-mini",
		Effort:            "low",
		ExtraInstructions: "Focus on SQL",
	}, "claude-code")
	if rExplicit.Model != "gpt-5-mini" || rExplicit.Effort != "low" || rExplicit.ExtraInstructions != "Focus on SQL" {
		t.Fatalf("explicit override lost: %+v", rExplicit)
	}

	// Store methods: global & workspace get/set/clear/effective + reload + snapshot copy isolation
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if got := store.GetGlobalPRReviewPolicy(); !reflect.DeepEqual(got, def) {
		t.Fatalf("initial global PR policy = %+v, want %+v", got, def)
	}
	savedGlobal, err := store.SetGlobalPRReviewPolicy(PRReviewPolicy{
		AutoReviewPipelinePRs: true,
		AutoReviewExternalPRs: true,
		Provider:              "  claude-code  ",
		Model:                 "  claude-opus-4-6  ",
		Effort:                "  high ",
		PostComment:           true,
		ExtraInstructions:     "  Global note  ",
	})
	if err != nil {
		t.Fatalf("SetGlobalPRReviewPolicy: %v", err)
	}
	if savedGlobal.Provider != "claude-code" || savedGlobal.Model != "claude-opus-4-6" || savedGlobal.Effort != "high" || savedGlobal.ExtraInstructions != "Global note" {
		t.Fatalf("global policy fields not trimmed: %+v", savedGlobal)
	}

	// Snapshot must deep-copy PRReview pointer
	snap := store.Snapshot()
	snap.PRReview.Provider = "mutated"
	if got := store.GetGlobalPRReviewPolicy(); got.Provider != "claude-code" {
		t.Fatalf("Snapshot mutated internal PRReview: %+v", got)
	}

	if _, ok := store.EffectivePRReviewPolicy("ws-missing"); ok {
		t.Fatal("expected EffectivePRReviewPolicy(ws-missing) = false")
	}
	if _, err := store.SetWorkspacePRReviewPolicy("ws-missing", &def); err == nil {
		t.Fatal("expected error for SetWorkspacePRReviewPolicy on missing workspace")
	}

	ws, err := store.AddWorkspace("ReviewRepo", wsDir, "Core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := store.SetWorkspacePRReviewPolicy(ws.ID, &PRReviewPolicy{
		AutoReviewPipelinePRs: true,
		Provider:              "  codex ",
		Model:                 "  ",
		Effort:                "  low ",
		ExtraInstructions:     "  WS note ",
	}); err != nil {
		t.Fatalf("SetWorkspacePRReviewPolicy: %v", err)
	}
	eff, ok := store.EffectivePRReviewPolicy(ws.ID)
	if !ok {
		t.Fatal("expected EffectivePRReviewPolicy ok=true")
	}
	if eff.Provider != "codex" || eff.Model != "o3" || eff.Effort != "low" || eff.ExtraInstructions != "WS note" {
		t.Fatalf("unexpected effective ws policy: %+v", eff)
	}

	// Reload verifies persistence
	reloaded, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload NewStore: %v", err)
	}
	if got := reloaded.GetGlobalPRReviewPolicy(); got.Provider != "claude-code" {
		t.Fatalf("reloaded global PR policy mismatch: %+v", got)
	}

	// Clear workspace override (policy == nil)
	cleared, err := reloaded.SetWorkspacePRReviewPolicy(ws.ID, nil)
	if err != nil {
		t.Fatalf("clear SetWorkspacePRReviewPolicy: %v", err)
	}
	if cleared.PRReview != nil {
		t.Fatalf("expected nil PRReview after clear, got %+v", cleared.PRReview)
	}
	effFallback, ok := reloaded.EffectivePRReviewPolicy(ws.ID)
	if !ok || effFallback.Provider != "claude-code" || effFallback.Model != "claude-opus-4-6" {
		t.Fatalf("expected fallback to global policy after clear, got %+v (ok=%v)", effFallback, ok)
	}

	// Workspace with empty DefaultProvider uses store defaultProvider when global PR provider is empty
	if _, err := reloaded.SetGlobalPRReviewPolicy(PRReviewPolicy{PostComment: true}); err != nil {
		t.Fatal(err)
	}
	reloaded.mu.Lock()
	reloaded.cfg.Workspaces[0].DefaultProvider = ""
	reloaded.cfg.DefaultProvider = "gemini-cli"
	reloaded.mu.Unlock()
	effStoreDefault, ok := reloaded.EffectivePRReviewPolicy(ws.ID)
	if !ok || effStoreDefault.Provider != "gemini-cli" || effStoreDefault.Model != "gemini-2.5-pro" {
		t.Fatalf("expected fallback to store defaultProvider gemini-cli, got %+v (ok=%v)", effStoreDefault, ok)
	}
}

func TestIsProtectedPathEdgeCasesAndSymlinks(t *testing.T) {
	// Blank / whitespace
	for _, p := range []string{"", "   ", "\t\n"} {
		if IsProtectedPath(p) {
			t.Errorf("IsProtectedPath(%q) = true, want false", p)
		}
	}

	// Lexical edge cases: case sensitivity, traversal, extra keys, secret stores
	mustProtect := []string{
		"a/b/../.env",
		"CONFIG/.ENV.STAGING",
		"sub/.GIT/objects",
		".SSH/id_ecdsa",
		"keys/id_dsa",
		"keys/ID_RSA",
		"certs/ROOT.PEM",
		"certs/TLS.KEY",
		"nested/HOSTS.JSON",
		"nested/ssh_keys.json",
		"nested/ssh_groups.json",
		"nested/ssh_key_passphrases.enc",
		"nested/.vault.key",
		"workspace/.zenit-ops/state.db",
	}
	for _, p := range mustProtect {
		if !IsProtectedPath(p) {
			t.Errorf("IsProtectedPath(%q) = false, want true", p)
		}
	}

	// Extra pattern variants: empty, trailing slash matching exact/prefix/inner/suffix, uppercase, file suffix
	extraCases := []struct {
		path     string
		patterns []string
		want     bool
	}{
		{"docs/public.md", []string{"", "   "}, false},
		{"secrets", []string{"SECRETS/"}, true},
		{"secrets/api.yaml", []string{"secrets/"}, true},
		{"app/secrets/api.yaml", []string{"secrets/"}, true},
		{"app/secrets", []string{"secrets/"}, true},
		{"app/mysecrets/api.yaml", []string{"secrets/"}, false},
		{"prod.toml", []string{"PROD.TOML"}, true},
		{"nested/prod.toml", []string{"prod.toml"}, true},
		{"app/nested/prod.toml", []string{"nested/prod.toml"}, true},
		{"nested/other.toml", []string{"prod.toml"}, false},
		{".env.example", []string{}, false},
		{".env.sample", []string{}, false},
		{".env.template", []string{}, false},
		{".env.dist", []string{}, false},
	}
	for _, tc := range extraCases {
		if got := IsProtectedPath(tc.path, tc.patterns...); got != tc.want {
			t.Errorf("IsProtectedPath(%q, %v) = %v, want %v", tc.path, tc.patterns, got, tc.want)
		}
	}

	// Symlink behavior: IsProtectedPath itself is lexical, while AddWorkspace & AddSolutionWorkspace
	// resolve symlinks via filepath.EvalSymlinks and reject targets pointing at protected paths.
	base := t.TempDir()
	zenitDir := filepath.Join(base, ".zenit-ops")
	if err := os.MkdirAll(zenitDir, 0o700); err != nil {
		t.Fatal(err)
	}
	linkToZenit := filepath.Join(base, "harmless-name")
	if err := os.Symlink(zenitDir, linkToZenit); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if IsProtectedPath(linkToZenit) {
		t.Fatalf("expected lexical IsProtectedPath(%q) = false before symlink resolution", linkToZenit)
	}
	resolved, err := filepath.EvalSymlinks(linkToZenit)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	if !IsProtectedPath(resolved) {
		t.Fatalf("expected IsProtectedPath(resolved %q) = true", resolved)
	}

	// Dangling symlink pointing to non-existent .env path resolves via EvalSymlinks failure
	danglingLink := filepath.Join(base, "dangling-link")
	_ = os.Symlink(filepath.Join(base, ".env"), danglingLink)

	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace("LinkToZenit", linkToZenit, "Default", "claude-code"); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("AddWorkspace(symlink -> .zenit-ops) = %v, want ErrProtectedPath", err)
	}
	if _, err := store.AddSolutionWorkspace("SolLink", "Solutions", "claude-code", []LayerConfig{
		{ID: "l1", Path: linkToZenit},
	}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("AddSolutionWorkspace(root symlink -> .zenit-ops) = %v, want ErrProtectedPath", err)
	}
	validDir := filepath.Join(base, "valid-repo")
	if err := os.MkdirAll(validDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSolutionWorkspace("SolLayerLink", "Solutions", "claude-code", []LayerConfig{
		{ID: "backend", Role: "backend", Path: validDir},
		{ID: "evil", Path: linkToZenit},
	}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("AddSolutionWorkspace(layer symlink -> .zenit-ops) = %v, want ErrProtectedPath", err)
	}
}

func TestWorkspaceCRUDErrorsAndStoreSettings(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("ZENIT_OPS_HOME", "")

	gotDefaultDir, err := DefaultDataDir()
	if err != nil {
		t.Fatalf("DefaultDataDir: %v", err)
	}
	if want := filepath.Join(homeDir, ".zenit-ops"); gotDefaultDir != want {
		t.Fatalf("DefaultDataDir() = %q, want %q", gotDefaultDir, want)
	}
	customHome := filepath.Join(homeDir, "custom-zenit")
	t.Setenv("ZENIT_OPS_HOME", "  "+customHome+"  ")
	gotCustomDir, err := DefaultDataDir()
	if err != nil {
		t.Fatalf("DefaultDataDir(ZENIT_OPS_HOME): %v", err)
	}
	if gotCustomDir != customHome {
		t.Fatalf("DefaultDataDir() = %q, want %q", gotCustomDir, customHome)
	}

	if got := expandHome("~"); got != homeDir {
		t.Fatalf("expandHome(~) = %q, want %q", got, homeDir)
	}
	if got := expandHome("~/proj"); got != filepath.Join(homeDir, "proj") {
		t.Fatalf("expandHome(~/proj) = %q", got)
	}
	if got := expandHome("/abs/path"); got != "/abs/path" {
		t.Fatalf("expandHome(/abs/path) = %q", got)
	}

	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if store.DataDir() != dataDir {
		t.Fatalf("DataDir() = %q, want %q", store.DataDir(), dataDir)
	}

	// AddWorkspace error cases
	if _, err := store.AddWorkspace("Empty", "   ", "", ""); err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("AddWorkspace(empty path) err = %v", err)
	}
	missingPath := filepath.Join(t.TempDir(), "does-not-exist")
	if _, err := store.AddWorkspace("Missing", missingPath, "", ""); err == nil || !strings.Contains(err.Error(), "not accessible") {
		t.Fatalf("AddWorkspace(missing path) err = %v", err)
	}
	regularFile := filepath.Join(t.TempDir(), "not-a-dir.txt")
	if err := os.WriteFile(regularFile, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace("File", regularFile, "", ""); err == nil || !strings.Contains(err.Error(), "must be a directory") {
		t.Fatalf("AddWorkspace(file) err = %v", err)
	}

	// AddWorkspace with blank name/group/defaultProvider fills defaults
	wsDir := filepath.Join(t.TempDir(), "my-app")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ws, err := store.AddWorkspace("  ", wsDir, "  ", "")
	if err != nil {
		t.Fatalf("AddWorkspace(defaults): %v", err)
	}
	if ws.Name != "my-app" || ws.Group != "Default" || ws.DefaultProvider != "claude-code" {
		t.Fatalf("unexpected defaulted workspace: %+v", ws)
	}
	if _, err := store.AddWorkspace("Dup", wsDir, "Other", "codex"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("AddWorkspace(duplicate) err = %v", err)
	}

	// ListWorkspaces, GetWorkspace, UpdateWorkspace (partial + not found), DeleteWorkspace (not found + success)
	if list := store.ListWorkspaces(); len(list) != 1 || list[0].ID != ws.ID {
		t.Fatalf("ListWorkspaces() = %+v", list)
	}
	if _, ok := store.GetWorkspace("ws-missing"); ok {
		t.Fatal("GetWorkspace(ws-missing) = true")
	}
	if _, err := store.UpdateWorkspace("ws-missing", "X", "Y", "Z"); err == nil {
		t.Fatal("UpdateWorkspace(ws-missing) expected error")
	}
	updated, err := store.UpdateWorkspace(ws.ID, "  Renamed  ", "   ", "  codex  ")
	if err != nil {
		t.Fatalf("UpdateWorkspace: %v", err)
	}
	if updated.Name != "Renamed" || updated.Group != "Default" || updated.DefaultProvider != "codex" {
		t.Fatalf("UpdateWorkspace mismatch: %+v", updated)
	}
	updatedGroup, err := store.UpdateWorkspace(ws.ID, " ", "  Core  ", " ")
	if err != nil {
		t.Fatalf("UpdateWorkspace(group): %v", err)
	}
	if updatedGroup.Name != "Renamed" || updatedGroup.Group != "Core" || updatedGroup.DefaultProvider != "codex" {
		t.Fatalf("UpdateWorkspace(group) mismatch: %+v", updatedGroup)
	}

	// Store settings: provider, custom provider, budgets (including nil map recovery), k8s namespaces
	if err := store.SetDefaultProvider("  gemini-cli  "); err != nil {
		t.Fatalf("SetDefaultProvider: %v", err)
	}
	cp := CustomProviderConfig{Label: "MyCLI", Command: "my-cli", Args: []string{"--json"}}
	if err := store.SetCustomProvider(cp); err != nil {
		t.Fatalf("SetCustomProvider: %v", err)
	}
	store.mu.Lock()
	store.cfg.Budgets = nil
	store.mu.Unlock()
	if err := store.SetBudget("mycli", BudgetLimit{DailyTokenLimit: 123, AutoPauseAt95: true}); err != nil {
		t.Fatalf("SetBudget: %v", err)
	}
	if b := store.GetBudget("mycli"); b.DailyTokenLimit != 123 || !b.AutoPauseAt95 {
		t.Fatalf("GetBudget(mycli) = %+v", b)
	}
	if b := store.GetBudget("unknown-provider"); b.DailyTokenLimit != 2_000_000 || b.WeeklyCostUSD != 120 {
		t.Fatalf("GetBudget(unknown) default mismatch: %+v", b)
	}

	if ns := store.GetK8sProtectedNamespaces(); len(ns) != 0 {
		t.Fatalf("initial K8sProtectedNamespaces = %v, want empty", ns)
	}
	if err := store.SetK8sProtectedNamespaces([]string{"  Prod ", "kube-system", "", "prod", "STAGING"}); err != nil {
		t.Fatalf("SetK8sProtectedNamespaces: %v", err)
	}
	wantNS := []string{"prod", "kube-system", "staging"}
	if gotNS := store.GetK8sProtectedNamespaces(); !slices.Equal(gotNS, wantNS) {
		t.Fatalf("GetK8sProtectedNamespaces() = %v, want %v", gotNS, wantNS)
	}
	snap := store.Snapshot()
	snap.K8sProtectedNamespaces[0] = "mutated"
	if gotNS := store.GetK8sProtectedNamespaces(); gotNS[0] != "prod" {
		t.Fatalf("Snapshot mutated K8sProtectedNamespaces: %v", gotNS)
	}
	if snap.DefaultProvider != "gemini-cli" || snap.CustomProvider.Command != "my-cli" {
		t.Fatalf("Snapshot settings mismatch: %+v", snap)
	}

	// GetPolicy / SetPolicy / GetLayers / SetLayers / SetWorkspaceSSHGroups error & edge paths
	if _, err := store.GetPolicy("ws-missing"); err == nil {
		t.Fatal("GetPolicy(ws-missing) expected error")
	}
	if _, err := store.SetPolicy("ws-missing", DefaultPolicy()); err == nil {
		t.Fatal("SetPolicy(ws-missing) expected error")
	}
	defPol, err := store.GetPolicy(ws.ID)
	if err != nil || !defPol.EnforceSPOC {
		t.Fatalf("GetPolicy(nil policy) = %+v, %v", defPol, err)
	}
	if _, err := store.SetPolicy(ws.ID, PolicyConfig{ResponseLanguage: "en", EnforceSPOC: false}); err != nil {
		t.Fatalf("SetPolicy: %v", err)
	}
	if gotPol, err := store.GetPolicy(ws.ID); err != nil || gotPol.ResponseLanguage != "en" || !gotPol.EnforceSPOC {
		t.Fatalf("GetPolicy(set) = %+v, %v", gotPol, err)
	}

	if _, err := store.GetLayers("ws-missing"); err == nil {
		t.Fatal("GetLayers(ws-missing) expected error")
	}
	if _, err := store.SetLayers("ws-missing", nil); err == nil {
		t.Fatal("SetLayers(ws-missing) expected error")
	}
	if _, err := store.SetLayers(ws.ID, []LayerConfig{{ID: "  "}}); err == nil {
		t.Fatal("SetLayers(empty id) expected error")
	}
	if _, err := store.SetLayers(ws.ID, []LayerConfig{{ID: "a"}, {ID: "a"}}); err == nil {
		t.Fatal("SetLayers(duplicate id) expected error")
	}
	if _, err := store.SetLayers(ws.ID, []LayerConfig{{ID: "a", ContractFile: ".env"}}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("SetLayers(protected contract) = %v, want ErrProtectedPath", err)
	}
	if _, err := store.SetWorkspaceSSHGroups("ws-missing", []string{"g1"}); err == nil {
		t.Fatal("SetWorkspaceSSHGroups(ws-missing) expected error")
	}

	// SetLayers heals sibling path and fills defaults
	parent := filepath.Dir(wsDir)
	realFrontend := filepath.Join(parent, "frontend")
	if err := os.MkdirAll(realFrontend, 0o755); err != nil {
		t.Fatal(err)
	}
	savedLayers, err := store.SetLayers(ws.ID, []LayerConfig{
		{ID: "front", Role: "frontend", Path: "../acme-frontend", MaxHops: 0},
	})
	if err != nil {
		t.Fatalf("SetLayers(heal): %v", err)
	}
	if savedLayers[0].Name != "front" || savedLayers[0].MaxHops != 2 || savedLayers[0].Path != realFrontend {
		t.Fatalf("SetLayers(heal) unexpected layer: %+v (want path %q)", savedLayers[0], realFrontend)
	}
	if savedLayers[0].Triggers == nil || savedLayers[0].CanRequest == nil {
		t.Fatalf("expected non-nil Triggers/CanRequest slices: %+v", savedLayers[0])
	}
	gotLayers, err := store.GetLayers(ws.ID)
	if err != nil || len(gotLayers) != 1 || gotLayers[0].ID != "front" {
		t.Fatalf("GetLayers() = %+v, %v", gotLayers, err)
	}

	// DeleteWorkspace error + success (disk files stay intact)
	if err := store.DeleteWorkspace("ws-missing"); err == nil {
		t.Fatal("DeleteWorkspace(ws-missing) expected error")
	}
	if err := store.DeleteWorkspace(ws.ID); err != nil {
		t.Fatalf("DeleteWorkspace: %v", err)
	}
	if len(store.ListWorkspaces()) != 0 {
		t.Fatalf("expected 0 workspaces after delete")
	}
	if _, err := os.Stat(wsDir); err != nil {
		t.Fatalf("DeleteWorkspace must not remove directory on disk: %v", err)
	}
}

func TestAddSolutionWorkspaceValidationAndRollback(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	hubDir := filepath.Join(base, "hub")
	beDir := filepath.Join(base, "api")
	feDir := filepath.Join(base, "web")
	for _, d := range []string{hubDir, beDir, feDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := store.AddSolutionWorkspace("Empty", "", "", nil); err == nil {
		t.Fatal("expected error for empty layers")
	}
	if _, err := store.AddSolutionWorkspace("NoRoot", "", "", []LayerConfig{{ID: "l1", Path: "  "}}); err == nil {
		t.Fatal("expected error for empty root path")
	}
	if _, err := store.AddSolutionWorkspace("MissingRoot", "", "", []LayerConfig{{ID: "l1", Path: filepath.Join(base, "missing")}}); err == nil {
		t.Fatal("expected error for missing root path")
	}
	if _, err := store.AddSolutionWorkspace("BadLayer", "", "", []LayerConfig{
		{ID: "be", Role: "backend", Path: beDir},
		{ID: "fe", Role: "frontend", Path: filepath.Join(base, "missing-fe")},
	}); err == nil {
		t.Fatal("expected error for missing secondary layer path")
	}

	// Duplicate layer ID triggers SetLayers failure and rolls back newly created workspace
	if _, err := store.AddSolutionWorkspace("DupLayers", "", "", []LayerConfig{
		{ID: "dup", Role: "backend", Path: beDir},
		{ID: "dup", Role: "frontend", Path: feDir},
	}); err == nil {
		t.Fatal("expected error for duplicate layer IDs")
	}
	if got := store.ListWorkspaces(); len(got) != 0 {
		t.Fatalf("expected rollback to remove workspace on SetLayers failure, got %d workspaces", len(got))
	}

	// Hub layer comes first, backend second -> backend becomes primary workspace path; empty name/group/provider default
	ws, err := store.AddSolutionWorkspace("  ", "  ", "", []LayerConfig{
		{ID: "hub", Role: "orchestrator", Path: hubDir},
		{ID: "be", Role: "backend", Path: beDir},
		{ID: "docs", Role: "docs", Path: ""},
	})
	if err != nil {
		t.Fatalf("AddSolutionWorkspace: %v", err)
	}
	if ws.Path != beDir || ws.Name != "api" || ws.Group != "Solutions" || ws.DefaultProvider != "claude-code" {
		t.Fatalf("unexpected solution workspace: %+v", ws)
	}
	if ws.Layers[2].Path != beDir {
		t.Fatalf("expected empty layer path to default to root %q, got %q", beDir, ws.Layers[2].Path)
	}
}

func TestConfigJSONCorruptionAndRecovery(t *testing.T) {
	t.Run("corrupted json fails without clobbering and recovers once replaced", func(t *testing.T) {
		dataDir := t.TempDir()
		cfgPath := filepath.Join(dataDir, "config.json")
		corrupt := []byte(`{"workspaces": [broken json`)
		if err := os.WriteFile(cfgPath, corrupt, 0o600); err != nil {
			t.Fatal(err)
		}

		if _, err := NewStore(dataDir); err == nil || !strings.Contains(err.Error(), "parse config.json") {
			t.Fatalf("NewStore(corrupt) err = %v, want parse config.json", err)
		}
		// Corrupt file must remain intact for inspection/manual recovery.
		stillThere, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatalf("read config.json after failed load: %v", err)
		}
		if string(stillThere) != string(corrupt) {
			t.Fatalf("corrupt config.json was altered: got %q, want %q", string(stillThere), string(corrupt))
		}

		// Recovery step 1: removing corrupt file reinitializes fresh defaults with 0600 permissions.
		if err := os.Remove(cfgPath); err != nil {
			t.Fatal(err)
		}
		recovered, err := NewStore(dataDir)
		if err != nil {
			t.Fatalf("NewStore(after remove): %v", err)
		}
		snap := recovered.Snapshot()
		if snap.DefaultProvider != "claude-code" || len(snap.Workspaces) != 0 || len(snap.Budgets) == 0 {
			t.Fatalf("unexpected recovered defaults: %+v", snap)
		}
		if runtime.GOOS != "windows" {
			info, err := os.Stat(cfgPath)
			if err != nil {
				t.Fatal(err)
			}
			if perm := info.Mode().Perm(); perm != 0o600 {
				t.Fatalf("config.json perm = %04o, want 0600", perm)
			}
		}
	})

	t.Run("empty object json hydrates missing defaults", func(t *testing.T) {
		dataDir := t.TempDir()
		cfgPath := filepath.Join(dataDir, "config.json")
		if err := os.WriteFile(cfgPath, []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
		store, err := NewStore(dataDir)
		if err != nil {
			t.Fatalf("NewStore({}): %v", err)
		}
		snap := store.Snapshot()
		if snap.Workspaces == nil || len(snap.Workspaces) != 0 {
			t.Fatalf("Workspaces = %#v, want empty non-nil slice", snap.Workspaces)
		}
		if snap.DefaultProvider != "claude-code" {
			t.Fatalf("DefaultProvider = %q, want claude-code", snap.DefaultProvider)
		}
		if len(snap.Budgets) == 0 {
			t.Fatal("expected default budgets to be populated")
		}
	})

	t.Run("partial json keeps custom fields while filling nil collections", func(t *testing.T) {
		dataDir := t.TempDir()
		raw, err := json.Marshal(map[string]any{
			"workspaces":             nil,
			"defaultProvider":        "",
			"budgets":                nil,
			"k8sProtectedNamespaces": []string{"prod"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dataDir, "config.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		store, err := NewStore(dataDir)
		if err != nil {
			t.Fatalf("NewStore(partial): %v", err)
		}
		if ns := store.GetK8sProtectedNamespaces(); !slices.Equal(ns, []string{"prod"}) {
			t.Fatalf("lost k8sProtectedNamespaces: %v", ns)
		}
		if snap := store.Snapshot(); snap.DefaultProvider != "claude-code" || snap.Workspaces == nil || len(snap.Budgets) == 0 {
			t.Fatalf("partial json defaults not filled: %+v", snap)
		}
	})

	t.Run("config.json as directory and file as dataDir fail cleanly", func(t *testing.T) {
		dataDir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dataDir, "config.json"), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := NewStore(dataDir); err == nil {
			t.Fatal("expected error when config.json is a directory")
		}

		notADir := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(notADir, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := NewStore(notADir); err == nil {
			t.Fatal("expected error when dataDir is a regular file")
		}
	})
}

func TestEnrichWorkspaceHarnessAndMigrationMarkers(t *testing.T) {
	wsDir := t.TempDir()
	// Empty dir: no harness, no agent dir, no claude dir, no migration needed
	w := enrichWorkspace(Workspace{Path: wsDir})
	if w.HasHarness || w.HasAgentDir || w.HasClaudeDir || w.NeedsAgentMigration {
		t.Fatalf("unexpected markers on empty dir: %+v", w)
	}
	if w.Layers == nil || w.Policy == nil {
		t.Fatalf("expected non-nil default Layers and Policy: %+v", w)
	}

	// CLAUDE.md without .agent/ -> NeedsAgentMigration=true
	if err := os.WriteFile(filepath.Join(wsDir, "CLAUDE.md"), []byte("# Claude"), 0o644); err != nil {
		t.Fatal(err)
	}
	w = enrichWorkspace(Workspace{Path: wsDir, Policy: &PolicyConfig{ResponseLanguage: "en"}})
	if !w.HasClaudeDir || !w.NeedsAgentMigration || w.HasAgentDir {
		t.Fatalf("expected HasClaudeDir & NeedsAgentMigration: %+v", w)
	}
	if !w.Policy.EnforceSPOC || w.Policy.ResponseLanguage != "en" {
		t.Fatalf("expected normalized policy: %+v", w.Policy)
	}

	// Add .agent/AGENT.md -> HasHarness=true, HasAgentDir=true, NeedsAgentMigration=false
	if err := os.MkdirAll(filepath.Join(wsDir, AgentDirName), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, AgentDirName, "AGENT.md"), []byte("# Agent"), 0o644); err != nil {
		t.Fatal(err)
	}
	w = enrichWorkspace(Workspace{Path: wsDir})
	if !w.HasHarness || !w.HasAgentDir || w.NeedsAgentMigration {
		t.Fatalf("expected harness present and migration cleared: %+v", w)
	}

	// Legacy .agentsignore still triggers NeedsAgentMigration
	if err := os.WriteFile(filepath.Join(wsDir, LegacyAgentsIgnoreFileName), []byte("dist/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w = enrichWorkspace(Workspace{Path: wsDir})
	if !w.NeedsAgentMigration {
		t.Fatalf("expected legacy .agentsignore to trigger NeedsAgentMigration: %+v", w)
	}
}

func TestHarnessDocAndSubagentEdgeCases(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "missing")
	if _, err := SetupHarness(missingDir); err == nil {
		t.Fatal("SetupHarness(missing) expected error")
	}

	wsDir := t.TempDir()
	res1, err := SetupHarness(wsDir)
	if err != nil {
		t.Fatalf("SetupHarness first run: %v", err)
	}
	if len(res1.Created) == 0 {
		t.Fatal("expected created files on first SetupHarness")
	}
	// Second run must skip everything idempotently
	res2, err := SetupHarness(wsDir)
	if err != nil {
		t.Fatalf("SetupHarness second run: %v", err)
	}
	if len(res2.Created) != 0 || len(res2.Updated) != 0 || len(res2.Skipped) == 0 {
		t.Fatalf("expected second SetupHarness to skip all, got %+v", res2)
	}

	// ReadDoc prefers .agent/<name> and returns empty string when absent
	if _, err := ReadDoc(wsDir, "README.md"); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("ReadDoc(README.md) = %v, want ErrProtectedPath", err)
	}
	emptyDir := t.TempDir()
	if got, err := ReadDoc(emptyDir, "HANDOFF.md"); err != nil || got != "" {
		t.Fatalf("ReadDoc(missing file) = (%q, %v), want empty nil", got, err)
	}
	agentContracts := filepath.Join(wsDir, AgentDirName, "CONTRACTS.md")
	if err := os.WriteFile(agentContracts, []byte("# Agent Contracts"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadDoc(wsDir, "CONTRACTS.md"); err != nil || got != "# Agent Contracts" {
		t.Fatalf("ReadDoc should prefer .agent/CONTRACTS.md, got (%q, %v)", got, err)
	}

	// ListSubagents & SaveSubagent edge cases
	if list, err := ListSubagents(filepath.Join(wsDir, ".ssh")); err != nil || len(list) != 0 {
		t.Fatalf("ListSubagents(.ssh) = %v, %v", list, err)
	}
	if list, err := ListSubagents(emptyDir); err != nil || len(list) != 0 {
		t.Fatalf("ListSubagents(empty) = %v, %v", list, err)
	}
	agentsDir := filepath.Join(emptyDir, AgentDirName, "agents")
	if err := os.MkdirAll(filepath.Join(agentsDir, "dir.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentsDir, "ignore.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if list, err := ListSubagents(emptyDir); err != nil || len(list) != 0 {
		t.Fatalf("ListSubagents(no valid md) = %v, %v", list, err)
	}
	for _, bad := range []string{"", " ", ".", "..", "/", "bad..md"} {
		if err := SaveSubagent(emptyDir, bad, "x"); err == nil {
			t.Errorf("SaveSubagent(%q) expected error", bad)
		}
	}
}

func TestProjectsBlueprintEdgeCases(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ExportBlueprint("ws-missing"); err == nil {
		t.Fatal("ExportBlueprint(ws-missing) expected error")
	}

	wsDir := t.TempDir()
	ws, err := store.AddWorkspace("Single", wsDir, "Default", "claude-code")
	if err != nil {
		t.Fatal(err)
	}
	// Force nil Policy to exercise DefaultPolicy fallback in ExportBlueprint
	store.mu.Lock()
	store.cfg.Workspaces[0].Policy = nil
	store.mu.Unlock()
	bp, err := store.ExportBlueprint(ws.ID)
	if err != nil || bp.Workspace.Policy == nil || !bp.Workspace.Policy.EnforceSPOC {
		t.Fatalf("ExportBlueprint(nil policy) = %+v, %v", bp, err)
	}

	// UpdateWorkspaceMeta ignores blank group
	blankGroup := "   "
	gotMeta, err := store.UpdateWorkspaceMeta(ws.ID, ProjectMetaPatch{Group: &blankGroup})
	if err != nil || gotMeta.Group != "Default" {
		t.Fatalf("UpdateWorkspaceMeta blank group changed group: %+v, %v", gotMeta, err)
	}

	// SaveBackupSnapshot edge cases (invalid IDs + default schema/timestamp)
	for _, badID := range []string{"", "  ", ".", "..", "a/b"} {
		if _, err := store.SaveBackupSnapshot(badID, ProjectBlueprint{}); err == nil {
			t.Errorf("SaveBackupSnapshot(%q) expected error", badID)
		}
	}
	snapPath, err := store.SaveBackupSnapshot("ws-defaults", ProjectBlueprint{
		Workspace: ProjectBlueprintWorkspace{Name: "D", Path: wsDir},
	})
	if err != nil {
		t.Fatalf("SaveBackupSnapshot: %v", err)
	}
	raw, err := os.ReadFile(snapPath)
	if err != nil {
		t.Fatal(err)
	}
	var decoded ProjectBlueprint
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.SchemaVersion != ProjectBlueprintSchemaVersion || decoded.ExportedAt.IsZero() {
		t.Fatalf("expected default SchemaVersion and ExportedAt, got %+v", decoded)
	}

	// ImportBlueprint error branches & defaults
	if _, err := store.ImportBlueprint(ProjectBlueprint{}); err == nil {
		t.Fatal("expected error for empty blueprint path")
	}
	notDir := filepath.Join(wsDir, "file.txt")
	if err := os.WriteFile(notDir, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ImportBlueprint(ProjectBlueprint{Workspace: ProjectBlueprintWorkspace{Path: notDir}}); err == nil {
		t.Fatal("expected error for file path")
	}
	if _, err := store.ImportBlueprint(ProjectBlueprint{Workspace: ProjectBlueprintWorkspace{Path: filepath.Join(wsDir, "missing")}}); err == nil {
		t.Fatal("expected error for missing path")
	}
	if _, err := store.ImportBlueprint(ProjectBlueprint{Workspace: ProjectBlueprintWorkspace{Path: wsDir, Layers: []LayerConfig{{ID: ""}}}}); err == nil {
		t.Fatal("expected error for empty layer id")
	}
	if _, err := store.ImportBlueprint(ProjectBlueprint{Workspace: ProjectBlueprintWorkspace{Path: wsDir, Layers: []LayerConfig{{ID: "x"}, {ID: "x"}}}}); err == nil {
		t.Fatal("expected error for duplicate layer id")
	}
	if _, err := store.ImportBlueprint(ProjectBlueprint{Workspace: ProjectBlueprintWorkspace{Path: wsDir, Layers: []LayerConfig{{ID: "f", Path: "file.txt"}}}}); err == nil {
		t.Fatal("expected error for relative layer path pointing to file")
	}
	if _, err := store.ImportBlueprint(ProjectBlueprint{Workspace: ProjectBlueprintWorkspace{Path: wsDir, Layers: []LayerConfig{{ID: "f", Path: notDir}}}}); err == nil {
		t.Fatal("expected error for absolute layer path pointing to file")
	}

	// Import single-repo with blank name/group/policy and fallback from Layers[0].Path
	subDir := filepath.Join(wsDir, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	importedSingle, err := store.ImportBlueprint(ProjectBlueprint{
		Workspace: ProjectBlueprintWorkspace{Path: subDir},
	})
	if err != nil {
		t.Fatalf("ImportBlueprint single defaults: %v", err)
	}
	if importedSingle.Name != "sub" || importedSingle.Group != "Default" || importedSingle.Policy == nil {
		t.Fatalf("unexpected imported single workspace: %+v", importedSingle)
	}

	importedFromLayer, err := store.ImportBlueprint(ProjectBlueprint{
		Workspace: ProjectBlueprintWorkspace{
			Layers: []LayerConfig{
				{ID: "l1", Path: wsDir, Triggers: []string{" l2 ", "l2"}, CanRequest: []string{" "}},
				{ID: "l2", Path: "nonexistent-rel"},
				{ID: "l3", Path: ""},
			},
		},
	})
	if err != nil {
		t.Fatalf("ImportBlueprint fallback root from layer[0]: %v", err)
	}
	if importedFromLayer.Group != "Solutions" || importedFromLayer.Layers[1].Path != "nonexistent-rel" || importedFromLayer.Layers[2].Path != wsDir {
		t.Fatalf("unexpected imported solution workspace: %+v", importedFromLayer)
	}
	if !slices.Equal(importedFromLayer.Layers[0].Triggers, []string{"l2"}) || len(importedFromLayer.Layers[0].CanRequest) != 0 {
		t.Fatalf("layer slices not cleaned: %+v", importedFromLayer.Layers[0])
	}
}

func TestResolveLayerPathAdditionalEdgeCases(t *testing.T) {
	if got := ResolveLayerPath("/tmp/base", ""); got != "/tmp/base" {
		t.Fatalf("empty rawPath = %q, want /tmp/base", got)
	}
	if got := ResolveLayerPath("/tmp/base", "/tmp/base/.env"); got != "/tmp/base/.env" {
		t.Fatalf("protected path should return unchanged, got %q", got)
	}
	if got := ResolveLayerPath("/tmp/base", "/"); got != "/" {
		t.Fatalf("root path should return unchanged, got %q", got)
	}

	// Compound names, 2-letter ui guard, and tech stack bonuses
	root := t.TempDir()
	baseDir := filepath.Join(root, "core")
	buildDir := filepath.Join(root, "rebuild") // must NOT match 2-letter "ui"
	uiDir := filepath.Join(root, "zenitui")    // matches suffix "ui"
	workerDir := filepath.Join(root, "jobqueue")
	nodeDir := filepath.Join(root, "agent-svc")
	for _, d := range []string{baseDir, buildDir, uiDir, workerDir, nodeDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(uiDir, "package.json"), []byte("{}"), 0o644)
	_ = os.MkdirAll(filepath.Join(workerDir, ".git"), 0o755)
	_ = os.WriteFile(filepath.Join(workerDir, "Cargo.toml"), []byte("[package]\n"), 0o644)
	_ = os.WriteFile(filepath.Join(nodeDir, "go.mod"), []byte("module agent\n"), 0o644)

	if got := ResolveLayerPath(baseDir, "../appuilib", "ui-lib"); got != uiDir {
		t.Fatalf("ui-lib compound match = %q, want %q", got, uiDir)
	}
	if got := ResolveLayerPath(baseDir, "../my-worker", "worker"); got != workerDir {
		t.Fatalf("worker alias match = %q, want %q", got, workerDir)
	}
	if got := ResolveLayerPath(baseDir, "../nodedaemon", "daemon"); got != nodeDir {
		t.Fatalf("daemon alias match = %q, want %q", got, nodeDir)
	}

	// Ambiguous matches return exact missing path unchanged
	ambigRoot := t.TempDir()
	ambigBase := filepath.Join(ambigRoot, "base")
	for _, name := range []string{"base", "app-web", "app-panel"} {
		if err := os.MkdirAll(filepath.Join(ambigRoot, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	wantMissing := filepath.Join(ambigRoot, "missing-frontend")
	if got := ResolveLayerPath(ambigBase, "../missing-frontend", "frontend"); got != wantMissing {
		t.Fatalf("ambiguous match should return missing path %q, got %q", wantMissing, got)
	}

	// scoreCandidateForRole 2-letter guard check directly
	if score := scoreCandidateForRole("rebuild", buildDir, "ui-lib", []string{"ui"}); score != 0 {
		t.Fatalf("expected 0 score for 'rebuild' against 'ui', got %d", score)
	}
	if score := scoreCandidateForRole("zenitui", uiDir, "ui-lib", []string{"ui"}); score <= 0 {
		t.Fatalf("expected positive score for 'zenitui' against 'ui', got %d", score)
	}
}

func TestConfigAndMigrationSecurityHardening(t *testing.T) {
	base := t.TempDir()
	realRepo := filepath.Join(base, "real-repo")
	outsideDir := filepath.Join(base, "outside")
	protectedDir := filepath.Join(base, ".zenit-ops")
	for _, d := range []string{realRepo, outsideDir, protectedDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	secretFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(secretFile, []byte("TOP-SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// NUL byte rejected in AddWorkspace & AddSolutionWorkspace
	if _, err := store.AddWorkspace("Nul", realRepo+"\x00bad", "", ""); err == nil || !strings.Contains(err.Error(), "NUL") {
		t.Fatalf("AddWorkspace(NUL) err = %v, want NUL error", err)
	}
	if _, err := store.AddSolutionWorkspace("SolNul", "", "", []LayerConfig{{ID: "l1", Path: realRepo + "\x00bad"}}); err == nil || !strings.Contains(err.Error(), "NUL") {
		t.Fatalf("AddSolutionWorkspace(root NUL) err = %v, want NUL error", err)
	}
	if _, err := store.AddSolutionWorkspace("SolLayerNul", "", "", []LayerConfig{
		{ID: "backend", Role: "backend", Path: realRepo},
		{ID: "l2", Path: realRepo + "\x00bad"},
	}); err == nil || !strings.Contains(err.Error(), "NUL") {
		t.Fatalf("AddSolutionWorkspace(layer NUL) err = %v, want NUL error", err)
	}

	// Protected root/layer paths rejected directly
	if _, err := store.AddSolutionWorkspace("SolProtRoot", "", "", []LayerConfig{{ID: "l1", Path: protectedDir}}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("AddSolutionWorkspace(protected root) err = %v, want ErrProtectedPath", err)
	}
	if _, err := store.AddSolutionWorkspace("SolProtLayer", "", "", []LayerConfig{
		{ID: "backend", Role: "backend", Path: realRepo},
		{ID: "l2", Path: protectedDir},
	}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("AddSolutionWorkspace(protected layer) err = %v, want ErrProtectedPath", err)
	}

	// pathExists guards empty/whitespace/NUL paths
	for _, bad := range []string{"", "   ", realRepo + "\x00x"} {
		if pathExists(bad) {
			t.Errorf("pathExists(%q) = true, want false", bad)
		}
	}

	// enrichWorkspace clears stale true flags for empty, NUL, protected, or missing paths
	stale := Workspace{HasHarness: true, HasAgentDir: true, HasClaudeDir: true, NeedsAgentMigration: true}
	for _, bad := range []string{"", "   ", realRepo + "\x00x", protectedDir, filepath.Join(base, "missing-dir")} {
		stale.Path = bad
		got := enrichWorkspace(stale)
		if got.HasHarness || got.HasAgentDir || got.HasClaudeDir || got.NeedsAgentMigration {
			t.Errorf("enrichWorkspace(%q) kept stale flags: %+v", bad, got)
		}
	}

	// EnsureAgentDirMigrated & ensureLegacyAgentsDirMigrated skip empty, protected, missing
	var nilStore *Store
	if got := nilStore.MigrateAllWorkspaces(); got != 0 {
		t.Fatalf("nil Store.MigrateAllWorkspaces() = %d, want 0", got)
	}
	for _, fn := range []func(string) AgentMigrationResult{EnsureAgentDirMigrated, ensureLegacyAgentsDirMigrated} {
		if res := fn(""); res.Changed {
			t.Errorf("expected unchanged for empty path, got %+v", res)
		}
		if res := fn(protectedDir); res.Changed {
			t.Errorf("expected unchanged for protected path, got %+v", res)
		}
		if res := fn(filepath.Join(base, "missing-dir")); res.Changed {
			t.Errorf("expected unchanged for missing path, got %+v", res)
		}
	}

	// MigrateAgentDir rejects NUL, protected, missing, and regular file
	if _, err := MigrateAgentDir(realRepo+"\x00bad", DefaultAgentMigrationOptions()); err == nil {
		t.Fatal("MigrateAgentDir(NUL) expected error")
	}
	if _, err := MigrateAgentDir(protectedDir, DefaultAgentMigrationOptions()); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("MigrateAgentDir(protected) = %v, want ErrProtectedPath", err)
	}
	if _, err := MigrateAgentDir(filepath.Join(base, "missing-dir"), DefaultAgentMigrationOptions()); err == nil {
		t.Fatal("MigrateAgentDir(missing) expected error")
	}
	if _, err := MigrateAgentDir(secretFile, DefaultAgentMigrationOptions()); err == nil {
		t.Fatal("MigrateAgentDir(file) expected error")
	}

	if runtime.GOOS == "windows" {
		return
	}

	// Symlink to valid repo is canonicalized on AddWorkspace and caught as duplicate
	validLink := filepath.Join(base, "repo-link")
	if err := os.Symlink(realRepo, validLink); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	ws, err := store.AddWorkspace("Canon", validLink, "Core", "")
	if err != nil {
		t.Fatalf("AddWorkspace(valid symlink): %v", err)
	}
	canonReal, err := filepath.EvalSymlinks(realRepo)
	if err != nil {
		t.Fatal(err)
	}
	if ws.Path != filepath.Clean(canonReal) {
		t.Fatalf("ws.Path = %q, want canonical %q", ws.Path, canonReal)
	}
	if _, err := store.AddWorkspace("DupReal", realRepo, "Core", ""); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected duplicate error when adding canonical path after symlink, got %v", err)
	}

	// Dangling symlink fails closed in AddWorkspace and MigrateAgentDir
	dangling := filepath.Join(base, "dangling")
	if err := os.Symlink(filepath.Join(base, "nope"), dangling); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace("Dangling", dangling, "", ""); err == nil || !strings.Contains(err.Error(), "not accessible") {
		t.Fatalf("AddWorkspace(dangling) = %v, want not accessible", err)
	}
	if _, err := MigrateAgentDir(dangling, DefaultAgentMigrationOptions()); err == nil {
		t.Fatal("MigrateAgentDir(dangling) expected error")
	}

	// Symlink to protected dir is rejected by MigrateAgentDir and ignored by Ensure/enrich
	linkToProtected := filepath.Join(base, "link-zenit")
	if err := os.Symlink(protectedDir, linkToProtected); err != nil {
		t.Fatal(err)
	}
	if _, err := MigrateAgentDir(linkToProtected, DefaultAgentMigrationOptions()); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("MigrateAgentDir(symlink -> .zenit-ops) = %v, want ErrProtectedPath", err)
	}
	if res := EnsureAgentDirMigrated(linkToProtected); res.Changed {
		t.Fatalf("EnsureAgentDirMigrated(symlink -> .zenit-ops) should not run: %+v", res)
	}
	if res := ensureLegacyAgentsDirMigrated(linkToProtected); res.Changed {
		t.Fatalf("ensureLegacyAgentsDirMigrated(symlink -> .zenit-ops) should not run: %+v", res)
	}
	if got := enrichWorkspace(Workspace{Path: linkToProtected, HasAgentDir: true}); got.HasAgentDir {
		t.Fatalf("enrichWorkspace(symlink -> .zenit-ops) should clear flags: %+v", got)
	}

	// enrichWorkspace via os.OpenRoot ignores escaping .agent symlink
	escWS := filepath.Join(base, "esc-ws")
	if err := os.MkdirAll(escWS, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(escWS, AgentDirName)); err != nil {
		t.Fatal(err)
	}
	if got := enrichWorkspace(Workspace{Path: escWS}); got.HasAgentDir {
		t.Fatalf("enrichWorkspace should reject escaping .agent symlink: %+v", got)
	}

	// MigrateAgentDir skips symlinks inside .agents/, .agentsignore, .agent/, CLAUDE.md, and .claude/
	migWS := filepath.Join(base, "mig-ws")
	for _, d := range []string{
		filepath.Join(migWS, LegacyAgentsDirName, "rules"),
		filepath.Join(migWS, AgentDirName, "rules"),
		filepath.Join(migWS, ".claude", "agents"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Symlink(secretFile, filepath.Join(migWS, LegacyAgentsDirName, "rules", "leak.md"))
	_ = os.Symlink(secretFile, filepath.Join(migWS, AgentDirName, "rules", "target-link.md"))
	_ = os.WriteFile(filepath.Join(migWS, LegacyAgentsDirName, "rules", "target-link.md"), []byte("x"), 0o644)
	_ = os.Symlink(secretFile, filepath.Join(migWS, LegacyAgentsIgnoreFileName))
	_ = os.Symlink(secretFile, filepath.Join(migWS, "CLAUDE.md"))
	_ = os.Symlink(secretFile, filepath.Join(migWS, ".claude", "settings.json"))
	_ = os.Symlink(secretFile, filepath.Join(migWS, ".claude", "agents", "leak.md"))
	_ = os.Symlink(secretFile, filepath.Join(migWS, AgentDirName, "mcp.json"))

	// Also test target .agentignore symlink directly
	ignWS := filepath.Join(base, "ign-ws")
	if err := os.MkdirAll(ignWS, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(ignWS, LegacyAgentsIgnoreFileName), []byte("dist/\n"), 0o644)
	_ = os.Symlink(secretFile, filepath.Join(ignWS, AgentIgnoreFileName))
	ignRes, err := MigrateAgentDir(ignWS, DefaultAgentMigrationOptions())
	if err != nil {
		t.Fatalf("MigrateAgentDir(ignWS): %v", err)
	}
	if len(ignRes.Skipped) == 0 {
		t.Fatalf("expected symlinked .agentignore to be skipped: %+v", ignRes)
	}

	res, err := MigrateAgentDir(migWS, DefaultAgentMigrationOptions())
	if err != nil {
		t.Fatalf("MigrateAgentDir(migWS): %v", err)
	}
	if pathExists(filepath.Join(migWS, AgentDirName, "rules", "leak.md")) {
		t.Fatal("symlinked .agents/rules/leak.md must not be copied")
	}
	if pathExists(filepath.Join(migWS, AgentDirName, "rules", "05-imported-instructions.md")) {
		t.Fatal("symlinked CLAUDE.md must not be imported")
	}
	if pathExists(filepath.Join(migWS, AgentDirName, "agents", "leak.md")) {
		t.Fatal("symlinked .claude/agents/leak.md must not be imported")
	}
	if len(res.Skipped) < 2 {
		t.Fatalf("expected skipped entries for symlinks, got %+v", res.Skipped)
	}

	// Direct symlinked target mcp.json and symlinked .claude dir
	mcpWS := filepath.Join(base, "mcp-ws")
	if err := os.MkdirAll(filepath.Join(mcpWS, AgentDirName), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(secretFile, filepath.Join(mcpWS, AgentDirName, "mcp.json"))
	var mcpRes AgentMigrationResult
	mergeMCPServersIntoAgent(filepath.Join(mcpWS, AgentDirName, "mcp.json"), map[string]any{"srv": map[string]any{"command": "x"}}, DefaultAgentMigrationOptions(), &mcpRes)
	if len(mcpRes.Skipped) != 1 {
		t.Fatalf("expected skipped symlinked mcp.json, got %+v", mcpRes)
	}
	if err := migrateIgnoreFile(filepath.Join(mcpWS, "missing-ignore"), filepath.Join(mcpWS, AgentIgnoreFileName), DefaultAgentMigrationOptions(), &mcpRes); err != nil {
		t.Fatalf("migrateIgnoreFile missing should return nil, got %v", err)
	}
	_ = os.Symlink(outsideDir, filepath.Join(mcpWS, ".claude"))
	if err := importClaudeIntoAgentDir(mcpWS, filepath.Join(mcpWS, AgentDirName), DefaultAgentMigrationOptions(), &mcpRes); err != nil {
		t.Fatalf("importClaudeIntoAgentDir symlink .claude: %v", err)
	}
	importMarkdownSubdir(filepath.Join(mcpWS, "missing"), filepath.Join(mcpWS, AgentDirName, "rules"), "", DefaultAgentMigrationOptions(), &mcpRes)
}

func TestAgentDirAndMigrationErrorBranches(t *testing.T) {
	if got := AgentDir(""); got != "" {
		t.Fatalf("AgentDir(\"\") = %q, want empty", got)
	}
	if got := AgentDir("   "); got != "" {
		t.Fatalf("AgentDir(blank) = %q, want empty", got)
	}
	if got := AgentDir("/tmp/demo"); got != filepath.Join("/tmp/demo", AgentDirName) {
		t.Fatalf("AgentDir(/tmp/demo) = %q", got)
	}

	wsDir := t.TempDir()
	// Duplicate identical file in .agents/ and .agent/ with DryRun=true records RemovedLegacy without deleting
	legFile := filepath.Join(wsDir, LegacyAgentsDirName, "rules", "dup.md")
	tgtFile := filepath.Join(wsDir, AgentDirName, "rules", "dup.md")
	if err := os.MkdirAll(filepath.Dir(legFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(tgtFile), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(legFile, []byte("same\n"), 0o644)
	_ = os.WriteFile(tgtFile, []byte("same\n"), 0o644)
	opts := DefaultAgentMigrationOptions()
	opts.DryRun = true
	res, err := MigrateAgentDir(wsDir, opts)
	if err != nil {
		t.Fatalf("MigrateAgentDir dry-run: %v", err)
	}
	if !slices.Contains(res.RemovedLegacy, ".agents/rules/dup.md") {
		t.Fatalf("expected dry-run RemovedLegacy duplicate, got %+v", res)
	}
	if !pathExists(legFile) {
		t.Fatal("dry-run must not remove legacy file")
	}

	// importMarkdownSubdir skips dirs, non-.md, existing targets, and empty files
	srcDir := filepath.Join(wsDir, "src-md")
	dstDir := filepath.Join(wsDir, AgentDirName, "rules")
	_ = os.MkdirAll(filepath.Join(srcDir, "subdir.md"), 0o755)
	_ = os.WriteFile(filepath.Join(srcDir, "note.txt"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "empty.md"), []byte("   \n"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "exists.md"), []byte("new"), 0o644)
	_ = os.WriteFile(filepath.Join(dstDir, "exists.md"), []byte("old"), 0o644)
	var impRes AgentMigrationResult
	importMarkdownSubdir(srcDir, dstDir, "", DefaultAgentMigrationOptions(), &impRes)
	if len(impRes.ClaudeImported) != 0 {
		t.Fatalf("expected no imports, got %+v", impRes.ClaudeImported)
	}

	// mergeMCPServersIntoAgent initializes missing mcpServers map
	mcpPath := filepath.Join(wsDir, AgentDirName, "mcp.json")
	_ = os.WriteFile(mcpPath, []byte(`{"version":1}`), 0o644)
	mergeMCPServersIntoAgent(mcpPath, map[string]any{"alpha": map[string]any{"command": "echo"}}, DefaultAgentMigrationOptions(), &impRes)
	if len(impRes.ClaudeImported) != 1 {
		t.Fatalf("expected 1 mcp import, got %+v", impRes.ClaudeImported)
	}
	// Second merge with identical key is a no-op
	mergeMCPServersIntoAgent(mcpPath, map[string]any{"alpha": map[string]any{"command": "echo"}}, DefaultAgentMigrationOptions(), &impRes)
	if len(impRes.ClaudeImported) != 1 {
		t.Fatalf("expected no duplicate mcp import, got %+v", impRes.ClaudeImported)
	}
}

func TestSubagentsAndCatalogCoverage(t *testing.T) {
	cats := SubagentCategories()
	if len(cats) != 9 || cats[0] != CategorySecurity {
		t.Fatalf("unexpected SubagentCategories(): %v", cats)
	}
	if _, ok := LookupBuiltinSubagentTemplate("does-not-exist"); ok {
		t.Fatal("expected unknown template lookup to fail")
	}

	// RenderSubagentMarkdown fallback branches (empty ID -> Name, empty Body -> Title/ID + Description, Worktree=true)
	rendered := RenderSubagentMarkdown(SubagentSpec{
		Name:        "My Helper.MD",
		Title:       "My Helper",
		Description: "Helps with tasks.",
		Worktree:    true,
	})
	if !strings.Contains(rendered, "id: my-helper") || !strings.Contains(rendered, "# My Helper") || !strings.Contains(rendered, "Helps with tasks.") {
		t.Fatalf("unexpected RenderSubagentMarkdown output:\n%s", rendered)
	}
	renderedNoTitle := RenderSubagentMarkdown(SubagentSpec{ID: "bare-agent"})
	if !strings.Contains(renderedNoTitle, "# bare-agent") {
		t.Fatalf("expected ID heading fallback, got:\n%s", renderedNoTitle)
	}

	// splitYAMLFrontmatter BOM + EOF closing delimiter + unclosed delimiter
	fm, body, ok := splitYAMLFrontmatter("\ufeff---\nid: a\n---")
	if !ok || fm != "id: a" || body != "" {
		t.Fatalf("splitYAMLFrontmatter EOF = (%q, %q, %v)", fm, body, ok)
	}
	if _, _, ok := splitYAMLFrontmatter("---\nid: a\nno-close"); ok {
		t.Fatal("expected unclosed frontmatter to return ok=false")
	}
	if h := extractMarkdownHeading("plain text only", "Fallback"); h != "Fallback" {
		t.Fatalf("extractMarkdownHeading fallback = %q, want Fallback", h)
	}

	// Normalization & inference helper branches
	if got := normalizeSubagentID(" My.Agent Name! "); got != "my-agent-name" {
		t.Fatalf("normalizeSubagentID = %q", got)
	}
	if normalizeTier("unknown") != "" || normalizeAccess("unknown") != "" || normalizeSubagentCategory("unknown") != "" {
		t.Fatal("expected empty string for unknown tier/access/category")
	}
	catCases := map[string]string{
		"sec-check":   CategorySecurity,
		"perf-tuned":  CategoryPerformance,
		"ui-polish":   CategoryUI,
		"api-design":  CategoryAPI,
		"qa-runner":   CategoryTesting,
		"k8s-ops":     CategoryDevOps,
		"refactor-go": CategoryQuality,
		"planner-x":   CategoryArchitecture,
		"golang-dev":  CategoryEngineering,
	}
	for id, want := range catCases {
		if got := inferSubagentCategory(id, ""); got != want {
			t.Errorf("inferSubagentCategory(%q) = %q, want %q", id, got, want)
		}
	}
	for _, cat := range cats {
		if icon := inferSubagentIcon(cat); icon == "" {
			t.Errorf("inferSubagentIcon(%q) returned empty", cat)
		}
	}
	tierCases := map[string]string{
		"orchestrator": TierOrchestrator,
		"planner":      TierPlanner,
		"code-review":  TierReviewer,
		"qa-tester":    TierVerifier,
		"worker":       TierBuilder,
	}
	for id, want := range tierCases {
		if got := inferSubagentTier(id); got != want {
			t.Errorf("inferSubagentTier(%q) = %q, want %q", id, got, want)
		}
	}

	wsDir := t.TempDir()
	// SaveSubagentSpec errors & fallbacks
	if _, err := SaveSubagentSpec("", SubagentSpec{ID: "a"}); !errors.Is(err, ErrInvalidSubagent) {
		t.Fatalf("SaveSubagentSpec(empty ws) = %v", err)
	}
	if _, err := SaveSubagentSpec(filepath.Join(wsDir, ".ssh"), SubagentSpec{ID: "a"}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("SaveSubagentSpec(protected ws) = %v", err)
	}
	if _, err := SaveSubagentSpec(wsDir, SubagentSpec{ID: "../evil"}); !errors.Is(err, ErrInvalidSubagent) {
		t.Fatalf("SaveSubagentSpec(traversal) = %v", err)
	}
	if _, err := SaveSubagentSpec(wsDir, SubagentSpec{ID: "config.json"}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("SaveSubagentSpec(config.json) = %v", err)
	}
	if _, err := SaveSubagentSpec(wsDir, SubagentSpec{ID: "!!!"}); !errors.Is(err, ErrInvalidSubagent) {
		t.Fatalf("SaveSubagentSpec(empty norm id) = %v", err)
	}
	// Fallback from empty ID to Title
	saved, err := SaveSubagentSpec(wsDir, SubagentSpec{Title: "Custom Specialist", Access: AccessReadOnly, AllowedMCPTools: []string{"zenit_status"}})
	if err != nil || saved.ID != "custom-specialist" {
		t.Fatalf("SaveSubagentSpec(title fallback) = (%+v, %v)", saved, err)
	}

	// DeleteSubagentSpec errors + frontmatter ID mismatch fallback
	if err := DeleteSubagentSpec("", "x"); !errors.Is(err, ErrInvalidSubagent) {
		t.Fatalf("DeleteSubagentSpec(empty) = %v", err)
	}
	if err := DeleteSubagentSpec(wsDir, ".env"); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("DeleteSubagentSpec(.env) = %v", err)
	}
	if err := DeleteSubagentSpec(wsDir, "../x"); !errors.Is(err, ErrInvalidSubagent) {
		t.Fatalf("DeleteSubagentSpec(traversal) = %v", err)
	}
	if err := DeleteSubagentSpec(wsDir, "nonexistent"); !errors.Is(err, ErrSubagentNotFound) {
		t.Fatalf("DeleteSubagentSpec(nonexistent) = %v", err)
	}
	mismatchFile := filepath.Join(wsDir, AgentDirName, "agents", "alias-file.md")
	_ = os.WriteFile(mismatchFile, []byte("---\nid: hidden-id\n---\n# Hidden\n"), 0o644)
	if err := DeleteSubagentSpec(wsDir, "hidden-id"); err != nil {
		t.Fatalf("DeleteSubagentSpec(frontmatter mismatch): %v", err)
	}
	if pathExists(mismatchFile) {
		t.Fatal("expected alias-file.md to be deleted via frontmatter ID match")
	}

	// InstallSubagentTemplate & InstallSubagentBundle branches
	if _, err := InstallSubagentTemplate("", "security-auditor", false); !errors.Is(err, ErrInvalidSubagent) {
		t.Fatalf("InstallSubagentTemplate(empty ws) = %v", err)
	}
	if _, err := InstallSubagentTemplate(filepath.Join(wsDir, ".git"), "security-auditor", false); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("InstallSubagentTemplate(protected ws) = %v", err)
	}
	if _, err := InstallSubagentTemplate(wsDir, "unknown-tpl", false); !errors.Is(err, ErrSubagentTemplateNotFound) {
		t.Fatalf("InstallSubagentTemplate(unknown) = %v", err)
	}
	if _, err := InstallSubagentBundle("", []string{"all"}, false); !errors.Is(err, ErrInvalidSubagent) {
		t.Fatalf("InstallSubagentBundle(empty ws) = %v", err)
	}
	if _, err := InstallSubagentBundle(filepath.Join(wsDir, ".git"), []string{"all"}, false); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("InstallSubagentBundle(protected ws) = %v", err)
	}
	if got, err := InstallSubagentBundle(wsDir, nil, false); err != nil || len(got) != 0 {
		t.Fatalf("InstallSubagentBundle(nil) = (%v, %v)", got, err)
	}
	if _, err := InstallSubagentBundle(wsDir, []string{"  ", "bad-tpl"}, false); !errors.Is(err, ErrSubagentTemplateNotFound) {
		t.Fatalf("InstallSubagentBundle(unknown) = %v", err)
	}
	if _, err := InstallSubagentBundle(wsDir, []string{"", "recommended"}, false); err != nil {
		t.Fatalf("InstallSubagentBundle(recommended): %v", err)
	}
	if _, err := InstallSubagentTemplate(wsDir, "security-auditor", false); !errors.Is(err, ErrSubagentExists) {
		t.Fatalf("expected ErrSubagentExists on duplicate install")
	}
	if _, err := InstallSubagentBundle(wsDir, []string{"all"}, false); err != nil {
		t.Fatalf("InstallSubagentBundle(all): %v", err)
	}

	// LoadSubagent & ResolveDefaultSubagentForRole branches
	if _, ok := LoadSubagent("", "x"); ok {
		t.Fatal("LoadSubagent(empty) should return false")
	}
	if _, ok := LoadSubagent(t.TempDir(), "x"); ok {
		t.Fatal("LoadSubagent(empty dir) should return false")
	}
	roles := []string{"master", "architect", "security", "quality", "performance", "ui", "api", "test", "devops", "refactor", "backend", "frontend", "qa-browser", "reviewer", "verifier", "custom-specialist"}
	for _, r := range roles {
		if _, ok := ResolveDefaultSubagentForRole(wsDir, r); !ok {
			t.Errorf("ResolveDefaultSubagentForRole(%q) expected match after installing full catalog", r)
		}
	}
	if _, ok := ResolveDefaultSubagentForRole(t.TempDir(), "unknown-role"); ok {
		t.Fatal("expected unknown role in empty dir to return false")
	}

	// RenderSubagentPromptBlock with rules filtering, 10-zenit-ops-policies skip, empty rule skip, and truncation
	_ = SaveRuleFile(wsDir, "00-core.md", "# Core\nAlways follow.")
	_ = SaveRuleFile(wsDir, "10-zenit-ops-policies.md", "# Auto policy")
	_ = SaveRuleFile(wsDir, "20-empty.md", "   \n")
	_ = SaveRuleFile(wsDir, "30-long.md", strings.Repeat("Rule line content. ", 40))
	block := RenderSubagentPromptBlock(wsDir, SubagentSpec{
		ID:              "audit",
		Tier:            TierVerifier,
		Access:          AccessReadOnly,
		AllowedMCPTools: []string{"zenit_status"},
		Rules:           []string{"", "30-long"},
		Body:            "Check security.",
	}, 260)
	if !strings.Contains(block, "STRICT READ-ONLY MODE") || !strings.Contains(block, "Empfohlene/erlaubte MCP-Tools") || !strings.Contains(block, "... [Regel gekürzt]") || strings.Contains(block, "10-zenit-ops-policies.md") {
		t.Fatalf("unexpected RenderSubagentPromptBlock output:\n%s", block)
	}
}

func TestDXStoreMemoryAndPathResolveCoverage(t *testing.T) {
	// DXStore nil-receiver guards
	var nilDX *DXStore
	if got, want := nilDX.ListTemplates(""), builtinDXTemplates(); len(got) != len(want) || len(got) == 0 {
		t.Fatalf("nil ListTemplates len = %d, want %d built-in templates", len(got), len(want))
	}
	if _, err := nilDX.UpsertTemplate(SavedTemplate{Title: "x"}); err == nil {
		t.Fatal("nil UpsertTemplate expected error")
	}
	if err := nilDX.DeleteTemplate("x"); err == nil {
		t.Fatal("nil DeleteTemplate expected error")
	}
	if got := nilDX.ListFavorites(); len(got) != 0 {
		t.Fatalf("nil ListFavorites = %v", got)
	}
	if _, err := nilDX.AddFavorite(UserFavorite{Label: "x"}); err == nil {
		t.Fatal("nil AddFavorite expected error")
	}
	if err := nilDX.RemoveFavorite("x"); err == nil {
		t.Fatal("nil RemoveFavorite expected error")
	}
	if got := nilDX.ListRecents(5); len(got) != 0 {
		t.Fatalf("nil ListRecents = %v", got)
	}
	if _, err := nilDX.RecordRecent(UserRecent{Label: "x"}); err == nil {
		t.Fatal("nil RecordRecent expected error")
	}

	// DXStore in-memory empty path + validation + syncFromDiskLocked edge cases
	memDX := &DXStore{}
	memDX.syncFromDiskLocked()
	if err := memDX.saveLocked(); err != nil {
		t.Fatalf("in-memory saveLocked: %v", err)
	}
	if _, err := memDX.UpsertTemplate(SavedTemplate{ID: "custom-explicit", Title: "Explicit", Kind: TemplateKindSnippet, Prompt: "x"}); err != nil {
		t.Fatalf("UpsertTemplate explicit id: %v", err)
	}
	if _, err := memDX.UpsertTemplate(SavedTemplate{ID: "custom-explicit", Title: "Explicit 2", Kind: TemplateKindSnippet, Prompt: "y"}); err != nil {
		t.Fatalf("UpsertTemplate update explicit id: %v", err)
	}
	if err := memDX.DeleteTemplate(""); err == nil {
		t.Fatal("DeleteTemplate(empty) expected error")
	}
	if err := memDX.DeleteTemplate("missing"); !errors.Is(err, ErrDXItemNotFound) {
		t.Fatalf("DeleteTemplate(missing) = %v", err)
	}
	if _, err := memDX.AddFavorite(UserFavorite{Kind: "bogus", Label: "X"}); err == nil {
		t.Fatal("AddFavorite(invalid kind) expected error")
	}
	fav, err := memDX.AddFavorite(UserFavorite{ID: "fav-explicit", Label: "Fav"})
	if err != nil {
		t.Fatalf("AddFavorite: %v", err)
	}
	if _, err := memDX.AddFavorite(UserFavorite{ID: fav.ID, Label: "Fav Updated"}); err != nil {
		t.Fatalf("AddFavorite update by ID: %v", err)
	}
	if err := memDX.RemoveFavorite(""); err == nil {
		t.Fatal("RemoveFavorite(empty) expected error")
	}
	if err := memDX.RemoveFavorite("missing"); !errors.Is(err, ErrDXItemNotFound) {
		t.Fatalf("RemoveFavorite(missing) = %v", err)
	}
	if _, err := memDX.RecordRecent(UserRecent{}); err == nil {
		t.Fatal("RecordRecent(empty) expected error")
	}
	if _, err := memDX.RecordRecent(UserRecent{Route: "/cockpit"}); err != nil {
		t.Fatalf("RecordRecent(route fallback): %v", err)
	}

	// Corrupt JSON and oversized recents array loaded by syncFromDiskLocked
	dxDir := t.TempDir()
	dxFile := filepath.Join(dxDir, "dx_state.json")
	_ = os.WriteFile(dxFile, []byte("{bad"), 0o600)
	dxStore := NewDXStore(dxDir)
	dxStore.syncFromDiskLocked()
	var bigRecents []UserRecent
	for i := range maxUserRecents + 5 {
		bigRecents = append(bigRecents, UserRecent{ID: "r", Route: "/r" + strings.Repeat("x", i)})
	}
	raw, _ := json.Marshal(map[string]any{"recents": bigRecents})
	_ = os.WriteFile(dxFile, raw, 0o600)
	dxStore.loaded = false
	if got := dxStore.ListRecents(0); len(got) != maxUserRecents {
		t.Fatalf("expected truncated recents len=%d, got %d", maxUserRecents, len(got))
	}

	// Memory edge cases
	if _, err := validateMemoryTarget("   "); err == nil {
		t.Fatal("validateMemoryTarget(blank) expected error")
	}
	if got := truncateRunes("hello", 0); got != "" {
		t.Fatalf("truncateRunes(0) = %q", got)
	}
	if got := truncateRunes("hi", 10); got != "hi" {
		t.Fatalf("truncateRunes(10) = %q", got)
	}
	memWS := t.TempDir()
	if _, err := WriteMemory("ws1", memWS, "no trailing newline"); err != nil {
		t.Fatal(err)
	}
	if _, err := AppendMemoryEntry("ws1", memWS, "Note", "second line"); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteMemory("ws1", memWS, strings.Repeat("ä", maxMemoryPromptChars+50)); err != nil {
		t.Fatal(err)
	}
	if block := RenderMemoryPromptBlock(memWS); !strings.Contains(block, "... (gekürzt)") {
		t.Fatalf("expected truncated memory block, got len=%d", len(block))
	}

	// path_resolve helper branches
	if cleanAbsPath("") != "" || isExistingDir("") {
		t.Fatal("expected empty cleanAbsPath and false isExistingDir")
	}
	if inferRoleFromToken("daemon") != "daemon" || inferRoleFromToken("api") != "backend" || inferRoleFromToken("uilib") != "ui-lib" {
		t.Fatal("unexpected inferRoleFromToken results")
	}
	if extractTrailingRoleToken("...") != "" {
		t.Fatal("expected empty trailing role token for punctuation-only input")
	}
	if kws := roleAliasKeywords("backend", "server"); len(kws) == 0 || kws[0] != "server" {
		t.Fatalf("unexpected backend roleAliasKeywords: %v", kws)
	}
	scoreExact := scoreCandidateForRole("backend", t.TempDir(), "backend", []string{"backend", "api"})
	scoreSecondary := scoreCandidateForRole("api", t.TempDir(), "backend", []string{"backend", "api"})
	if scoreExact != 100 || scoreSecondary != 80 {
		t.Fatalf("scores = (%d, %d), want (100, 80)", scoreExact, scoreSecondary)
	}
}
