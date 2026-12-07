package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/environments"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/k8s"
)

func TestEnvironmentHandlersPresetCRUDAndRedaction(t *testing.T) {
	env := newIntegrationEnv(t, "test-env-token")
	wsDir := t.TempDir()

	wsRaw := env.doJSON(t, http.MethodPost, "/api/workspaces", map[string]any{
		"name": "Demo App",
		"path": wsDir,
	}, http.StatusCreated)
	ws := decodeJSON[config.Workspace](t, wsRaw)

	// 1. Preset creation creates app (prod) + dev (dev)
	presetRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/environments/preset", map[string]any{
		"projectName":   "Demo App",
		"prodNamespace": "app",
		"devNamespace":  "dev",
		"prodUrl":       "https://app.example.com",
		"devUrl":        "https://dev.example.com",
	}, http.StatusCreated)
	presetResp := decodeJSON[struct {
		Environments []environments.Environment `json:"environments"`
	}](t, presetRaw)
	if len(presetResp.Environments) != 2 {
		t.Fatalf("expected 2 preset environments, got %d", len(presetResp.Environments))
	}
	if presetResp.Environments[0].KubeNamespace != "app" || presetResp.Environments[1].KubeNamespace != "dev" {
		t.Fatalf("unexpected preset namespaces: %+v", presetResp.Environments)
	}

	// Re-running preset should not duplicate existing slugs
	presetAgainRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/environments/preset", map[string]any{
		"projectName":   "Demo App",
		"prodNamespace": "app",
		"devNamespace":  "dev",
	}, http.StatusCreated)
	presetAgainResp := decodeJSON[struct {
		Environments []environments.Environment `json:"environments"`
	}](t, presetAgainRaw)
	if len(presetAgainResp.Environments) != 0 {
		t.Fatalf("expected 0 duplicate preset environments, got %d", len(presetAgainResp.Environments))
	}

	// 2. Create custom environment with credential & DB passwords -> response MUST redact both
	const credSecret = "SuperSecretCredPass!99"
	const dbSecret = "SuperSecretDBPass!42"
	createRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/environments", map[string]any{
		"name":          "Staging",
		"slug":          "staging",
		"kind":          "staging",
		"kubeNamespace": "app-staging",
		"baseUrl":       "https://staging.example.com",
		"credentials": []map[string]any{
			{
				"label":    "QA Admin",
				"role":     "admin",
				"username": "qa@example.com",
				"password": credSecret,
				"loginUrl": "https://staging.example.com/login",
			},
		},
		"database": map[string]any{
			"enabled":    true,
			"engine":     "postgres",
			"accessMode": "direct",
			"host":       "127.0.0.1",
			"port":       5432,
			"database":   "staging_db",
			"username":   "staging_user",
			"password":   dbSecret,
			"readOnly":   true,
		},
	}, http.StatusCreated)

	if strings.Contains(string(createRaw), credSecret) || strings.Contains(string(createRaw), dbSecret) {
		t.Fatalf("plaintext password leaked in create response: %s", string(createRaw))
	}
	created := decodeJSON[environments.Environment](t, createRaw)
	if len(created.Credentials) != 1 || created.Credentials[0].Password != environments.PasswordMask || !created.Credentials[0].HasPassword {
		t.Fatalf("expected redacted credential password, got %+v", created.Credentials)
	}
	if created.Database.Password != environments.PasswordMask || !created.Database.HasPassword {
		t.Fatalf("expected redacted db password, got %+v", created.Database)
	}

	// 3. List environments -> also redacted
	listRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/environments", nil, http.StatusOK)
	if strings.Contains(string(listRaw), credSecret) || strings.Contains(string(listRaw), dbSecret) {
		t.Fatalf("plaintext password leaked in list response: %s", string(listRaw))
	}
	listResp := decodeJSON[struct {
		Environments []environments.Environment `json:"environments"`
	}](t, listRaw)
	if len(listResp.Environments) != 3 {
		t.Fatalf("expected 3 environments, got %d", len(listResp.Environments))
	}

	// 4. Update environment with masked passwords -> preserves raw passwords in store!
	created.Description = "Updated staging description"
	updateRaw := env.doJSON(t, http.MethodPut, "/api/workspaces/"+ws.ID+"/environments/"+created.ID, created, http.StatusOK)
	if strings.Contains(string(updateRaw), credSecret) || strings.Contains(string(updateRaw), dbSecret) {
		t.Fatalf("plaintext password leaked in update response: %s", string(updateRaw))
	}
	updated := decodeJSON[environments.Environment](t, updateRaw)
	if updated.Description != "Updated staging description" {
		t.Fatalf("expected updated description, got %q", updated.Description)
	}

	stored, ok := env.srv.deps.Environments.Get(ws.ID, created.ID)
	if !ok {
		t.Fatalf("expected stored environment to exist")
	}
	if len(stored.Credentials) != 1 || stored.Credentials[0].Password != credSecret {
		t.Fatalf("expected credential password to be preserved on update, got %q", stored.Credentials[0].Password)
	}
	if stored.Database.Password != dbSecret {
		t.Fatalf("expected db password to be preserved on update, got %q", stored.Database.Password)
	}

	// 5. Delete environment
	delRaw := env.doJSON(t, http.MethodDelete, "/api/workspaces/"+ws.ID+"/environments/"+created.ID, nil, http.StatusOK)
	delResp := decodeJSON[map[string]string](t, delRaw)
	if delResp["deleted"] != created.ID {
		t.Fatalf("expected deleted=%q, got %+v", created.ID, delResp)
	}
}

func TestEnvironmentHandlersKnowledgeAndMemorySync(t *testing.T) {
	env := newIntegrationEnv(t, "test-know-token")
	wsDir := t.TempDir()

	wsRaw := env.doJSON(t, http.MethodPost, "/api/workspaces", map[string]any{
		"name": "Knowledge App",
		"path": wsDir,
	}, http.StatusCreated)
	ws := decodeJSON[config.Workspace](t, wsRaw)

	createdRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/environments", map[string]any{
		"name":          "Dev",
		"slug":          "dev",
		"kind":          "dev",
		"kubeNamespace": "dev",
	}, http.StatusCreated)
	created := decodeJSON[environments.Environment](t, createdRaw)

	// Add knowledge entry -> synced to LTM memory store
	addRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/environments/"+created.ID+"/knowledge", map[string]any{
		"category": "auth",
		"title":    "Keycloak SSO Redirect",
		"content":  "Login redirects to /realms/dev/protocol/openid-connect before returning to /dashboard.",
		"tags":     []string{"sso", "keycloak"},
		"source":   "browser",
	}, http.StatusCreated)
	addResp := decodeJSON[struct {
		Entry       environments.KnowledgeEntry `json:"entry"`
		Environment environments.Environment    `json:"environment"`
	}](t, addRaw)
	if addResp.Entry.ID == "" || addResp.Entry.Title != "Keycloak SSO Redirect" {
		t.Fatalf("unexpected knowledge entry: %+v", addResp.Entry)
	}
	if len(addResp.Environment.Knowledge) != 1 {
		t.Fatalf("expected 1 knowledge entry on environment, got %d", len(addResp.Environment.Knowledge))
	}

	// Verify LTM memory sync
	memEntries := env.srv.deps.Memory.List(ws.ID, "")
	foundMem := false
	for _, m := range memEntries {
		if strings.Contains(m.Title, "Keycloak SSO Redirect") {
			hasEnvTag := false
			hasCatTag := false
			for _, tag := range m.Tags {
				if tag == "env:dev" {
					hasEnvTag = true
				}
				if tag == "auth" {
					hasCatTag = true
				}
			}
			if hasEnvTag && hasCatTag {
				foundMem = true
				break
			}
		}
	}
	if !foundMem {
		t.Fatalf("expected environment knowledge to be synced into LTM memory with tags [env:dev, auth], got %+v", memEntries)
	}

	// Delete knowledge entry
	delRaw := env.doJSON(t, http.MethodDelete, "/api/workspaces/"+ws.ID+"/environments/"+created.ID+"/knowledge/"+addResp.Entry.ID, nil, http.StatusOK)
	delResp := decodeJSON[map[string]string](t, delRaw)
	if delResp["deleted"] != addResp.Entry.ID {
		t.Fatalf("expected deleted=%q, got %+v", addResp.Entry.ID, delResp)
	}
}

func TestEnvironmentHandlersDBSafetyK8sAndBrowserQA(t *testing.T) {
	env := newIntegrationEnv(t, "test-ops-token")
	env.srv.deps.Registry.Register(&stubServerProvider{})
	wsDir := t.TempDir()

	wsRaw := env.doJSON(t, http.MethodPost, "/api/workspaces", map[string]any{
		"name":     "Ops App",
		"path":     wsDir,
		"provider": "stub-subagent",
	}, http.StatusCreated)
	ws := decodeJSON[config.Workspace](t, wsRaw)

	// Create prod environment (read-only DB enforced)
	prodRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/environments", map[string]any{
		"name":          "Production",
		"slug":          "app",
		"kind":          "prod",
		"protected":     true,
		"kubeNamespace": "app",
		"baseUrl":       "https://app.example.com",
		"credentials": []map[string]any{
			{
				"label":    "ReadOnly QA",
				"username": "ro@example.com",
				"password": "DoNotLeakThisPassword!",
			},
		},
		"database": map[string]any{
			"enabled":    true,
			"engine":     "postgres",
			"accessMode": "direct",
			"host":       "127.0.0.1",
			"port":       5432,
			"database":   "prod_db",
			"username":   "ro_user",
			"readOnly":   true,
		},
	}, http.StatusCreated)
	prod := decodeJSON[environments.Environment](t, prodRaw)

	// 1. DB Query safety rejection on prod/read-only (DROP TABLE -> 400 + ok: false)
	dropRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/environments/"+prod.ID+"/db/query", map[string]any{
		"query": "DROP TABLE users;",
	}, http.StatusBadRequest)
	dropRes := decodeJSON[environments.DBQueryResult](t, dropRaw)
	if dropRes.OK || dropRes.Error == "" {
		t.Fatalf("expected ok=false with safety error, got %+v", dropRes)
	}

	// Empty query -> 400
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/environments/"+prod.ID+"/db/query", map[string]any{
		"query": "   ",
	}, http.StatusBadRequest)

	// 2. K8s endpoint returns graceful 200 OK even when kubectl/cluster isn't configured
	k8sRaw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/environments/"+prod.ID+"/k8s", nil, http.StatusOK)
	k8sResp := decodeJSON[struct {
		Namespace   string               `json:"namespace"`
		KubeContext string               `json:"kubeContext"`
		Pods        []k8s.PodInfo        `json:"pods"`
		Deployments []k8s.DeploymentInfo `json:"deployments"`
		Services    []k8s.ServiceInfo    `json:"services"`
		Ingresses   []k8s.IngressInfo    `json:"ingresses"`
		Error       string               `json:"error"`
	}](t, k8sRaw)
	if k8sResp.Namespace != "app" {
		t.Fatalf("expected namespace=app, got %q", k8sResp.Namespace)
	}
	if k8sResp.Pods == nil || k8sResp.Deployments == nil || k8sResp.Services == nil || k8sResp.Ingresses == nil {
		t.Fatalf("expected non-nil slices in k8s response, got %+v", k8sResp)
	}

	// 3. Browser test (ai_qa) enqueues a runner job and returns 202
	qaRaw := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/environments/"+prod.ID+"/browser-test", map[string]any{
		"mode":         "ai_qa",
		"credentialId": prod.Credentials[0].ID,
		"instructions": "Check dashboard login flow and console errors.",
	}, http.StatusAccepted)
	if strings.Contains(string(qaRaw), "DoNotLeakThisPassword!") {
		t.Fatalf("plaintext password leaked in browser-test response: %s", string(qaRaw))
	}
	qaResp := decodeJSON[struct {
		Mode    string `json:"mode"`
		Status  string `json:"status"`
		JobID   string `json:"jobId"`
		Message string `json:"message"`
	}](t, qaRaw)
	if qaResp.Mode != "ai_qa" || qaResp.Status != "queued" || qaResp.JobID == "" {
		t.Fatalf("unexpected ai_qa response: %+v", qaResp)
	}
	t.Cleanup(func() {
		env.wsRunner.CancelJob(ws.ID, qaResp.JobID)
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, _, err := env.wsRunner.WaitJob(waitCtx, qaResp.JobID); err != nil {
			t.Errorf("wait for ai_qa job %s cleanup: %v", qaResp.JobID, err)
		}
	})
}

func TestEnvironmentHealthBlocksOwnPort(t *testing.T) {
	t.Setenv("ZENIT_OPS_PORT", "4310")
	env := newIntegrationEnv(t, "test-env-token")
	ws := decodeJSON[config.Workspace](t, env.doJSON(t, http.MethodPost, "/api/workspaces", map[string]any{
		"name": "Self", "path": t.TempDir(),
	}, http.StatusCreated))
	created := decodeJSON[environments.Environment](t, env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/environments", map[string]any{
		"name": "Self", "slug": "self", "kind": "dev", "healthUrl": "http://127.0.0.1:4310/api/health",
	}, http.StatusCreated))

	res := decodeJSON[environments.HealthProbeResult](t, env.doJSON(t, http.MethodPost,
		"/api/workspaces/"+ws.ID+"/environments/"+created.ID+"/health", nil, http.StatusOK))
	if res.OK || !strings.Contains(res.Error, "eigenen Zenit-Ops-Port") {
		t.Fatalf("own-port probe not blocked: %+v", res)
	}
}
