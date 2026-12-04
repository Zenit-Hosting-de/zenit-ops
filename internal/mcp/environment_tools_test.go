package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/environments"
)

func TestEnvironmentMCPTools(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	wsID := "ws-env-mcp"

	envStore, err := environments.NewStore(dataDir)
	if err != nil {
		t.Fatalf("environments.NewStore: %v", err)
	}
	created, err := envStore.Create(wsID, environments.Environment{
		Name:          "Billing Dev",
		Slug:          "billing-dev",
		Kind:          environments.KindDev,
		KubeNamespace: "dev",
		BaseURL:       "https://dev.billing.example.com",
		LoginURL:      "https://dev.billing.example.com/login",
		TestRoutes:    []string{"/", "/invoices"},
		Credentials: []environments.Credential{
			{
				Label:    "QA Tester",
				Role:     "qa",
				Username: "qa@billing.example.com",
				Password: "raw-cred-password-999",
				Context:  "Click 'Local Login' tab first",
			},
		},
		Database: environments.DatabaseConfig{
			Enabled:    true,
			AccessMode: environments.DBAccessDirect,
			Host:       "127.0.0.1",
			Port:       5432,
			Database:   "billing_dev",
			Username:   "billing",
			Password:   "raw-db-password-999",
			ReadOnly:   false, // MCP tool must still enforce read-only!
		},
		Links: []environments.ResourceLink{
			{Kind: "k8s_service", Label: "API Service", Target: "billing-api.dev.svc"},
		},
	})
	if err != nil {
		t.Fatalf("envStore.Create: %v", err)
	}

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: wsDir,
		WorkspaceID:   wsID,
		Version:       "test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()
	srv.SetEnvironmentStore(envStore)

	// 1. zenit_env_list returns redacted environments (NO raw passwords)
	listRes := srv.dispatchTool(context.Background(), "zenit_env_list", json.RawMessage(`{}`))
	if listRes.IsError {
		t.Fatalf("zenit_env_list failed: %+v", listRes.Content)
	}
	listText := listRes.Content[0].Text
	if strings.Contains(listText, "raw-cred-password-999") || strings.Contains(listText, "raw-db-password-999") {
		t.Fatalf("zenit_env_list leaked raw passwords:\n%s", listText)
	}
	if !strings.Contains(listText, environments.PasswordMask) || !strings.Contains(listText, "billing-dev") {
		t.Fatalf("zenit_env_list missing expected fields:\n%s", listText)
	}

	// 2. zenit_env_knowledge add (with syncToMemory=true) + list
	addArgs, _ := json.Marshal(map[string]any{
		"environmentId": created.Slug,
		"action":        "add",
		"category":      "testing",
		"title":         "Invoices Table Pagination",
		"content":       "Default page size is 25; use ?page=2 for pagination QA.",
		"tags":          []string{"invoices", "qa"},
		"source":        "browser",
		"syncToMemory":  true,
	})
	addRes := srv.dispatchTool(context.Background(), "zenit_env_knowledge", addArgs)
	if addRes.IsError {
		t.Fatalf("zenit_env_knowledge(add) failed: %+v", addRes.Content)
	}
	if !strings.Contains(addRes.Content[0].Text, "memoryEntryId") {
		t.Fatalf("expected memoryEntryId in add response: %s", addRes.Content[0].Text)
	}

	listKnowArgs, _ := json.Marshal(map[string]any{
		"environmentId": created.ID,
		"action":        "list",
	})
	listKnowRes := srv.dispatchTool(context.Background(), "zenit_env_knowledge", listKnowArgs)
	if listKnowRes.IsError {
		t.Fatalf("zenit_env_knowledge(list) failed: %+v", listKnowRes.Content)
	}
	if !strings.Contains(listKnowRes.Content[0].Text, "Invoices Table Pagination") {
		t.Fatalf("expected added knowledge in list response: %s", listKnowRes.Content[0].Text)
	}

	// Verify LTM memory received the synced entry
	memEntries := srv.memStore.Search(wsID, "Invoices Table Pagination", "")
	if len(memEntries) == 0 {
		t.Fatalf("expected synced knowledge entry in workspace LTM memory")
	}

	// 3. zenit_env_db_query ALWAYS enforces read-only even when env.Database.ReadOnly=false
	badSQLArgs, _ := json.Marshal(map[string]any{
		"environmentId": created.Slug,
		"query":         "DELETE FROM invoices WHERE id = 1",
	})
	badSQLRes := srv.dispatchTool(context.Background(), "zenit_env_db_query", badSQLArgs)
	if !badSQLRes.IsError {
		t.Fatalf("expected DELETE query to be rejected by zenit_env_db_query")
	}
	if !strings.Contains(badSQLRes.Content[0].Text, "read-only") {
		t.Fatalf("expected read-only error message, got: %s", badSQLRes.Content[0].Text)
	}

	// 4. zenit_env_context returns structured + markdown context without raw passwords
	ctxArgs, _ := json.Marshal(map[string]any{
		"environmentId": created.Slug,
	})
	ctxRes := srv.dispatchTool(context.Background(), "zenit_env_context", ctxArgs)
	if ctxRes.IsError {
		t.Fatalf("zenit_env_context failed: %+v", ctxRes.Content)
	}
	ctxText := ctxRes.Content[0].Text
	if strings.Contains(ctxText, "raw-cred-password-999") || strings.Contains(ctxText, "raw-db-password-999") {
		t.Fatalf("zenit_env_context leaked raw passwords:\n%s", ctxText)
	}
	for _, want := range []string{"Billing Dev", "dev", "qa@billing.example.com", "Invoices Table Pagination", "billing-api.dev.svc"} {
		if !strings.Contains(ctxText, want) {
			t.Fatalf("zenit_env_context missing %q:\n%s", want, ctxText)
		}
	}
}
