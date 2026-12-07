package envvault

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envarch"
)

func TestIsLikelySecretKeyAndMaskValue(t *testing.T) {
	secretKeys := []string{
		"GITHUB_TOKEN",
		"api_secret",
		"OPENAI_API_KEY",
		"DB_PASS",
		"REDIS_PWD",
		"BASIC_AUTH",
		"GOOGLE_CREDENTIAL_JSON",
		"SENTRY_DSN",
		"DATABASE_URL",
		"SSH_PRIVATE_PEM",
		"SESSION_COOKIE",
		"JWT_SIGNING_VALUE",
		"TLS_CERT_DATA",
		"STRIPE_WEBHOOK_URL",
	}
	for _, k := range secretKeys {
		if !IsLikelySecretKey(k) {
			t.Errorf("expected IsLikelySecretKey(%q) == true", k)
		}
	}

	nonSecretKeys := []string{
		"PORT",
		"NODE_ENV",
		"APP_NAME",
		"LOG_LEVEL",
		"HOST",
		"TZ",
	}
	for _, k := range nonSecretKeys {
		if IsLikelySecretKey(k) {
			t.Errorf("expected IsLikelySecretKey(%q) == false", k)
		}
	}

	// Short secrets (<= 12 chars) reveal neither characters nor length
	if got := MaskValue("API_KEY", "abc"); got != "••••••" {
		t.Errorf("MaskValue short secret = %q, want %q", got, "••••••")
	}
	if got := MaskValue("API_SECRET", "pass123"); got != "••••••" {
		t.Errorf("MaskValue 7-char secret = %q, want %q", got, "••••••")
	}

	// Long secret (> 12 chars) reveals only its length
	longSecret := "super-secret-value-99"
	gotLong := MaskValue("API_SECRET", longSecret)
	if gotLong != "•••• (21)" {
		t.Errorf("MaskValue long secret = %q, want %q", gotLong, "•••• (21)")
	}
	if strings.Contains(gotLong, longSecret) {
		t.Errorf("MaskValue leaked raw secret: %q", gotLong)
	}

	// Empty value
	if got := MaskValue("API_KEY", ""); got != "" {
		t.Errorf("MaskValue empty = %q, want empty", got)
	}

	// Non-secret preview and 48-char truncation
	if got := MaskValue("PORT", "3333"); got != "3333" {
		t.Errorf("MaskValue PORT = %q, want 3333", got)
	}
	longNonSecret := strings.Repeat("x", 60)
	gotTrunc := MaskValue("APP_DESCRIPTION", longNonSecret)
	if len([]rune(gotTrunc)) > 48 || !strings.HasSuffix(gotTrunc, "...") {
		t.Errorf("MaskValue truncation failed: %q (len=%d)", gotTrunc, len([]rune(gotTrunc)))
	}

	// High-signal secret token stored under a non-secret key name MUST still be masked.
	syntheticGHP := "ghp_" + "AbCdEf1234567890XyZw9876"
	gotMasked := MaskValue("UNEXPECTED_VAR", syntheticGHP)
	if strings.Contains(gotMasked, syntheticGHP) || !strings.Contains(gotMasked, "••••") {
		t.Errorf("expected high-signal token under non-secret key to be masked, got %q", gotMasked)
	}
}

func TestScanWorkspaceDriftMCPAndProcessOnly(t *testing.T) {
	repo := t.TempDir()

	// .gitignore protects .env and .env.local
	writeTestFile(t, filepath.Join(repo, ".gitignore"), ".env\n.env.local\n")

	// .env.example defines required vars
	writeTestFile(t, filepath.Join(repo, ".env.example"), strings.Join([]string{
		"# App config",
		"PORT=3333",
		"NODE_ENV=development",
		"EMPTY_KEY=",
		"MISSING_API_KEY=your-key-here",
		"PROC_ONLY_TOKEN=",
	}, "\n")+"\n")

	// .env provides PORT, empty EMPTY_KEY, extra key, and overrides in .env.local
	writeTestFile(t, filepath.Join(repo, ".env"), strings.Join([]string{
		"PORT=8080",
		"NODE_ENV=",
		"EMPTY_KEY=",
		"EXTRA_FEATURE_FLAG=enabled",
	}, "\n")+"\n")

	// .env.local overrides NODE_ENV to non-empty
	writeTestFile(t, filepath.Join(repo, ".env.local"), "NODE_ENV=staging\n")

	// docker-compose.yml references COMPOSE_HOST with default and ignores escaped $${ESCAPED_VAR}
	writeTestFile(t, filepath.Join(repo, "docker-compose.yml"), strings.Join([]string{
		"services:",
		"  api:",
		"    environment:",
		"      - HOST=${COMPOSE_HOST:-127.0.0.1}",
		"      - PORT=${PORT}",
		"      - LITERAL=$${SHOULD_NOT_BE_PARSED}",
	}, "\n")+"\n")

	// Process-only env vars via t.Setenv
	rawProcToken := "proc_secret_token_987654321"
	t.Setenv("PROC_ONLY_TOKEN", rawProcToken)
	rawMCPToken := "mcp_super_secret_token_112233"
	t.Setenv("MCP_PROC_SECRET", rawMCPToken)

	mcpSpecs := []envarch.MCPServerSpec{
		{
			ID:          "github",
			Name:        "GitHub MCP",
			RequiredEnv: []string{"GITHUB_PERSONAL_ACCESS_TOKEN", "MCP_PROC_SECRET"},
		},
	}

	ws := config.Workspace{
		ID:   "ws-1",
		Name: "Demo",
		Path: repo,
	}

	report := ScanWorkspace(ws, mcpSpecs)

	if !report.ClaudeProtected {
		t.Fatalf("expected ClaudeProtected == true")
	}
	if !report.GitIgnoreSafe {
		t.Fatalf("expected GitIgnoreSafe == true")
	}
	if len(report.SecretFindings) != 0 {
		t.Fatalf("expected 0 secret findings, got %+v", report.SecretFindings)
	}

	byKey := map[string]EnvVarEntry{}
	for _, v := range report.Variables {
		byKey[v.Key] = v
	}

	// Verify escaped compose literal was NOT parsed.
	if _, exists := byKey["SHOULD_NOT_BE_PARSED"]; exists {
		t.Errorf("escaped compose variable $${SHOULD_NOT_BE_PARSED} should not be parsed")
	}

	// PORT: present from .env and required by .env.example + docker-compose.yml
	port, ok := byKey["PORT"]
	if !ok || port.Status != "present" || port.MaskedValue != "8080" {
		t.Errorf("unexpected PORT entry: %+v", port)
	}
	if !sliceContains(port.Sources, ".env.example") || !sliceContains(port.Sources, "docker-compose.yml") {
		t.Errorf("expected PORT sources to contain .env.example and docker-compose.yml, got %v", port.Sources)
	}

	// NODE_ENV: overridden to non-empty by .env.local => present
	nodeEnv, ok := byKey["NODE_ENV"]
	if !ok || nodeEnv.Status != "present" || nodeEnv.MaskedValue != "staging" {
		t.Errorf("unexpected NODE_ENV entry: %+v", nodeEnv)
	}

	// EMPTY_KEY: present in .env with empty value => empty
	emptyKey, ok := byKey["EMPTY_KEY"]
	if !ok || emptyKey.Status != "empty" {
		t.Errorf("expected EMPTY_KEY status empty, got %+v", emptyKey)
	}

	// MISSING_API_KEY: missing everywhere
	missingAPI, ok := byKey["MISSING_API_KEY"]
	if !ok || missingAPI.Status != "missing" || !missingAPI.IsSecret {
		t.Errorf("unexpected MISSING_API_KEY entry: %+v", missingAPI)
	}

	// COMPOSE_HOST: missing everywhere, defaultHint 127.0.0.1
	composeHost, ok := byKey["COMPOSE_HOST"]
	if !ok || composeHost.Status != "missing" || composeHost.DefaultHint != "127.0.0.1" {
		t.Errorf("unexpected COMPOSE_HOST entry: %+v", composeHost)
	}

	// GITHUB_PERSONAL_ACCESS_TOKEN: required by mcp:github, missing
	ghMCP, ok := byKey["GITHUB_PERSONAL_ACCESS_TOKEN"]
	if !ok || ghMCP.Status != "missing" || !sliceContains(ghMCP.Sources, "mcp:github") {
		t.Errorf("unexpected GITHUB_PERSONAL_ACCESS_TOKEN entry: %+v", ghMCP)
	}

	// PROC_ONLY_TOKEN & MCP_PROC_SECRET: process_only & masked!
	procTok, ok := byKey["PROC_ONLY_TOKEN"]
	if !ok || procTok.Status != "process_only" || !sliceContains(procTok.DefinedIn, "process") || !procTok.IsSecret {
		t.Errorf("unexpected PROC_ONLY_TOKEN entry: %+v", procTok)
	}
	mcpProc, ok := byKey["MCP_PROC_SECRET"]
	if !ok || mcpProc.Status != "process_only" || !sliceContains(mcpProc.Sources, "mcp:github") {
		t.Errorf("unexpected MCP_PROC_SECRET entry: %+v", mcpProc)
	}

	// EXTRA_FEATURE_FLAG: extra
	extraFlag, ok := byKey["EXTRA_FEATURE_FLAG"]
	if !ok || extraFlag.Status != "extra" || extraFlag.MaskedValue != "enabled" {
		t.Errorf("unexpected EXTRA_FEATURE_FLAG entry: %+v", extraFlag)
	}

	// Verify counts:
	// present: PORT, NODE_ENV (2)
	// empty: EMPTY_KEY (1)
	// missing: MISSING_API_KEY, COMPOSE_HOST, GITHUB_PERSONAL_ACCESS_TOKEN (3)
	if report.PresentCount != 2 || report.EmptyCount != 1 || report.MissingCount != 3 {
		t.Errorf("counts mismatch: present=%d empty=%d missing=%d, want 2/1/3",
			report.PresentCount, report.EmptyCount, report.MissingCount)
	}

	// HealthScore: 100 - 3*10 (missing) - 1*5 (empty) = 65
	if report.HealthScore != 65 {
		t.Errorf("HealthScore = %d, want 65", report.HealthScore)
	}

	// Strict masking: neither raw process secret may appear anywhere in serialized JSON.
	rawJSON, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("json.Marshal(report): %v", err)
	}
	jsonStr := string(rawJSON)
	if strings.Contains(jsonStr, rawProcToken) {
		t.Errorf("VaultReport JSON leaked raw PROC_ONLY_TOKEN!")
	}
	if strings.Contains(jsonStr, rawMCPToken) {
		t.Errorf("VaultReport JSON leaked raw MCP_PROC_SECRET!")
	}
}

func TestStrictMaskingInVaultReportJSON(t *testing.T) {
	repo := t.TempDir()

	// Construct realistic synthetic secrets via concatenation (no literal secrets in test source).
	rawDBPass := "UltraSecretDBPass!2026#XYZ"
	rawJWT := "jwt_top_secret_signing_material_8899"
	rawShort := "s3cr3t"
	rawGHP := "ghp_" + "9876543210aBcDeFgHiJkLmN"
	rawDSN := "postgres://admin:SuperSecretPass42@db.internal:5432/prod"

	writeTestFile(t, filepath.Join(repo, ".gitignore"), ".env\n")
	writeTestFile(t, filepath.Join(repo, ".env.example"), strings.Join([]string{
		"DB_PASSWORD=",
		"JWT_SECRET=",
		"SHORT_PASS=",
		"GITHUB_TOKEN=",
		"DATABASE_URL=",
		"CUSTOM_PLAIN_VAR=",
	}, "\n")+"\n")
	writeTestFile(t, filepath.Join(repo, ".env"), strings.Join([]string{
		"DB_PASSWORD=" + rawDBPass,
		"JWT_SECRET=" + rawJWT,
		"SHORT_PASS=" + rawShort,
		"GITHUB_TOKEN=" + rawGHP,
		"DATABASE_URL=" + rawDSN,
		"CUSTOM_PLAIN_VAR=visible-config",
	}, "\n")+"\n")

	// Also put a synthetic leaked token inside a repo source file to verify snippet redaction in JSON!
	rawLeakedSK := "sk-" + "LiveTestLeak1234567890ABCDEF"
	writeTestFile(t, filepath.Join(repo, "app.go"), "package main\nconst k = \""+rawLeakedSK+"\"\n")

	report := ScanWorkspace(config.Workspace{ID: "ws-sec", Path: repo}, nil)
	rawJSON, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	jsonStr := string(rawJSON)

	forbidden := []string{rawDBPass, rawJWT, rawShort, rawGHP, rawDSN, rawLeakedSK}
	for _, secret := range forbidden {
		if strings.Contains(jsonStr, secret) {
			t.Errorf("SECURITY VIOLATION: raw secret %q appeared in VaultReport JSON:\n%s", secret, jsonStr)
		}
	}

	if !strings.Contains(jsonStr, "visible-config") {
		t.Errorf("expected non-secret CUSTOM_PLAIN_VAR value to be shown in preview")
	}
}

func TestSyncMissingPreservesCommentsAndUpdatesGitIgnore(t *testing.T) {
	repo := t.TempDir()

	writeTestFile(t, filepath.Join(repo, ".gitignore"), "node_modules/\n")
	writeTestFile(t, filepath.Join(repo, ".env.example"), strings.Join([]string{
		"EXISTING_KEY=default_existing",
		"NEW_PORT=4000",
		"NEW_API_SECRET=changeme",
	}, "\n")+"\n")

	originalEnv := "# User custom comment\nEXISTING_KEY=keep_my_value\n# Trailing comment\n"
	writeTestFile(t, filepath.Join(repo, ".env"), originalEnv)

	mcpSpecs := []envarch.MCPServerSpec{
		{ID: "postgres", RequiredEnv: []string{"DATABASE_URL"}},
	}

	res, err := SyncMissing(repo, mcpSpecs, SyncRequest{
		EnsureGitIgnore: true,
	})
	if err != nil {
		t.Fatalf("SyncMissing failed: %v", err)
	}

	if res.TargetFile != ".env" {
		t.Errorf("TargetFile = %q, want .env", res.TargetFile)
	}
	if !res.GitIgnoreUpdated {
		t.Errorf("expected GitIgnoreUpdated == true")
	}
	if !sliceContains(res.SkippedKeys, "EXISTING_KEY") {
		t.Errorf("expected EXISTING_KEY in SkippedKeys, got %v", res.SkippedKeys)
	}
	for _, wantAdded := range []string{"NEW_PORT", "NEW_API_SECRET", "DATABASE_URL"} {
		if !sliceContains(res.AddedKeys, wantAdded) {
			t.Errorf("expected %q in AddedKeys, got %v", wantAdded, res.AddedKeys)
		}
	}

	// Verify existing comments and value were preserved verbatim.
	envData, err := os.ReadFile(filepath.Join(repo, ".env"))
	if err != nil {
		t.Fatalf("read .env: %v", err)
	}
	envStr := string(envData)
	if !strings.Contains(envStr, "# User custom comment\nEXISTING_KEY=keep_my_value\n# Trailing comment\n") {
		t.Errorf("existing .env lines/comments were not preserved:\n%s", envStr)
	}
	if !strings.Contains(envStr, "NEW_PORT=4000\n") {
		t.Errorf("expected non-secret safe default NEW_PORT=4000, got:\n%s", envStr)
	}
	if !strings.Contains(envStr, "NEW_API_SECRET=\n") {
		t.Errorf("expected secret NEW_API_SECRET to be added empty, got:\n%s", envStr)
	}
	if !strings.Contains(envStr, "DATABASE_URL=\n") {
		t.Errorf("expected MCP DATABASE_URL= to be added, got:\n%s", envStr)
	}

	// Verify 0600 permissions on .env.
	info, err := os.Stat(filepath.Join(repo, ".env"))
	if err != nil {
		t.Fatalf("stat .env: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf(".env permissions = %04o, want 0600", perm)
	}

	// Verify .gitignore now protects .env and .env.local while preserving node_modules/.
	giData, err := os.ReadFile(filepath.Join(repo, ".gitignore"))
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	giStr := string(giData)
	if !strings.Contains(giStr, "node_modules/") || !strings.Contains(giStr, ".env\n") || !strings.Contains(giStr, ".env.local\n") {
		t.Errorf("unexpected .gitignore contents:\n%s", giStr)
	}

	// Running SyncMissing a second time should be idempotent.
	res2, err := SyncMissing(repo, mcpSpecs, SyncRequest{EnsureGitIgnore: true})
	if err != nil {
		t.Fatalf("second SyncMissing failed: %v", err)
	}
	if len(res2.AddedKeys) != 0 || res2.GitIgnoreUpdated {
		t.Errorf("expected idempotent second sync, got %+v", res2)
	}
}

func TestSetVariableInPlace0600AndSecurityRejections(t *testing.T) {
	repo := t.TempDir()

	// Pre-create .env with permissive 0644 perms and comments.
	envPath := filepath.Join(repo, ".env")
	initial := "# Primary env\nexport API_KEY=old_value\nPORT=3000\n"
	if err := os.WriteFile(envPath, []byte(initial), 0o644); err != nil {
		t.Fatalf("write initial .env: %v", err)
	}

	// Update existing key in-place.
	if err := SetVariable(repo, SetVarRequest{
		Key:   "API_KEY",
		Value: "new_secret_value_123",
	}); err != nil {
		t.Fatalf("SetVariable update failed: %v", err)
	}

	// Append new key containing spaces and special chars.
	if err := SetVariable(repo, SetVarRequest{
		Key:   "GREETING_MSG",
		Value: "hello world # quoted",
	}); err != nil {
		t.Fatalf("SetVariable append failed: %v", err)
	}

	// Check 0600 permissions were enforced even on pre-existing 0644 file.
	info, err := os.Stat(envPath)
	if err != nil {
		t.Fatalf("stat .env: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf(".env permissions = %04o, want 0600", perm)
	}

	// Verify content preserved comment, export prefix, and round-trips cleanly.
	raw, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatalf("read .env: %v", err)
	}
	content := string(raw)
	if !strings.Contains(content, "# Primary env\n") {
		t.Errorf("comment was lost:\n%s", content)
	}
	if !strings.Contains(content, "export API_KEY=new_secret_value_123\n") {
		t.Errorf("in-place update with export prefix failed:\n%s", content)
	}
	if !strings.Contains(content, "PORT=3000\n") {
		t.Errorf("unrelated key PORT was modified:\n%s", content)
	}

	parsed := parseEnvBytes(raw)
	parsedMap := map[string]string{}
	for _, e := range parsed {
		parsedMap[e.key] = e.value
	}
	if parsedMap["GREETING_MSG"] != "hello world # quoted" {
		t.Errorf("round-trip GREETING_MSG = %q, want %q", parsedMap["GREETING_MSG"], "hello world # quoted")
	}

	// Verify .gitignore was automatically created/updated with .env.
	giBytes, err := os.ReadFile(filepath.Join(repo, ".gitignore"))
	if err != nil {
		t.Fatalf("expected .gitignore to be created: %v", err)
	}
	if !strings.Contains(string(giBytes), ".env") {
		t.Errorf("expected .gitignore to contain .env, got:\n%s", string(giBytes))
	}

	// Create a symlink escaping repo to test symlink protection.
	outsideDir := t.TempDir()
	symlinkTarget := filepath.Join(repo, ".env.escape")
	if err := os.Symlink(filepath.Join(outsideDir, ".env"), symlinkTarget); err != nil {
		t.Fatalf("create symlink: %v", err)
	}

	// Security rejection matrix.
	badRequests := []struct {
		name string
		req  SetVarRequest
	}{
		{"example file", SetVarRequest{TargetFile: ".env.example", Key: "A", Value: "1"}},
		{"local example file", SetVarRequest{TargetFile: ".env.local.example", Key: "A", Value: "1"}},
		{"sample file", SetVarRequest{TargetFile: ".env.sample", Key: "A", Value: "1"}},
		{"path traversal", SetVarRequest{TargetFile: "../.env", Key: "A", Value: "1"}},
		{"nested traversal", SetVarRequest{TargetFile: "sub/../../.env", Key: "A", Value: "1"}},
		{"absolute path", SetVarRequest{TargetFile: "/tmp/.env", Key: "A", Value: "1"}},
		{"git dir env", SetVarRequest{TargetFile: ".git/.env", Key: "A", Value: "1"}},
		{"access token", SetVarRequest{TargetFile: ".access_token", Key: "A", Value: "1"}},
		{"non-env file", SetVarRequest{TargetFile: "config.yaml", Key: "A", Value: "1"}},
		{"symlink escape", SetVarRequest{TargetFile: ".env.escape", Key: "A", Value: "1"}},
		{"invalid key digit", SetVarRequest{TargetFile: ".env", Key: "1BAD", Value: "1"}},
		{"invalid key space", SetVarRequest{TargetFile: ".env", Key: "BAD KEY", Value: "1"}},
		{"invalid key equals", SetVarRequest{TargetFile: ".env", Key: "A=B", Value: "1"}},
		{"empty key", SetVarRequest{TargetFile: ".env", Key: "", Value: "1"}},
	}

	for _, tc := range badRequests {
		t.Run(tc.name, func(t *testing.T) {
			if err := SetVariable(repo, tc.req); err == nil {
				t.Errorf("expected SetVariable to reject %s (%+v), but it succeeded", tc.name, tc.req)
			}
		})
	}
}

func TestSecretLeakScannerAndProtectedPaths(t *testing.T) {
	repo := t.TempDir()
	writeTestFile(t, filepath.Join(repo, ".gitignore"), ".env\n.env.local\n")

	// Synthetic high-signal tokens (concatenated so source contains no raw patterns).
	synGHP := "ghp_" + "AbCdEfGhIj1234567890KlMn"
	synAWS := "AKIA" + "IOSFODNN7EXAMPLE"
	synPEM := "-----BEGIN " + "OPENSSH PRIVATE KEY-----"
	synSlack := "xoxb" + "-1234567890-abcdefghij"

	// Should be flagged: normal repo source files.
	writeTestFile(t, filepath.Join(repo, "src", "config.go"), "package src\nconst token = \""+synGHP+"\"\n")
	writeTestFile(t, filepath.Join(repo, "deploy.sh"), "export AWS_KEY="+synAWS+"\nexport SLACK="+synSlack+"\n")
	writeTestFile(t, filepath.Join(repo, "id_key.txt"), synPEM+"\nfake-body\n")

	// MUST be ignored: .git/, .access_token, node_modules/, dist/, binary file, and untracked local .env.
	writeTestFile(t, filepath.Join(repo, ".git", "hooks", "pre-commit"), `TOKEN="`+synGHP+`"`+"\n")
	writeTestFile(t, filepath.Join(repo, ".access_token"), synGHP+"\n")
	writeTestFile(t, filepath.Join(repo, "node_modules", "pkg", "index.js"), `const t = "`+synGHP+`";`+"\n")
	writeTestFile(t, filepath.Join(repo, "dist", "bundle.js"), `const t = "`+synGHP+`";`+"\n")
	writeTestFile(t, filepath.Join(repo, "local.bin"), "\x00\x01\x02"+synGHP)
	writeTestFile(t, filepath.Join(repo, ".env"), "GITHUB_TOKEN="+synGHP+"\n")

	report := ScanWorkspace(config.Workspace{ID: "ws-leak", Path: repo}, nil)

	// Expect findings only for src/config.go, deploy.sh (2 lines), and id_key.txt => 4 findings.
	if len(report.SecretFindings) != 4 {
		t.Fatalf("expected 4 secret findings, got %d: %+v", len(report.SecretFindings), report.SecretFindings)
	}

	for _, f := range report.SecretFindings {
		if config.IsProtectedPath(f.File) {
			t.Errorf("scanner must NEVER report findings in protected path: %+v", f)
		}
		if strings.HasPrefix(f.File, "node_modules/") || strings.HasPrefix(f.File, "dist/") || f.File == ".env" || f.File == "local.bin" {
			t.Errorf("scanner reported finding in excluded file: %+v", f)
		}
		for _, raw := range []string{synGHP, synAWS, synPEM, synSlack} {
			if strings.Contains(f.Snippet, raw) {
				t.Errorf("finding snippet leaked raw secret %q: %+v", raw, f)
			}
		}
		if f.Severity != "high" {
			t.Errorf("expected high severity, got %+v", f)
		}
	}

	// 4 high-severity findings => -120 => clamped to 0.
	if report.HealthScore != 0 {
		t.Errorf("expected HealthScore == 0 with 4 high findings, got %d", report.HealthScore)
	}

	// Full JSON must never contain any raw synthetic token.
	rawJSON, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	for _, raw := range []string{synGHP, synAWS, synPEM, synSlack} {
		if strings.Contains(string(rawJSON), raw) {
			t.Errorf("VaultReport JSON leaked raw secret %q", raw)
		}
	}
}

func TestGitTrackedEnvFileFlagged(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}

	repo := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	runGit("init")
	writeTestFile(t, filepath.Join(repo, ".gitignore"), ".env\n")
	writeTestFile(t, filepath.Join(repo, ".env"), "APP_SECRET=tracked_secret_value_12345\n")
	// Force-add .env to simulate an accidentally committed .env file.
	runGit("add", "-f", ".env")

	report := ScanWorkspace(config.Workspace{ID: "ws-git", Path: repo}, nil)

	if report.GitIgnoreSafe {
		t.Errorf("expected GitIgnoreSafe == false when .env is tracked in Git")
	}

	foundTracked := false
	for _, f := range report.Files {
		if f.RelPath == ".env" && f.IsTracked {
			foundTracked = true
		}
	}
	if !foundTracked {
		t.Errorf("expected .env to have IsTracked == true, files=%+v", report.Files)
	}

	// HealthScore should have the -25 penalty for !GitIgnoreSafe.
	if report.HealthScore != 75 {
		t.Errorf("HealthScore = %d, want 75", report.HealthScore)
	}
}

func TestEmptyWorkspaceNonNilSlices(t *testing.T) {
	repo := t.TempDir()
	report := ScanWorkspace(config.Workspace{ID: "ws-empty", Path: repo}, nil)

	if report.Files == nil || report.Variables == nil || report.SecretFindings == nil || report.Recommendations == nil {
		t.Fatalf("expected all slices in VaultReport to be non-nil: %+v", report)
	}
	if !report.ClaudeProtected {
		t.Errorf("expected ClaudeProtected == true")
	}
	if report.GitIgnoreSafe {
		t.Errorf("expected GitIgnoreSafe == false when no .gitignore exists")
	}
	// 100 - 25 (!GitIgnoreSafe) = 75
	if report.HealthScore != 75 {
		t.Errorf("HealthScore = %d, want 75", report.HealthScore)
	}
}

func TestScanWorkspaceMultiLayerAndGitHubPAT(t *testing.T) {
	root := t.TempDir()
	backend := filepath.Join(root, "backend")
	writeTestFile(t, filepath.Join(root, ".gitignore"), ".env\n.env.local\n")
	writeTestFile(t, filepath.Join(backend, ".gitignore"), ".env\n")
	writeTestFile(t, filepath.Join(backend, ".env.example"), "BACKEND_PORT=9000\nBACKEND_SECRET=\n")
	writeTestFile(t, filepath.Join(backend, ".env"), "BACKEND_PORT=9001\n")

	synPAT := "github_pat_" + "11ABCDEF0123456789_xyz"
	writeTestFile(t, filepath.Join(backend, "client.go"), "package backend\nvar pat = \""+synPAT+"\"\n")

	ws := config.Workspace{
		ID:   "ws-multi",
		Path: root,
		Layers: []config.LayerConfig{
			{ID: "backend", Name: "Backend", Path: backend},
		},
	}

	report := ScanWorkspace(ws, nil)
	foundBackendSecret := false
	for _, v := range report.Variables {
		if v.Key == "BACKEND_SECRET" && v.LayerName == "Backend" && v.Status == "missing" {
			foundBackendSecret = true
		}
	}
	if !foundBackendSecret {
		t.Errorf("expected missing BACKEND_SECRET in Backend layer, got %+v", report.Variables)
	}

	if len(report.SecretFindings) != 1 {
		t.Fatalf("expected 1 deduplicated secret finding across nested layers, got %d: %+v", len(report.SecretFindings), report.SecretFindings)
	}
	foundPAT := false
	for _, f := range report.SecretFindings {
		if f.Rule == "github_fine_grained_pat" {
			foundPAT = true
			if strings.Contains(f.Snippet, synPAT) {
				t.Errorf("snippet leaked raw github_pat_ token: %+v", f)
			}
		}
	}
	if !foundPAT {
		t.Errorf("expected github_fine_grained_pat finding, got %+v", report.SecretFindings)
	}
}

func TestSyncMissingCreatesNewEnvAndSelectiveKeys(t *testing.T) {
	repo := t.TempDir()
	writeTestFile(t, filepath.Join(repo, ".env.example"), "A_PORT=3000\nB_HOST=localhost\nC_TOKEN=placeholder\n")

	// Creating .env from scratch should update .gitignore even when EnsureGitIgnore is false.
	res, err := SyncMissing(repo, nil, SyncRequest{
		Keys: []string{"A_PORT", "C_TOKEN"},
	})
	if err != nil {
		t.Fatalf("SyncMissing failed: %v", err)
	}
	if !res.GitIgnoreUpdated {
		t.Errorf("expected GitIgnoreUpdated == true when creating .env from scratch")
	}
	if len(res.AddedKeys) != 2 || !sliceContains(res.AddedKeys, "A_PORT") || !sliceContains(res.AddedKeys, "C_TOKEN") {
		t.Errorf("unexpected AddedKeys: %v", res.AddedKeys)
	}
	rawEnv, err := os.ReadFile(filepath.Join(repo, ".env"))
	if err != nil {
		t.Fatalf("read .env: %v", err)
	}
	if strings.Contains(string(rawEnv), "B_HOST") {
		t.Errorf("unrequested key B_HOST should not have been added:\n%s", string(rawEnv))
	}
	info, err := os.Stat(filepath.Join(repo, ".env"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("expected .env to exist with 0600 perms, err=%v mode=%v", err, info.Mode().Perm())
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func sliceContains(slice []string, target string) bool {
	for _, s := range slice {
		if s == target {
			return true
		}
	}
	return false
}

func TestSetVariableRefusesGitTrackedEnv(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}

	repo := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	runGit("init")
	envPath := filepath.Join(repo, ".env")
	initial := "EXISTING=1\n"
	writeTestFile(t, envPath, initial)
	runGit("add", "-f", ".env")

	err := SetVariable(repo, SetVarRequest{
		TargetFile: ".env",
		Key:        "API_SECRET",
		Value:      "should_never_be_written",
	})
	if err == nil {
		t.Fatal("expected SetVariable to refuse writing into Git-tracked .env")
	}
	if !strings.Contains(err.Error(), "git rm --cached") {
		t.Errorf("expected actionable git rm --cached guidance in error, got: %v", err)
	}

	after, readErr := os.ReadFile(envPath)
	if readErr != nil {
		t.Fatalf("read .env: %v", readErr)
	}
	if string(after) != initial {
		t.Errorf(".env was modified despite refusal:\n%s", string(after))
	}
}

func TestMultilineEnvParsingUpsertAndDeleteVariable(t *testing.T) {
	repo := t.TempDir()
	envPath := filepath.Join(repo, ".env")
	initialPEM := "-----BEGIN TEST KEY-----\nOLD_LINE_ONE\nOLD_LINE_TWO\n-----END TEST KEY-----"
	raw := "# Header comment\nPRIVATE_KEY=\"" + initialPEM + "\"\nPORT=3000\n"
	if err := os.WriteFile(envPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	parsed := parseEnvBytes([]byte(raw))
	byKey := map[string]string{}
	for _, p := range parsed {
		byKey[p.key] = p.value
	}
	if byKey["PRIVATE_KEY"] != initialPEM {
		t.Fatalf("multiline parse mismatch:\ngot:  %q\nwant: %q", byKey["PRIVATE_KEY"], initialPEM)
	}
	if byKey["PORT"] != "3000" {
		t.Fatalf("PORT mismatch: %q", byKey["PORT"])
	}

	// Upsert multiline value with new multiline value: old body lines must disappear completely
	newPEM := "-----BEGIN TEST KEY-----\nNEW_LINE_ALPHA\n-----END TEST KEY-----"
	if err := SetVariable(repo, SetVarRequest{
		TargetFile: ".env",
		Key:        "PRIVATE_KEY",
		Value:      newPEM,
	}); err != nil {
		t.Fatalf("SetVariable multiline update failed: %v", err)
	}

	updatedRaw, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(updatedRaw), "OLD_LINE_ONE") || strings.Contains(string(updatedRaw), "OLD_LINE_TWO") {
		t.Fatalf("orphan multiline lines remained after upsert:\n%s", string(updatedRaw))
	}
	reParsed := parseEnvBytes(updatedRaw)
	reMap := map[string]string{}
	for _, p := range reParsed {
		reMap[p.key] = p.value
	}
	if reMap["PRIVATE_KEY"] != newPEM || reMap["PORT"] != "3000" {
		t.Fatalf("round-trip after multiline upsert failed: %+v", reMap)
	}

	// DeleteVariable removes entire multiline block cleanly while keeping PORT and comment
	if err := DeleteVariable(repo, ".env", "PRIVATE_KEY"); err != nil {
		t.Fatalf("DeleteVariable failed: %v", err)
	}
	afterDel, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(afterDel), "PRIVATE_KEY") || strings.Contains(string(afterDel), "NEW_LINE_ALPHA") {
		t.Fatalf("deleted multiline key remained in .env:\n%s", string(afterDel))
	}
	if !strings.Contains(string(afterDel), "# Header comment") || !strings.Contains(string(afterDel), "PORT=3000") {
		t.Fatalf("unrelated content lost after DeleteVariable:\n%s", string(afterDel))
	}
	if err := DeleteVariable(repo, ".env", "NONEXISTENT"); err == nil {
		t.Error("expected DeleteVariable on nonexistent key to return error")
	}
}

func TestEnvFilePrecedenceAndPerFileMaskedValues(t *testing.T) {
	repo := t.TempDir()
	writeTestFile(t, filepath.Join(repo, ".gitignore"), ".env\n.env.local\n.env.production\n")
	writeTestFile(t, filepath.Join(repo, ".env.example"), "APP_ENV=\nAPI_SECRET=\n")

	rawEnvSecret := "env_secret_value_111111"
	rawLocalSecret := "local_secret_value_222222"
	rawProdSecret := "prod_secret_value_333333"

	writeTestFile(t, filepath.Join(repo, ".env"), "APP_ENV=development\nAPI_SECRET="+rawEnvSecret+"\n")
	writeTestFile(t, filepath.Join(repo, ".env.local"), "APP_ENV=local-override\nAPI_SECRET="+rawLocalSecret+"\n")
	writeTestFile(t, filepath.Join(repo, ".env.production"), "APP_ENV=production\nAPI_SECRET="+rawProdSecret+"\n")

	report := ScanWorkspace(config.Workspace{ID: "ws-prio", Path: repo}, nil)

	byKey := map[string]EnvVarEntry{}
	for _, v := range report.Variables {
		byKey[v.Key] = v
	}

	// .env.local must win over .env and .env.production (not clobbered alphabetically by .env.production)
	appEnv := byKey["APP_ENV"]
	if appEnv.MaskedValue != "local-override" {
		t.Errorf("APP_ENV MaskedValue = %q, want local-override (FileValues=%+v)", appEnv.MaskedValue, appEnv.FileValues)
	}
	if appEnv.FileValues[".env"] != "development" ||
		appEnv.FileValues[".env.local"] != "local-override" ||
		appEnv.FileValues[".env.production"] != "production" {
		t.Errorf("expected per-file values preserved in FileValues, got %+v", appEnv.FileValues)
	}

	// All per-file secret values MUST be masked and NEVER leak raw values in JSON
	apiSecret := byKey["API_SECRET"]
	if len(apiSecret.FileValues) != 3 {
		t.Errorf("expected 3 per-file masked entries for API_SECRET, got %+v", apiSecret.FileValues)
	}
	rawJSON, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{rawEnvSecret, rawLocalSecret, rawProdSecret} {
		if strings.Contains(string(rawJSON), raw) {
			t.Errorf("raw secret %q leaked into VaultReport JSON", raw)
		}
	}
}

func TestSyncToExampleNeverLeaksSecrets(t *testing.T) {
	repo := t.TempDir()
	rawSecret := "ultra_secret_db_password_999"
	writeTestFile(t, filepath.Join(repo, ".env.example"), "# Existing template\nPORT=3000\n")
	writeTestFile(t, filepath.Join(repo, ".env"), "PORT=8080\nDB_PASSWORD="+rawSecret+"\nFEATURE_X=true\n")

	res, err := SyncToExample(repo)
	if err != nil {
		t.Fatalf("SyncToExample failed: %v", err)
	}
	if res.TargetFile != ".env.example" {
		t.Errorf("TargetFile = %q, want .env.example", res.TargetFile)
	}
	if !sliceContains(res.AddedKeys, "DB_PASSWORD") || !sliceContains(res.AddedKeys, "FEATURE_X") {
		t.Errorf("expected DB_PASSWORD and FEATURE_X added, got %v", res.AddedKeys)
	}
	if !sliceContains(res.SkippedKeys, "PORT") {
		t.Errorf("expected PORT skipped, got %v", res.SkippedKeys)
	}

	exampleData, err := os.ReadFile(filepath.Join(repo, ".env.example"))
	if err != nil {
		t.Fatal(err)
	}
	content := string(exampleData)
	if strings.Contains(content, rawSecret) || strings.Contains(content, "FEATURE_X=true") {
		t.Fatalf("SyncToExample leaked real values into .env.example:\n%s", content)
	}
	if !strings.Contains(content, "DB_PASSWORD=\n") || !strings.Contains(content, "FEATURE_X=\n") {
		t.Fatalf("expected empty placeholders in .env.example:\n%s", content)
	}

	// Idempotent second run
	res2, err := SyncToExample(repo)
	if err != nil {
		t.Fatalf("second SyncToExample failed: %v", err)
	}
	if len(res2.AddedKeys) != 0 {
		t.Errorf("expected 0 added keys on second SyncToExample, got %v", res2.AddedKeys)
	}
}

func TestExpandedSecretLeakRulesAndScanTruncated(t *testing.T) {
	repo := t.TempDir()
	writeTestFile(t, filepath.Join(repo, ".gitignore"), ".env\n")

	synGitLab := "glpat-" + "AbCdEfGhIj0123456789"
	synStripeSK := "sk_live_" + "0123456789abcdefghijklmnop"
	synStripeRK := "rk_live_" + "0123456789abcdefghijklmnop"
	synGCP := "AIza" + "SyDaBcDeFgHiJkLmNoPqRsTuVwXyZ012345"
	synJWT := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9." + "eyJzdWIiOiIxMjM0NTY3ODkwIn0." + "SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"
	synPG := "postgres://admin:" + "MySuperPass42" + "@db.example.com:5432/prod"
	synRedis := "redis://:" + "RedisSecret99" + "@cache.internal:6379/0"

	writeTestFile(t, filepath.Join(repo, "leaks.ts"), strings.Join([]string{
		`const gl = "` + synGitLab + `";`,
		`const st1 = "` + synStripeSK + `";`,
		`const st2 = "` + synStripeRK + `";`,
		`const gcp = "` + synGCP + `";`,
		`const jwt = "` + synJWT + `";`,
		`const pg = "` + synPG + `";`,
		`const rd = "` + synRedis + `";`,
		// Placeholder DB URI MUST NOT be flagged
		`const okPg = "postgres://admin:${DB_PASS}@localhost:5432/dev";`,
	}, "\n")+"\n")

	report := ScanWorkspace(config.Workspace{ID: "ws-rules", Path: repo}, nil)

	rulesFound := map[string]SecretFinding{}
	for _, f := range report.SecretFindings {
		rulesFound[f.Rule] = f
		for _, raw := range []string{synGitLab, synStripeSK, synStripeRK, synGCP, synJWT, "MySuperPass42", "RedisSecret99"} {
			if strings.Contains(f.Snippet, raw) {
				t.Errorf("snippet leaked raw secret %q in finding %+v", raw, f)
			}
		}
	}

	for _, wantRule := range []string{"gitlab_pat", "stripe_live_key", "gcp_api_key", "jwt_token", "database_uri_credentials"} {
		if _, ok := rulesFound[wantRule]; !ok {
			t.Errorf("expected leak rule %q to trigger (found: %+v)", wantRule, report.SecretFindings)
		}
	}
	if rulesFound["jwt_token"].Severity != "medium" {
		t.Errorf("expected jwt_token severity=medium, got %q", rulesFound["jwt_token"].Severity)
	}
	// Ensure placeholder line 8 did NOT trigger database_uri_credentials
	for _, f := range report.SecretFindings {
		if f.Line == 8 {
			t.Errorf("placeholder DB URI on line 8 should not be flagged: %+v", f)
		}
	}

	// Verify ScanTruncated flag when hitting scanFileLimit
	origLimit := scanFileLimit
	scanFileLimit = 4
	t.Cleanup(func() { scanFileLimit = origLimit })

	truncRepo := t.TempDir()
	writeTestFile(t, filepath.Join(truncRepo, ".gitignore"), ".env\n")
	for i := 0; i < 8; i++ {
		writeTestFile(t, filepath.Join(truncRepo, fmt.Sprintf("file_%02d.txt", i)), "hello world\n")
	}
	truncReport := ScanWorkspace(config.Workspace{ID: "ws-trunc", Path: truncRepo}, nil)
	if !truncReport.ScanTruncated {
		t.Errorf("expected ScanTruncated == true when repo exceeds scanFileLimit")
	}
}

func TestSyncMissingRecognizesTemplateAndDist(t *testing.T) {
	repo := t.TempDir()
	writeTestFile(t, filepath.Join(repo, ".env.template"), "TMPL_HOST=127.0.0.1\nTMPL_API_SECRET=changeme\n")
	writeTestFile(t, filepath.Join(repo, ".env.dist"), "DIST_PORT=9090\n")

	res, err := SyncMissing(repo, nil, SyncRequest{EnsureGitIgnore: true})
	if err != nil {
		t.Fatalf("SyncMissing failed: %v", err)
	}
	for _, k := range []string{"TMPL_HOST", "TMPL_API_SECRET", "DIST_PORT"} {
		if !sliceContains(res.AddedKeys, k) {
			t.Errorf("expected %q added from .env.template/.env.dist, got %v", k, res.AddedKeys)
		}
	}
	raw, err := os.ReadFile(filepath.Join(repo, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	if !strings.Contains(s, "TMPL_HOST=127.0.0.1\n") || !strings.Contains(s, "TMPL_API_SECRET=\n") || !strings.Contains(s, "DIST_PORT=9090\n") {
		t.Errorf("unexpected synced .env content:\n%s", s)
	}
}
