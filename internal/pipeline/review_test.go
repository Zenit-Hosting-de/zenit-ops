package pipeline

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

func TestRecordAutoMergeHistorySetsOutcomeAndNotifies(t *testing.T) {
	eng, _ := newPersistenceTestEngine(t, t.TempDir())
	var mu sync.Mutex
	var notified []*PipelineRun
	eng.SetRunLifecycleCallback(func(run *PipelineRun) {
		mu.Lock()
		notified = append(notified, run)
		mu.Unlock()
	})
	add := func(id string, autoMerge bool) {
		eng.mu.Lock()
		eng.runs[id] = &runRuntime{run: &PipelineRun{
			ID: id, WorkspaceID: "ws", Status: RunDone, StartLayer: "be", AutoMergeToDevelop: autoMerge, UseWorktrees: true,
			LayerOrder: []string{"be"}, Layers: map[string]*LayerExecution{"be": {LayerID: "be", Status: StateDone}},
		}}
		eng.mu.Unlock()
	}

	cases := []struct {
		name       string
		results    []PipelineMergeLayerResult
		topErr     error
		wantStatus string
		wantErr    string
	}{
		{name: "conflict", results: []PipelineMergeLayerResult{{LayerID: "be", Error: "Merge-Konflikt in app.go"}}, wantStatus: "failed", wantErr: "Merge-Konflikt in app.go"},
		{name: "gate", topErr: errors.New("auto-merge blocked by review/verifier gate"), wantStatus: "failed", wantErr: "verifier gate"},
		{name: "dirty", results: []PipelineMergeLayerResult{{LayerID: "be", Skipped: true, Message: "Auto-Merge übersprungen für be: Haupt-Repository auf \"main\" ist nicht sauber"}}, wantStatus: "skipped", wantErr: "nicht sauber"},
		{name: "merged", results: []PipelineMergeLayerResult{{LayerID: "be", Merged: true}, {LayerID: "fe", Skipped: true, Message: "Keine Änderungen vorhanden"}}, wantStatus: "merged"},
	}
	for _, tc := range cases {
		add(tc.name, true)
		snap := eng.recordAutoMergeHistory(tc.name, "develop", tc.results, tc.topErr)
		if snap.AutoMergeStatus != tc.wantStatus {
			t.Fatalf("%s: status %q, want %q", tc.name, snap.AutoMergeStatus, tc.wantStatus)
		}
		if tc.wantErr == "" && snap.AutoMergeError != "" || !strings.Contains(snap.AutoMergeError, tc.wantErr) {
			t.Fatalf("%s: error %q, want %q", tc.name, snap.AutoMergeError, tc.wantErr)
		}
	}
	mu.Lock()
	if len(notified) != len(cases) {
		t.Fatalf("each merge outcome must emit a lifecycle notification, got %d", len(notified))
	}
	mu.Unlock()

	add("manual", false)
	snap := eng.recordAutoMergeHistory("manual", "develop", []PipelineMergeLayerResult{{LayerID: "be", Merged: true}}, nil)
	if snap.AutoMergeStatus != "" || snap.AutoMergeError != "" {
		t.Fatalf("run without auto-merge must keep the fields empty, got %q/%q", snap.AutoMergeStatus, snap.AutoMergeError)
	}
}
