package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/selfdev"
)

func createSyntheticZenitOpsRepo(t *testing.T, extraAppCSS string) string {
	t.Helper()
	root := t.TempDir()

	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	writeFile("go.mod", "module github.com/Zenit-Hosting-de/zenit-ops\n\ngo 1.24\n")
	writeFile("cmd/zenit-ops/main.go", "package main\n\nfunc main() {}\n")
	writeFile("frontend/package.json", `{"name":"zenit-ops-frontend","private":true}`+"\n")
	writeFile("frontend/src/styles.css", ":root {\n  color: var(--text);\n  background: var(--bg);\n}\n")
	if extraAppCSS != "" {
		writeFile("frontend/src/app/sample.component.css", extraAppCSS)
	} else {
		writeFile("frontend/src/app/sample.component.css", ".card {\n  background: var(--surface);\n  border: 1px solid var(--border);\n}\n")
	}

	return root
}

func TestSelfDevTool_Status(t *testing.T) {
	t.Run("non-zenit-ops repo", func(t *testing.T) {
		nonRepoDir := t.TempDir()
		srv, err := NewServer(Options{
			DataDir:       t.TempDir(),
			WorkspacePath: nonRepoDir,
			Version:       "1.19.0-test",
		})
		if err != nil {
			t.Fatalf("NewServer: %v", err)
		}
		defer srv.Close()

		res := srv.dispatchTool(context.Background(), "zenit_self_status", json.RawMessage(`{}`))
		if res.IsError {
			t.Fatalf("zenit_self_status returned unexpected error: %+v", res)
		}
		if len(res.Content) == 0 {
			t.Fatal("zenit_self_status returned empty content")
		}

		var status selfdev.Status
		if err := json.Unmarshal([]byte(res.Content[0].Text), &status); err != nil {
			t.Fatalf("unmarshal status JSON: %v\nraw:\n%s", err, res.Content[0].Text)
		}
		if status.IsZenitOpsRepo {
			t.Fatalf("expected isZenitOpsRepo=false for plain temp dir, got true (%+v)", status)
		}
		if status.CurrentVersion != "1.19.0-test" {
			t.Fatalf("expected currentVersion=1.19.0-test, got %q", status.CurrentVersion)
		}
	})

	t.Run("synthetic zenit-ops repo and validation", func(t *testing.T) {
		repoDir := createSyntheticZenitOpsRepo(t, "")
		srv, err := NewServer(Options{
			DataDir:       t.TempDir(),
			WorkspacePath: repoDir,
			Version:       "1.19.0-test",
		})
		if err != nil {
			t.Fatalf("NewServer: %v", err)
		}
		defer srv.Close()

		res := srv.dispatchTool(context.Background(), "zenit_self_status", json.RawMessage(`{"port":3333}`))
		if res.IsError {
			t.Fatalf("zenit_self_status returned unexpected error: %+v", res)
		}
		var status selfdev.Status
		if err := json.Unmarshal([]byte(res.Content[0].Text), &status); err != nil {
			t.Fatalf("unmarshal status JSON: %v\nraw:\n%s", err, res.Content[0].Text)
		}
		if !status.IsZenitOpsRepo {
			t.Fatalf("expected isZenitOpsRepo=true for synthetic zenit-ops repo, got false (%+v)", status)
		}
		if status.Prod.Port != 3333 {
			t.Fatalf("expected prod port 3333, got %d", status.Prod.Port)
		}

		// Protected path inside workspace must be rejected.
		protectedGitDir := filepath.Join(repoDir, ".git")
		if err := os.MkdirAll(protectedGitDir, 0o755); err != nil {
			t.Fatalf("mkdir .git: %v", err)
		}
		protArgs, _ := json.Marshal(map[string]any{"path": protectedGitDir})
		protRes := srv.dispatchTool(context.Background(), "zenit_self_status", protArgs)
		if !protRes.IsError {
			t.Fatalf("expected error for protected .git path, got %+v", protRes)
		}

		// Out-of-bounds path must be rejected.
		outsideArgs, _ := json.Marshal(map[string]any{"path": t.TempDir()})
		outsideRes := srv.dispatchTool(context.Background(), "zenit_self_status", outsideArgs)
		if !outsideRes.IsError {
			t.Fatalf("expected error for path outside workspace roots, got %+v", outsideRes)
		}

		// Invalid port must be rejected.
		badPortRes := srv.dispatchTool(context.Background(), "zenit_self_status", json.RawMessage(`{"port":70000}`))
		if !badPortRes.IsError {
			t.Fatalf("expected error for out-of-range port, got %+v", badPortRes)
		}
	})
}

func TestSelfDevTool_VerifyCSSOnly(t *testing.T) {
	t.Run("clean synthetic zenit-ops repo passes", func(t *testing.T) {
		repoDir := createSyntheticZenitOpsRepo(t, "")
		srv, err := NewServer(Options{
			DataDir:       t.TempDir(),
			WorkspacePath: repoDir,
			Version:       "1.19.0-test",
		})
		if err != nil {
			t.Fatalf("NewServer: %v", err)
		}
		defer srv.Close()

		res := srv.dispatchTool(context.Background(), "zenit_self_verify", json.RawMessage(`{"cssOnly":true}`))
		if res.IsError {
			t.Fatalf("expected clean cssOnly verify to pass, got error: %+v", res)
		}
		if len(res.Content) == 0 {
			t.Fatal("expected non-empty content from zenit_self_verify")
		}

		var run selfdev.Run
		if err := json.Unmarshal([]byte(res.Content[0].Text), &run); err != nil {
			t.Fatalf("unmarshal Run JSON: %v\nraw:\n%s", err, res.Content[0].Text)
		}
		if run.Status != selfdev.StatusPassed {
			t.Fatalf("expected run.Status=%q, got %q (summary=%q, err=%q)", selfdev.StatusPassed, run.Status, run.Summary, run.Error)
		}
		if run.Kind != selfdev.KindVerify {
			t.Fatalf("expected run.Kind=%q, got %q", selfdev.KindVerify, run.Kind)
		}
		if len(run.Steps) != 1 || run.Steps[0].ID != "css-audit" || run.Steps[0].Status != selfdev.StepStatusPassed || run.Steps[0].ExitCode != 0 {
			t.Fatalf("unexpected verify steps: %+v", run.Steps)
		}
	})

	t.Run("forbidden hex color #ff0000 fails with IsError=true and diagnostic JSON", func(t *testing.T) {
		badCSS := ".danger-banner {\n  color: #ff0000;\n}\n"
		repoDir := createSyntheticZenitOpsRepo(t, badCSS)
		srv, err := NewServer(Options{
			DataDir:       t.TempDir(),
			WorkspacePath: repoDir,
			Version:       "1.19.0-test",
		})
		if err != nil {
			t.Fatalf("NewServer: %v", err)
		}
		defer srv.Close()

		res := srv.dispatchTool(context.Background(), "zenit_self_verify", json.RawMessage(`{"cssOnly":true}`))
		if !res.IsError {
			t.Fatalf("expected IsError=true for forbidden hex color, got IsError=false: %+v", res)
		}
		if len(res.Content) == 0 {
			t.Fatal("expected full diagnostic JSON content on failure")
		}

		var run selfdev.Run
		if err := json.Unmarshal([]byte(res.Content[0].Text), &run); err != nil {
			t.Fatalf("expected valid Run JSON even when IsError=true: %v\nraw:\n%s", err, res.Content[0].Text)
		}
		if run.Status != selfdev.StatusFailed {
			t.Fatalf("expected run.Status=%q, got %q", selfdev.StatusFailed, run.Status)
		}
		if len(run.Steps) != 1 || run.Steps[0].Status != selfdev.StepStatusFailed || run.Steps[0].ExitCode == 0 {
			t.Fatalf("expected failed css-audit step with non-zero exitCode, got %+v", run.Steps)
		}
		diag := run.Steps[0].Output + "\n" + run.Error
		for _, want := range []string{"sample.component.css", "forbidden-hex-color", "#ff0000"} {
			if !strings.Contains(diag, want) {
				t.Errorf("expected diagnostic output to contain %q, got:\n%s", want, diag)
			}
		}
	})

	t.Run("invalid browserUrl and non-zenit-ops repo rejected", func(t *testing.T) {
		repoDir := createSyntheticZenitOpsRepo(t, "")
		srv, err := NewServer(Options{
			DataDir:       t.TempDir(),
			WorkspacePath: repoDir,
			Version:       "1.19.0-test",
		})
		if err != nil {
			t.Fatalf("NewServer: %v", err)
		}
		defer srv.Close()

		badURLRes := srv.dispatchTool(context.Background(), "zenit_self_verify", json.RawMessage(`{"cssOnly":true,"browserUrl":"file:///etc/passwd"}`))
		if !badURLRes.IsError {
			t.Fatalf("expected error for non-http browserUrl, got %+v", badURLRes)
		}

		nonRepoSrv, err := NewServer(Options{
			DataDir:       t.TempDir(),
			WorkspacePath: t.TempDir(),
			Version:       "1.19.0-test",
		})
		if err != nil {
			t.Fatalf("NewServer non-repo: %v", err)
		}
		defer nonRepoSrv.Close()

		nonRepoRes := nonRepoSrv.dispatchTool(context.Background(), "zenit_self_verify", json.RawMessage(`{"cssOnly":true}`))
		if !nonRepoRes.IsError {
			t.Fatalf("expected error for non-zenit-ops repo, got %+v", nonRepoRes)
		}
	})
}

func TestSelfDevTool_PromoteRollbackAndProtectedPaths(t *testing.T) {
	repoDir := createSyntheticZenitOpsRepo(t, "")
	dataDir := t.TempDir()
	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "1.19.0-test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// 0. Without the opt-in file the tool refuses to promote or roll back; an env var is not enough.
	t.Setenv("ZENIT_SELFDEV_MCP_PROMOTE", "1")
	offRes := srv.dispatchTool(context.Background(), "zenit_self_promote", json.RawMessage(`{"rollback":true}`))
	if !offRes.IsError || len(offRes.Content) == 0 || !strings.Contains(offRes.Content[0].Text, selfPromoteOptInFile) {
		t.Fatalf("expected opt-in error without %s, got %+v", selfPromoteOptInFile, offRes)
	}
	if err := os.WriteFile(filepath.Join(dataDir, selfPromoteOptInFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	// Default target resolution falls back to $HOME/.local/bin/zenit-ops when nothing is on PATH.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", t.TempDir())
	binDir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir bin dir: %v", err)
	}
	targetBin := filepath.Join(binDir, binaryNameForTest())
	backupBin := targetBin + ".prev"

	// 1. Rollback when no .prev backup exists -> clean error result.
	noBackupArgs, _ := json.Marshal(map[string]any{
		"rollback": true,
	})
	noBackupRes := srv.dispatchTool(context.Background(), "zenit_self_promote", noBackupArgs)
	if !noBackupRes.IsError {
		t.Fatalf("expected IsError=true when no .prev backup exists, got %+v", noBackupRes)
	}
	if len(noBackupRes.Content) == 0 || !strings.Contains(noBackupRes.Content[0].Text, ".prev") {
		t.Fatalf("expected clean .prev backup error diagnostic, got %+v", noBackupRes)
	}

	// 2. Rollback with existing .prev backup and omitted noRestart -> defaults to noRestart=true and restores atomically.
	if err := os.WriteFile(targetBin, []byte("broken-v2-binary"), 0o755); err != nil {
		t.Fatalf("write targetBin: %v", err)
	}
	if err := os.WriteFile(backupBin, []byte("good-v1-binary"), 0o755); err != nil {
		t.Fatalf("write backupBin: %v", err)
	}

	rbArgs, _ := json.Marshal(map[string]any{
		"rollback": true,
	})
	rbRes := srv.dispatchTool(context.Background(), "zenit_self_promote", rbArgs)
	if rbRes.IsError {
		t.Fatalf("expected rollback with existing backup to succeed (default noRestart=true), got %+v", rbRes)
	}
	var rbRun selfdev.Run
	if err := json.Unmarshal([]byte(rbRes.Content[0].Text), &rbRun); err != nil {
		t.Fatalf("unmarshal rollback Run JSON: %v\nraw:\n%s", err, rbRes.Content[0].Text)
	}
	if rbRun.Status != selfdev.StatusPassed || rbRun.Kind != selfdev.KindRollback || !rbRun.RolledBack {
		t.Fatalf("unexpected rollback run result: %+v", rbRun)
	}
	restoredBytes, err := os.ReadFile(targetBin)
	if err != nil {
		t.Fatalf("read restored binary: %v", err)
	}
	if string(restoredBytes) != "good-v1-binary" {
		t.Fatalf("expected restored binary content 'good-v1-binary', got %q", string(restoredBytes))
	}
	restartSkipped := false
	for _, st := range rbRun.Steps {
		if st.ID == "rollback-restart" && st.Status == selfdev.StepStatusSkipped {
			restartSkipped = true
		}
	}
	if !restartSkipped {
		t.Fatalf("expected rollback-restart step to be SKIPPED by MCP default noRestart=true, got steps=%+v", rbRun.Steps)
	}

	// 3. Protected workspace path rejection (.git).
	protectedGitDir := filepath.Join(repoDir, ".git")
	if err := os.MkdirAll(protectedGitDir, 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	protPathArgs, _ := json.Marshal(map[string]any{
		"path":     protectedGitDir,
		"rollback": true,
	})
	protPathRes := srv.dispatchTool(context.Background(), "zenit_self_promote", protPathArgs)
	if !protPathRes.IsError {
		t.Fatalf("expected protected repo path to be rejected, got %+v", protPathRes)
	}

	// 4. targetBinary and skipVerify are not accepted over MCP.
	for _, badArgs := range []map[string]any{
		{"targetBinary": filepath.Join(home, ".local", "bin", "git")},
		{"rollback": true, "targetBinary": targetBin},
		{"skipVerify": true},
	} {
		raw, _ := json.Marshal(badArgs)
		badRes := srv.dispatchTool(context.Background(), "zenit_self_promote", raw)
		if !badRes.IsError {
			t.Errorf("expected %v to be rejected, got %+v", badArgs, badRes)
		}
	}
}

func binaryNameForTest() string {
	if runtime.GOOS == "windows" {
		return "zenit-ops.exe"
	}
	return "zenit-ops"
}

func TestSelfDevTools_ListedViaJSONRPC(t *testing.T) {
	repoDir := createSyntheticZenitOpsRepo(t, "")
	srv, err := NewServer(Options{
		DataDir:       t.TempDir(),
		WorkspacePath: repoDir,
		Version:       "1.19.0-test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	var inBuf bytes.Buffer
	writeRPC := func(msg map[string]any) {
		raw, marshalErr := json.Marshal(msg)
		if marshalErr != nil {
			t.Fatalf("marshal rpc: %v", marshalErr)
		}
		inBuf.Write(raw)
		inBuf.WriteByte('\n')
	}

	writeRPC(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": protocolVersion,
			"clientInfo":      map[string]any{"name": "selfdev-test", "version": "1.0"},
		},
	})
	writeRPC(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	})
	writeRPC(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/list",
	})

	var outBuf bytes.Buffer
	if err := srv.ServeStdio(context.Background(), &inBuf, &outBuf); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}

	scanner := bufio.NewScanner(&outBuf)
	scanner.Buffer(make([]byte, 0, 64*1024), maxScanToken)

	var listResp map[string]any
	for scanner.Scan() {
		var resp map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if id, ok := resp["id"].(float64); ok && id == 2 {
			listResp = resp
			break
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan responses: %v", err)
	}
	if listResp == nil {
		t.Fatalf("missing tools/list response; raw output:\n%s", outBuf.String())
	}

	resObj, ok := listResp["result"].(map[string]any)
	if !ok {
		t.Fatalf("invalid tools/list result: %#v", listResp)
	}
	toolsSlice, ok := resObj["tools"].([]any)
	if !ok {
		t.Fatalf("invalid tools array: %#v", resObj["tools"])
	}
	if len(toolsSlice) != 96 {
		t.Fatalf("expected 96 tools in JSON-RPC tools/list, got %d", len(toolsSlice))
	}

	found := make(map[string]map[string]any, 3)
	for _, raw := range toolsSlice {
		toolObj, _ := raw.(map[string]any)
		name, _ := toolObj["name"].(string)
		switch name {
		case "zenit_self_status", "zenit_self_verify", "zenit_self_promote":
			found[name] = toolObj
		}
	}

	for _, wantName := range []string{"zenit_self_status", "zenit_self_verify", "zenit_self_promote"} {
		toolObj, ok := found[wantName]
		if !ok {
			t.Fatalf("tools/list missing expected Self-Improvement tool %q", wantName)
		}
		schema, ok := toolObj["inputSchema"].(map[string]any)
		if !ok || schema["type"] != "object" {
			t.Fatalf("tool %q has invalid inputSchema: %#v", wantName, toolObj["inputSchema"])
		}
		props, ok := schema["properties"].(map[string]any)
		if !ok {
			t.Fatalf("tool %q missing properties in inputSchema", wantName)
		}
		if wantName == "zenit_self_promote" {
			noRestartProp, ok := props["noRestart"].(map[string]any)
			if !ok {
				t.Fatalf("zenit_self_promote missing noRestart property")
			}
			if noRestartProp["default"] != true {
				t.Fatalf("expected zenit_self_promote.noRestart default=true, got %#v", noRestartProp["default"])
			}
		}
	}
}
