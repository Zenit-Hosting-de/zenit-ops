package main

import (
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

func TestLatestAutoDeployableRun(t *testing.T) {
	verified := &pipeline.PipelineRun{ID: "old", Status: pipeline.RunDone, Synthesis: &pipeline.SynthesisReport{VerifierVerdict: "APPROVED"}}
	unverified := &pipeline.PipelineRun{ID: "new", Status: pipeline.RunDone, Synthesis: &pipeline.SynthesisReport{VerifierVerdict: pipeline.VerifierVerdictUnverified}}
	running := &pipeline.PipelineRun{ID: "running", Status: pipeline.RunRunning}

	if id, err := latestAutoDeployableRun([]*pipeline.PipelineRun{running, verified}, "ws"); err != nil || id != "old" {
		t.Fatalf("want newest DONE run, got %q %v", id, err)
	}
	// The newest DONE run is unverified: never fall back to the older run (that would deploy stale code).
	if id, err := latestAutoDeployableRun([]*pipeline.PipelineRun{unverified, verified}, "ws"); err == nil {
		t.Fatalf("expected refusal for unverified newest run, got %q", id)
	}
	if _, err := latestAutoDeployableRun(nil, "ws"); err == nil {
		t.Fatal("expected error without DONE runs")
	}
}

func TestIsLoopbackHost(t *testing.T) {
	for host, want := range map[string]bool{"127.0.0.1": true, "127.1.2.3": true, "::1": true, "[::1]": true, "localhost": true, "0.0.0.0": false, "": false, "192.168.1.5": false} {
		if got := isLoopbackHost(host); got != want {
			t.Errorf("isLoopbackHost(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestTaskStatusForJob(t *testing.T) {
	cases := map[string]tasks.Status{
		string(runner.JobCompleted): tasks.StatusReview,
		string(runner.JobFailed):    tasks.StatusBacklog,
		string(runner.JobCanceled):  tasks.StatusBacklog,
	}
	for in, want := range cases {
		if got, ok := taskStatusForJob(in); !ok || got != want {
			t.Errorf("taskStatusForJob(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if _, ok := taskStatusForJob(string(runner.JobRunning)); ok {
		t.Error("a running job must not change the task status")
	}
}
