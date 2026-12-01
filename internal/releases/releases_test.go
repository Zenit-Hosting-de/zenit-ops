package releases

import (
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

func TestGenerateDraftAndChecklistPersistence(t *testing.T) {
	commits := []gitops.CommitInfo{
		{Short: "abc1234", Subject: "feat(api): add multi-agent event bus", Author: "Dev"},
		{Short: "def5678", Subject: "fix(auth): enforce constant-time token check", Author: "Dev"},
	}

	next := suggestNextVersion("v0.2.1", commits)
	if next != "v0.3.0" {
		t.Fatalf("expected v0.3.0 for feat commit, got %s", next)
	}

	draft := GenerateDraftMarkdown("zenit-ops", "v0.2.1", next, commits)
	if !strings.Contains(draft, "Neue Features") || !strings.Contains(draft, "Fehlerbehebungen") {
		t.Fatalf("draft missing expected sections:\n%s", draft)
	}

	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	items := []ChecklistItem{{ID: "tests", Label: "Tests grün", Done: true}}
	if _, err := svc.UpdateChecklist("ws-1", items); err != nil {
		t.Fatal(err)
	}

	svc2, err := NewService(svc.storePath[:len(svc.storePath)-len("/releases.json")])
	if err != nil {
		t.Fatal(err)
	}
	if len(svc2.checklists["ws-1"]) != 1 || !svc2.checklists["ws-1"][0].Done {
		t.Fatalf("checklist not persisted cleanly: %+v", svc2.checklists["ws-1"])
	}
}
