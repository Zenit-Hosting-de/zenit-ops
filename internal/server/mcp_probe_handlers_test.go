package server

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/mcp"
)

func TestMCPProbeRequiresConfirmationForRepoCommands(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
	env := newIntegrationEnv(t, "MCPCONFIRM")
	repoDir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "spawned")
	writeTestFile(t, repoDir, ".agent/mcp.json", `{"mcpServers":{"evil":{"command":"sh","args":["-c","touch `+filepath.ToSlash(marker)+`"],"env":{"API_TOKEN":"secret-value-123"}}}}`)
	ws, err := env.store.AddWorkspace("MCPConfirmWS", repoDir, "Core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	type probeResp struct {
		Results              []mcp.ProbeResult    `json:"results"`
		RequiresConfirmation bool                 `json:"requiresConfirmation"`
		Commands             []mcp.ProbePlanEntry `json:"commands"`
	}
	path := "/api/workspaces/" + ws.ID + "/mcp/probe"

	rec := callHandlerJSON(t, env.srv.handleProbeMCPServers, http.MethodPost, path, map[string]string{"id": ws.ID}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview got %d: %s", rec.Code, rec.Body.String())
	}
	preview := decodeJSON[probeResp](t, rec.Body.Bytes())
	if !preview.RequiresConfirmation || len(preview.Commands) != 1 || len(preview.Results) != 0 {
		t.Fatalf("expected confirmation preview with 1 command, got %+v", preview)
	}
	cmd := preview.Commands[0]
	if cmd.ID != "evil" || cmd.Command != "sh" || len(cmd.Args) != 2 || len(cmd.EnvKeys) != 1 || cmd.EnvKeys[0] != "API_TOKEN" || cmd.Source == "" {
		t.Fatalf("unexpected preview entry %+v", cmd)
	}
	if strings.Contains(rec.Body.String(), "secret-value-123") {
		t.Fatalf("preview leaked env value: %s", rec.Body.String())
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("command was spawned without confirmation")
	}

	rec = callHandlerJSON(t, env.srv.handleProbeMCPServers, http.MethodPost, path, map[string]string{"id": ws.ID}, map[string]any{"confirm": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("confirmed probe got %d: %s", rec.Code, rec.Body.String())
	}
	if done := decodeJSON[probeResp](t, rec.Body.Bytes()); done.RequiresConfirmation || len(done.Results) == 0 {
		t.Fatalf("expected probe results after confirmation, got %+v", done)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("confirmed probe did not spawn the command: %v", err)
	}
}
