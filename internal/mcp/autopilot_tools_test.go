package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestAutopilotMCPTools(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()

	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	ws, err := cfgStore.AddWorkspace("AutopilotMCP", wsDir, "Core", "claude-code")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := cfgStore.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: wsDir},
		{ID: "frontend", Name: "Frontend", Role: "frontend", Path: wsDir},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: wsDir,
		WorkspaceID:   ws.ID,
		Version:       "test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// 1. zenit_goal_create with autoDecompose + autoStart
	createArgs, _ := json.Marshal(map[string]any{
		"workspaceId":      ws.ID,
		"title":            "Ship Billing v2",
		"description":      "Add Stripe webhooks and billing UI",
		"priority":         "high",
		"autoDecompose":    true,
		"autoStart":        true,
		"autoCreatePRs":    true,
		"targetReleaseTag": "v2.0.0",
	})
	createRes := srv.dispatchTool(context.Background(), "zenit_goal_create", createArgs)
	if createRes.IsError {
		t.Fatalf("zenit_goal_create failed: %+v", createRes.Content)
	}
	var createPayload struct {
		WorkspaceID string `json:"workspaceId"`
		Goal        struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"goal"`
		CreatedTasks []struct {
			ID          string   `json:"id"`
			TargetLayer string   `json:"targetLayer"`
			DependsOn   []string `json:"dependsOn"`
		} `json:"createdTasks"`
	}
	if err := json.Unmarshal([]byte(createRes.Content[0].Text), &createPayload); err != nil {
		t.Fatalf("unmarshal create result: %v", err)
	}
	if createPayload.Goal.ID == "" || createPayload.Goal.Status != "active" {
		t.Fatalf("unexpected created goal: %+v", createPayload.Goal)
	}
	if len(createPayload.CreatedTasks) != 2 {
		t.Fatalf("expected 2 decomposed tasks, got %d", len(createPayload.CreatedTasks))
	}

	// 2. zenit_autopilot_control enable -> disable -> tick
	for _, action := range []string{"enable", "disable", "tick"} {
		ctrlArgs, _ := json.Marshal(map[string]any{
			"workspaceId": ws.ID,
			"action":      action,
		})
		ctrlRes := srv.dispatchTool(context.Background(), "zenit_autopilot_control", ctrlArgs)
		if ctrlRes.IsError {
			t.Fatalf("zenit_autopilot_control(%s) failed: %+v", action, ctrlRes.Content)
		}
	}

	// 3. zenit_goal_status returns config + goals with progress
	statusArgs, _ := json.Marshal(map[string]any{
		"workspaceId": ws.ID,
	})
	statusRes := srv.dispatchTool(context.Background(), "zenit_goal_status", statusArgs)
	if statusRes.IsError {
		t.Fatalf("zenit_goal_status failed: %+v", statusRes.Content)
	}
	var statusPayload struct {
		GoalCount int `json:"goalCount"`
		Goals     []struct {
			ID       string `json:"id"`
			Progress struct {
				TotalTasks int `json:"totalTasks"`
			} `json:"progress"`
		} `json:"goals"`
	}
	if err := json.Unmarshal([]byte(statusRes.Content[0].Text), &statusPayload); err != nil {
		t.Fatalf("unmarshal status result: %v", err)
	}
	if statusPayload.GoalCount != 1 || statusPayload.Goals[0].Progress.TotalTasks != 2 {
		t.Fatalf("unexpected goal status: %+v", statusPayload)
	}
}
