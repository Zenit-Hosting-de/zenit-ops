package k8s

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestKubeconfigReadOnlyDiscovery(t *testing.T) {
	kubePath := filepath.Join(t.TempDir(), "config")
	sample := `apiVersion: v1
kind: Config
current-context: prod-eu
clusters:
  - name: zenit-prod
    cluster:
      server: https://k8s.zenit-hosting.de:6443
contexts:
  - name: prod-eu
    context:
      cluster: zenit-prod
      user: ops-readonly
      namespace: hosting
`
	if err := os.WriteFile(kubePath, []byte(sample), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := NewServiceWithConfig(kubePath)
	ov := svc.Overview(context.Background())
	if !ov.KubeconfigFound {
		t.Fatal("expected kubeconfig to be found")
	}
	if ov.CurrentContext != "prod-eu" || len(ov.Contexts) != 1 {
		t.Fatalf("unexpected overview: %+v", ov)
	}
	if ov.Contexts[0].Server != "https://k8s.zenit-hosting.de:6443" || !ov.Contexts[0].Current {
		t.Fatalf("unexpected context entry: %+v", ov.Contexts[0])
	}
}

func TestClampTailLines(t *testing.T) {
	cases := []struct {
		in   int
		want int
	}{
		{in: -50, want: 150},
		{in: 0, want: 150},
		{in: 1, want: 10},
		{in: 9, want: 10},
		{in: 10, want: 10},
		{in: 150, want: 150},
		{in: 420, want: 420},
		{in: 1000, want: 1000},
		{in: 1001, want: 1000},
		{in: 99999, want: 1000},
	}

	for _, tc := range cases {
		if got := clampTailLines(tc.in); got != tc.want {
			t.Errorf("clampTailLines(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestPodLogsAndEventsValidation(t *testing.T) {
	svc := NewService()

	for _, badPod := range []string{"", "   ", "\t\n", "--all-namespaces"} {
		if _, err := svc.PodLogs(context.Background(), "prod-eu", "default", badPod, 100); err == nil {
			t.Errorf("PodLogs(%q) expected validation error, got nil", badPod)
		}
		if _, err := svc.PodEvents(context.Background(), "prod-eu", "default", badPod); err == nil {
			t.Errorf("PodEvents(%q) expected validation error, got nil", badPod)
		}
	}
}

func TestBuildPodLogsArgs(t *testing.T) {
	args, err := buildPodLogsArgs("prod-eu", "hosting", "api-7f9b8c-xyz", 2500)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{
		"--context", "prod-eu",
		"-n", "hosting",
		"logs", "api-7f9b8c-xyz",
		"--tail=1000",
		"--all-containers=true",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("buildPodLogsArgs = %v, want %v", args, want)
	}

	argsDefault, err := buildPodLogsArgs("", "_all", "worker-0", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantDefault := []string{
		"logs", "worker-0",
		"--tail=150",
		"--all-containers=true",
	}
	if !reflect.DeepEqual(argsDefault, wantDefault) {
		t.Fatalf("buildPodLogsArgs default = %v, want %v", argsDefault, wantDefault)
	}
}

func TestBuildPodEventsArgs(t *testing.T) {
	args, err := buildPodEventsArgs("prod-eu", "hosting", "api-7f9b8c-xyz")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{
		"--context", "prod-eu",
		"-n", "hosting",
		"get", "events",
		"--field-selector", "involvedObject.name=api-7f9b8c-xyz",
		"--sort-by=.lastTimestamp",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("buildPodEventsArgs = %v, want %v", args, want)
	}
}

func TestK8sFlagInjectionAndKubeconfigOverride(t *testing.T) {
	svc := NewServiceWithConfig("/tmp/custom-kubeconfig.yaml")
	ctx := context.Background()

	// Reject flag injection and invalid chars in kubeContext
	for _, badCtx := range []string{"--kubeconfig=/etc/passwd", "-n", "prod;id", "prod context", "a..b"} {
		if _, err := svc.Namespaces(ctx, badCtx); err == nil {
			t.Errorf("Namespaces(%q) expected validation error, got nil", badCtx)
		}
		if _, err := svc.Pods(ctx, badCtx, "default"); err == nil {
			t.Errorf("Pods(ctx=%q) expected validation error, got nil", badCtx)
		}
		if _, err := buildPodLogsArgs(badCtx, "default", "api-1", 50); err == nil {
			t.Errorf("buildPodLogsArgs(ctx=%q) expected validation error, got nil", badCtx)
		}
		if _, err := buildPodEventsArgs(badCtx, "default", "api-1"); err == nil {
			t.Errorf("buildPodEventsArgs(ctx=%q) expected validation error, got nil", badCtx)
		}
	}

	// Valid ARN-style kubeContext is accepted
	if _, err := buildPodLogsArgs("arn:aws:eks:eu-central-1:123456:cluster/prod", "hosting", "api-1", 50); err != nil {
		t.Errorf("expected ARN kubeContext to be accepted, got: %v", err)
	}

	// Reject flag injection and invalid chars in namespace & podName
	for _, badNS := range []string{"-A", "--all-namespaces", "ns;id", "ns/sub", "ns=x"} {
		if _, err := svc.Pods(ctx, "prod-eu", badNS); err == nil {
			t.Errorf("Pods(ns=%q) expected validation error, got nil", badNS)
		}
		if _, err := buildPodLogsArgs("prod-eu", badNS, "api-1", 50); err == nil {
			t.Errorf("buildPodLogsArgs(ns=%q) expected validation error, got nil", badNS)
		}
	}
	for _, badPod := range []string{"-f", "api-1,status.phase=Running", "api;rm", "api/1"} {
		if _, err := buildPodEventsArgs("prod-eu", "default", badPod); err == nil {
			t.Errorf("buildPodEventsArgs(pod=%q) expected validation error, got nil", badPod)
		}
	}

	// Verify --kubeconfig is prepended when kubeconfigOverride is set
	got := svc.withKubeconfigArgs([]string{"get", "pods", "-o", "json"})
	want := []string{"--kubeconfig", "/tmp/custom-kubeconfig.yaml", "get", "pods", "-o", "json"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("withKubeconfigArgs = %v, want %v", got, want)
	}

	// Without override, args are unchanged
	plain := NewService()
	gotPlain := plain.withKubeconfigArgs([]string{"get", "pods"})
	if !reflect.DeepEqual(gotPlain, []string{"get", "pods"}) {
		t.Fatalf("plain withKubeconfigArgs = %v, want [get pods]", gotPlain)
	}
}

