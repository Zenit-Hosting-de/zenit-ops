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
      server: https://k8s.example.com:6443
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
	if ov.Contexts[0].Server != "https://k8s.example.com:6443" || !ov.Contexts[0].Current {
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
		"--prefix=true",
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
		"--prefix=true",
	}
	if !reflect.DeepEqual(argsDefault, wantDefault) {
		t.Fatalf("buildPodLogsArgs default = %v, want %v", argsDefault, wantDefault)
	}

	// Container-specific & previous container logs
	argsContainer, err := buildPodLogsArgsWithOptions("prod-eu", "hosting", "api-1", "sidecar", 50, true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantContainer := []string{
		"--context", "prod-eu",
		"-n", "hosting",
		"logs", "api-1",
		"--tail=50",
		"-c", "sidecar",
		"--previous",
	}
	if !reflect.DeepEqual(argsContainer, wantContainer) {
		t.Fatalf("buildPodLogsArgsWithOptions = %v, want %v", argsContainer, wantContainer)
	}

	// Reject flag injection in container name
	if _, err := buildPodLogsArgsWithOptions("prod-eu", "hosting", "api-1", "--all-containers", 50, false); err == nil {
		t.Fatal("expected validation error for flag-like container name")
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
		"--field-selector", "involvedObject.name=api-7f9b8c-xyz,involvedObject.kind=Pod",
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

	// Verify --kubeconfig is prepended when single-file kubeconfigOverride is set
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

func TestMultiFileKubeconfigOverviewAndEnv(t *testing.T) {
	dir := t.TempDir()
	cfg1 := filepath.Join(dir, "config-eu")
	cfg2 := filepath.Join(dir, "config-us")

	if err := os.WriteFile(cfg1, []byte(`apiVersion: v1
kind: Config
current-context: prod-eu
clusters:
  - name: eu-cluster
    cluster:
      server: https://eu.k8s.local:6443
contexts:
  - name: prod-eu
    context:
      cluster: eu-cluster
      user: eu-ops
      namespace: hosting
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg2, []byte(`apiVersion: v1
kind: Config
current-context: prod-us
clusters:
  - name: us-cluster
    cluster:
      server: https://us.k8s.local:6443
contexts:
  - name: prod-us
    context:
      cluster: us-cluster
      user: us-ops
      namespace: edge
`), 0o600); err != nil {
		t.Fatal(err)
	}

	joined := cfg1 + string(os.PathListSeparator) + cfg2
	t.Setenv("KUBECONFIG", joined)

	var seenVersionArgs []string
	svc := NewService()
	svc.execFn = func(_ context.Context, extraEnv []string, args ...string) (string, error) {
		seenVersionArgs = append([]string(nil), args...)
		// Must pass full multi-file KUBECONFIG env without dropping files after parts[0]
		foundEnv := false
		for _, kv := range extraEnv {
			if kv == "KUBECONFIG="+joined {
				foundEnv = true
			}
		}
		if !foundEnv {
			t.Errorf("expected KUBECONFIG=%s in extraEnv, got %v", joined, extraEnv)
		}
		return `{"clientVersion":{"gitVersion":"v1.32.1"}}`, nil
	}

	ov := svc.Overview(context.Background())
	if !ov.KubeconfigFound {
		t.Fatal("expected KubeconfigFound=true")
	}
	if ov.KubeconfigPath != joined {
		t.Fatalf("KubeconfigPath = %q, want %q", ov.KubeconfigPath, joined)
	}
	if ov.CurrentContext != "prod-eu" {
		t.Fatalf("CurrentContext = %q, want prod-eu (first file wins)", ov.CurrentContext)
	}
	if len(ov.Contexts) != 2 {
		t.Fatalf("expected 2 merged contexts across KUBECONFIG files, got %+v", ov.Contexts)
	}
	if ov.Contexts[1].Name != "prod-us" || ov.Contexts[1].Server != "https://us.k8s.local:6443" {
		t.Fatalf("second kubeconfig file was dropped: %+v", ov.Contexts)
	}
	if ov.KubectlVersion != "Client Version: v1.32.1" {
		t.Fatalf("KubectlVersion = %q, want Client Version: v1.32.1", ov.KubectlVersion)
	}
	for _, arg := range seenVersionArgs {
		if arg == "--short" {
			t.Fatalf("deprecated --short flag must never be used: %v", seenVersionArgs)
		}
	}

	// Multi-file override passed via NewServiceWithConfig uses KUBECONFIG env rather than --kubeconfig
	multiSvc := NewServiceWithConfig(joined)
	if got := multiSvc.withKubeconfigArgs([]string{"get", "pods"}); !reflect.DeepEqual(got, []string{"get", "pods"}) {
		t.Fatalf("multi-file override should not pass --kubeconfig flag, got %v", got)
	}
	if env := multiSvc.kubeconfigEnv(); !reflect.DeepEqual(env, []string{"KUBECONFIG=" + joined}) {
		t.Fatalf("multi-file override kubeconfigEnv = %v", env)
	}
}

func TestParsePodsJSON_DetailedStatusesAndContainers(t *testing.T) {
	raw := `{
  "items": [
    {
      "metadata": {"name": "pod-terminating", "namespace": "prod", "deletionTimestamp": "2026-12-01T10:00:00Z"},
      "spec": {"nodeName": "node-1", "containers": [{"name": "app"}, {"name": "envoy"}]},
      "status": {
        "phase": "Running",
        "containerStatuses": [
          {"name": "app", "ready": true, "restartCount": 0, "state": {"running": {"startedAt": "2026-12-01T09:00:00Z"}}},
          {"name": "envoy", "ready": true, "restartCount": 1, "state": {"running": {"startedAt": "2026-12-01T09:00:00Z"}}}
        ]
      }
    },
    {
      "metadata": {"name": "pod-crash", "namespace": "prod"},
      "spec": {"nodeName": "node-2", "containers": [{"name": "api"}]},
      "status": {
        "phase": "Running",
        "containerStatuses": [
          {"name": "api", "ready": false, "restartCount": 5, "state": {"waiting": {"reason": "CrashLoopBackOff"}}}
        ]
      }
    },
    {
      "metadata": {"name": "pod-oom", "namespace": "prod"},
      "spec": {"nodeName": "node-2", "containers": [{"name": "worker"}]},
      "status": {
        "phase": "Failed",
        "containerStatuses": [
          {"name": "worker", "ready": false, "restartCount": 2, "state": {"terminated": {"reason": "OOMKilled", "exitCode": 137}}}
        ]
      }
    },
    {
      "metadata": {"name": "pod-imgpull", "namespace": "prod"},
      "spec": {"containers": [{"name": "web"}]},
      "status": {
        "phase": "Pending",
        "containerStatuses": [
          {"name": "web", "ready": false, "restartCount": 0, "state": {"waiting": {"reason": "ImagePullBackOff"}}}
        ]
      }
    },
    {
      "metadata": {"name": "pod-cfgerr", "namespace": "prod"},
      "spec": {"containers": [{"name": "cfg"}]},
      "status": {
        "phase": "Pending",
        "containerStatuses": [
          {"name": "cfg", "ready": false, "restartCount": 0, "state": {"waiting": {"reason": "CreateContainerConfigError"}}}
        ]
      }
    }
  ]
}`
	pods, err := parsePodsJSON(raw)
	if err != nil {
		t.Fatalf("parsePodsJSON: %v", err)
	}
	if len(pods) != 5 {
		t.Fatalf("expected 5 pods, got %d", len(pods))
	}
	wantPhases := []string{"Terminating", "CrashLoopBackOff", "OOMKilled", "ImagePullBackOff", "CreateContainerConfigError"}
	for i, want := range wantPhases {
		if pods[i].Phase != want {
			t.Errorf("pods[%d] (%s) Phase = %q, want %q", i, pods[i].Name, pods[i].Phase, want)
		}
	}
	if !reflect.DeepEqual(pods[0].Containers, []string{"app", "envoy"}) {
		t.Fatalf("pods[0].Containers = %v, want [app envoy]", pods[0].Containers)
	}
	if pods[0].Ready != "2/2" || pods[0].Restarts != 1 {
		t.Fatalf("unexpected pods[0] ready/restarts: %+v", pods[0])
	}
}

func TestPodEventsFallbackSorting(t *testing.T) {
	var calls [][]string
	svc := NewService()
	svc.execFn = func(_ context.Context, _ []string, args ...string) (string, error) {
		calls = append(calls, append([]string(nil), args...))
		if len(calls) == 1 {
			return "", &KubectlError{Message: "Error from server: cannot sort by .lastTimestamp: field is not found"}
		}
		return "LAST SEEN   TYPE   REASON   MESSAGE\n1m   Normal   Scheduled   Successfully assigned", nil
	}

	out, err := svc.PodEvents(context.Background(), "prod-eu", "hosting", "api-1")
	if err != nil {
		t.Fatalf("PodEvents expected fallback success, got: %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 kubectl calls (initial + creationTimestamp fallback), got %d", len(calls))
	}
	if calls[1][len(calls[1])-1] != "--sort-by=.metadata.creationTimestamp" {
		t.Fatalf("unexpected fallback args: %v", calls[1])
	}
	if out == "" {
		t.Fatal("expected non-empty events output")
	}
}

func TestDeepK8sOperationsAndValidation(t *testing.T) {
	ctx := context.Background()
	var recorded [][]string
	svc := NewService()
	svc.execFn = func(_ context.Context, _ []string, args ...string) (string, error) {
		recorded = append(recorded, append([]string(nil), args...))
		if len(args) >= 2 && args[len(args)-1] == "json" {
			return `{
  "items": [
    {
      "kind": "Deployment",
      "metadata": {"name": "zenit-api", "namespace": "prod", "creationTimestamp": "2026-12-01T00:00:00Z"},
      "spec": {"replicas": 3},
      "status": {"readyReplicas": 2, "availableReplicas": 2, "updatedReplicas": 3}
    },
    {
      "kind": "Service",
      "metadata": {"name": "zenit-api-svc", "namespace": "prod"},
      "spec": {"type": "ClusterIP", "clusterIP": "10.96.0.15", "ports": [{"port": 8080, "protocol": "TCP"}]}
    },
    {
      "kind": "Ingress",
      "metadata": {"name": "zenit-ing", "namespace": "prod"},
      "spec": {"ingressClassName": "nginx", "rules": [{"host": "api.example.com"}]},
      "status": {"loadBalancer": {"ingress": [{"ip": "203.0.113.10"}]}}
    }
  ]
}`, nil
		}
		return "ok", nil
	}

	if err := svc.SwitchContext(ctx, "prod-eu"); err != nil {
		t.Fatalf("SwitchContext: %v", err)
	}
	wl, err := svc.ListWorkloads(ctx, "prod")
	if err != nil {
		t.Fatalf("ListWorkloads: %v", err)
	}
	if len(wl.Deployments) != 1 || wl.Deployments[0].Ready != 2 || wl.Deployments[0].Desired != 3 {
		t.Fatalf("unexpected Deployments: %+v", wl.Deployments)
	}
	if len(wl.Services) != 1 || wl.Services[0].ClusterIP != "10.96.0.15" {
		t.Fatalf("unexpected Services: %+v", wl.Services)
	}
	if len(wl.Ingresses) != 1 || len(wl.Ingresses[0].Hosts) != 1 || wl.Ingresses[0].Hosts[0] != "api.example.com" {
		t.Fatalf("unexpected Ingresses: %+v", wl.Ingresses)
	}

	if _, err := svc.DescribeResource(ctx, "deployment", "prod", "zenit-api"); err != nil {
		t.Fatalf("DescribeResource: %v", err)
	}
	if _, err := svc.GetResourceYAML(ctx, "svc", "prod", "zenit-api-svc"); err != nil {
		t.Fatalf("GetResourceYAML: %v", err)
	}
	if _, err := svc.RolloutRestartDeployment(ctx, "prod", "zenit-api"); err != nil {
		t.Fatalf("RolloutRestartDeployment: %v", err)
	}
	if _, err := svc.ScaleDeployment(ctx, "prod", "zenit-api", 4); err != nil {
		t.Fatalf("ScaleDeployment: %v", err)
	}
	if _, err := svc.DeletePod(ctx, "prod", "zenit-api-abc"); err != nil {
		t.Fatalf("DeletePod: %v", err)
	}
	if _, err := svc.PodLogsWithOptions(ctx, "prod", "zenit-api-abc", "app", 50, true); err != nil {
		t.Fatalf("PodLogsWithOptions: %v", err)
	}

	wantCalls := [][]string{
		{"config", "use-context", "prod-eu"},
		{"-n", "prod", "get", "deployments,services,ingresses", "-o", "json"},
		{"-n", "prod", "describe", "deployment", "zenit-api"},
		{"-n", "prod", "get", "service", "zenit-api-svc", "-o", "yaml"},
		{"-n", "prod", "rollout", "restart", "deployment/zenit-api"},
		{"-n", "prod", "scale", "deployment/zenit-api", "--replicas=4"},
		{"-n", "prod", "delete", "pod", "zenit-api-abc"},
		{"-n", "prod", "logs", "zenit-api-abc", "--tail=50", "-c", "app", "--previous"},
	}
	if !reflect.DeepEqual(recorded, wantCalls) {
		t.Fatalf("recorded kubectl calls =\n%v\nwant:\n%v", recorded, wantCalls)
	}

	// Input validation & security guards MUST reject injections, secrets, _all mutations, and invalid replicas
	if err := svc.SwitchContext(ctx, ""); err == nil {
		t.Error("SwitchContext empty should fail")
	}
	if err := svc.SwitchContext(ctx, "--kubeconfig=/etc/passwd"); err == nil {
		t.Error("SwitchContext flag injection should fail")
	}
	if _, err := svc.GetResourceYAML(ctx, "secret", "prod", "db-creds"); err == nil {
		t.Error("GetResourceYAML(secret) MUST be blocked")
	}
	if _, err := svc.DescribeResource(ctx, "--all", "prod", "x"); err == nil {
		t.Error("DescribeResource flag kind should fail")
	}
	if _, err := svc.RolloutRestartDeployment(ctx, "_all", "api"); err == nil {
		t.Error("RolloutRestartDeployment(_all) should fail")
	}
	if _, err := svc.ScaleDeployment(ctx, "prod", "api", -1); err == nil {
		t.Error("ScaleDeployment negative replicas should fail")
	}
	if _, err := svc.ScaleDeployment(ctx, "prod", "api", 9999); err == nil {
		t.Error("ScaleDeployment excessive replicas should fail")
	}
	if _, err := svc.DeletePod(ctx, "prod", "pod;rm -rf /"); err == nil {
		t.Error("DeletePod shell injection should fail")
	}
}

func TestCurrentContext(t *testing.T) {
	svc := NewService()
	svc.execFn = func(_ context.Context, _ []string, args ...string) (string, error) {
		if n := len(args); n < 2 || args[n-2] != "config" || args[n-1] != "current-context" {
			t.Fatalf("unexpected kubectl args %v", args)
		}
		return "prod\n", nil
	}
	if got := svc.CurrentContext(context.Background()); got != "prod" {
		t.Fatalf("CurrentContext = %q, want prod", got)
	}
}
