package k8s

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type fakeSSHErrRunner struct {
	lastHost string
	lastCmd  string
	handler  func(hostID, command string) (stdout, stderr string, err error)
}

func (f *fakeSSHErrRunner) RunRemoteCommand(_ context.Context, hostID, command string) (string, string, error) {
	f.lastHost = hostID
	f.lastCmd = command
	if f.handler != nil {
		return f.handler(hostID, command)
	}
	return "", "", nil
}

func writeFakeKubectlScript(t *testing.T, body string) string {
	t.Helper()
	binDir := t.TempDir()
	scriptPath := filepath.Join(binDir, "kubectl")
	content := "#!/bin/sh\n" + body + "\n"
	if err := os.WriteFile(scriptPath, []byte(content), 0o700); err != nil {
		t.Fatalf("write fake kubectl: %v", err)
	}
	return binDir
}

func TestResolveKubeconfigPathsAndEnvFallbacks(t *testing.T) {
	// Default ~/.kube/config exists
	homeWithDefault := t.TempDir()
	kubeDir := filepath.Join(homeWithDefault, ".kube")
	if err := os.MkdirAll(kubeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	defaultCfg := filepath.Join(kubeDir, "config")
	if err := os.WriteFile(defaultCfg, []byte("current-context: home\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", "")
	t.Setenv("HOME", homeWithDefault)

	svc := NewService()
	if got := svc.resolveKubeconfigPaths(); !reflect.DeepEqual(got, []string{defaultCfg}) {
		t.Fatalf("resolveKubeconfigPaths(default) = %v, want [%s]", got, defaultCfg)
	}
	if got := svc.resolveKubeconfigPath(); got != defaultCfg {
		t.Fatalf("resolveKubeconfigPath(default) = %q, want %q", got, defaultCfg)
	}
	if env := svc.kubeconfigEnv(); env != nil {
		t.Fatalf("kubeconfigEnv(default) = %v, want nil", env)
	}

	// Fallback discovery when ~/.kube/config is missing
	homeFallback := t.TempDir()
	fbDir := filepath.Join(homeFallback, ".kube")
	if err := os.MkdirAll(filepath.Join(fbDir, "subdir.yaml"), 0o700); err != nil {
		t.Fatal(err)
	}
	f1 := filepath.Join(fbDir, "a.config")
	f2 := filepath.Join(fbDir, "b.YAML")
	f3 := filepath.Join(fbDir, "c.yml")
	for _, f := range []string{f1, f2, f3, filepath.Join(fbDir, "ignore.txt")} {
		if err := os.WriteFile(f, []byte(""), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", homeFallback)
	t.Setenv("KUBECONFIG", "   "+string(os.PathListSeparator)+"  ")

	wantDiscovered := []string{f1, f2, f3}
	if got := svc.resolveKubeconfigPaths(); !reflect.DeepEqual(got, wantDiscovered) {
		t.Fatalf("resolveKubeconfigPaths(fallback) = %v, want %v", got, wantDiscovered)
	}
	wantJoined := strings.Join(wantDiscovered, string(os.PathListSeparator))
	if got := svc.resolveKubeconfigPath(); got != wantJoined {
		t.Fatalf("resolveKubeconfigPath(fallback) = %q, want %q", got, wantJoined)
	}
	if env := svc.kubeconfigEnv(); !reflect.DeepEqual(env, []string{"KUBECONFIG=" + wantJoined}) {
		t.Fatalf("kubeconfigEnv(fallback) = %v, want [KUBECONFIG=%s]", env, wantJoined)
	}

	// No ~/.kube files -> returns default ~/.kube/config path
	homeEmpty := t.TempDir()
	t.Setenv("HOME", homeEmpty)
	emptyDefault := filepath.Join(homeEmpty, ".kube", "config")
	if got := svc.resolveKubeconfigPaths(); !reflect.DeepEqual(got, []string{emptyDefault}) {
		t.Fatalf("resolveKubeconfigPaths(empty) = %v, want [%s]", got, emptyDefault)
	}
	if env := svc.kubeconfigEnv(); env != nil {
		t.Fatalf("kubeconfigEnv(empty) = %v, want nil", env)
	}

	// Missing HOME -> nil paths and empty string path
	t.Setenv("HOME", "")
	if got := svc.resolveKubeconfigPaths(); got != nil {
		t.Fatalf("resolveKubeconfigPaths(no HOME) = %v, want nil", got)
	}
	if got := svc.resolveKubeconfigPath(); got != "" {
		t.Fatalf("resolveKubeconfigPath(no HOME) = %q, want empty", got)
	}

	// Single-file override returns nil kubeconfigEnv
	singleSvc := NewServiceWithConfig(defaultCfg)
	if env := singleSvc.kubeconfigEnv(); env != nil {
		t.Fatalf("kubeconfigEnv(single override) = %v, want nil", env)
	}
	if got := cleanPathList(" /a " + string(os.PathListSeparator) + "" + string(os.PathListSeparator) + " /b "); !reflect.DeepEqual(got, []string{"/a", "/b"}) {
		t.Fatalf("cleanPathList = %v, want [/a /b]", got)
	}
}

func TestOverviewMergeEdgeCasesAndErrors(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "does-not-exist.yaml")
	badYAML := filepath.Join(dir, "bad.yaml")
	cfg1 := filepath.Join(dir, "cfg1.yaml")
	cfg2 := filepath.Join(dir, "cfg2.yaml")

	if err := os.WriteFile(badYAML, []byte("clusters: [unterminated\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg1, []byte(`
current-context: ctx-a
clusters:
  - name: ""
    cluster:
      server: https://ignored.local
  - name: cl-first
    cluster:
      server: https://first.local
  - name: cl-first
    cluster:
      server: https://duplicate-ignored.local
contexts:
  - name: ""
    context:
      cluster: cl-first
  - name: ctx-a
    context:
      cluster: cl-later
      user: u1
  - name: ctx-a
    context:
      cluster: cl-first
      user: dup-ignored
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg2, []byte(`
current-context: ctx-b
clusters:
  - name: cl-later
    cluster:
      server: https://later.local
contexts:
  - name: ctx-b
    context:
      cluster: cl-first
      user: u2
      namespace: apps
`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Only malformed kubeconfig -> ov.Error set, no kubectl in PATH
	t.Setenv("PATH", t.TempDir())
	badSvc := NewServiceWithConfig(badYAML + string(os.PathListSeparator) + missing)
	badOv := badSvc.Overview(context.Background())
	if !badOv.KubeconfigFound {
		t.Fatal("expected KubeconfigFound=true for existing malformed file")
	}
	if badOv.KubectlAvailable {
		t.Fatal("expected KubectlAvailable=false when kubectl missing from PATH")
	}
	if !strings.Contains(badOv.Error, "failed to parse kubeconfig") {
		t.Fatalf("expected parse error in overview, got %q", badOv.Error)
	}

	// Malformed + missing + two valid configs -> valid contexts merged, no ov.Error, later cluster server backfilled
	joined := strings.Join([]string{missing, badYAML, cfg1, cfg2}, string(os.PathListSeparator))
	svc := NewServiceWithConfig(joined)
	svc.execFn = func(_ context.Context, _ []string, args ...string) (string, error) {
		if len(args) == 4 && args[3] == "json" {
			return `{"clientVersion":{"gitVersion":""}}`, nil
		}
		return "\n  \nClient Version: v1.31.5\nKustomize Version: v5.4.0\n", nil
	}
	ov := svc.Overview(context.Background())
	if ov.Error != "" {
		t.Fatalf("expected empty ov.Error when valid contexts exist, got %q", ov.Error)
	}
	if !ov.KubectlAvailable || ov.KubectlVersion != "Client Version: v1.31.5" {
		t.Fatalf("unexpected kubectl version detection: available=%v version=%q", ov.KubectlAvailable, ov.KubectlVersion)
	}
	if ov.CurrentContext != "ctx-a" || len(ov.Contexts) != 2 {
		t.Fatalf("unexpected merged overview: %+v", ov)
	}
	if ov.Contexts[0].Server != "https://later.local" || ov.Contexts[0].Namespace != "default" || !ov.Contexts[0].Current {
		t.Fatalf("expected ctx-a to backfill later cluster server and default ns: %+v", ov.Contexts[0])
	}
	if ov.Contexts[1].Server != "https://first.local" || ov.Contexts[1].Namespace != "apps" || ov.Contexts[1].Current {
		t.Fatalf("unexpected ctx-b: %+v", ov.Contexts[1])
	}

	// Overview detects kubectl via PATH when execFn is nil
	binDir := writeFakeKubectlScript(t, `printf '{"clientVersion":{"gitVersion":"v1.33.0"}}'`)
	t.Setenv("PATH", binDir)
	pathSvc := NewServiceWithConfig(cfg1)
	pathOv := pathSvc.Overview(context.Background())
	if !pathOv.KubectlAvailable || pathOv.KubectlVersion != "Client Version: v1.33.0" {
		t.Fatalf("expected PATH kubectl version v1.33.0, got available=%v ver=%q", pathOv.KubectlAvailable, pathOv.KubectlVersion)
	}

	// detectKubectlVersion returns empty when both attempts fail
	failSvc := NewService()
	failSvc.execFn = func(_ context.Context, _ []string, _ ...string) (string, error) {
		return "", errors.New("boom")
	}
	if ver := failSvc.detectKubectlVersion(context.Background()); ver != "" {
		t.Fatalf("expected empty version on failure, got %q", ver)
	}
}

func TestValidationHelpersEdgeCases(t *testing.T) {
	if v, err := validateKubeContext("  "); err != nil || v != "" {
		t.Fatalf("validateKubeContext blank = (%q, %v)", v, err)
	}
	if _, err := validateRequiredKubeContext("-bad"); err == nil {
		t.Fatal("expected validateRequiredKubeContext to reject invalid context")
	}
	if v, err := validateKubeNamespace("_all"); err != nil || v != "_all" {
		t.Fatalf("validateKubeNamespace(_all) = (%q, %v)", v, err)
	}
	if _, err := validateSingleNamespace("bad..ns"); err == nil {
		t.Fatal("expected validateSingleNamespace to reject invalid namespace")
	}
	if _, err := validateSingleNamespace("_all"); err == nil {
		t.Fatal("expected validateSingleNamespace to reject _all")
	}
	if _, err := validateKubeResourceName("pod name", "  "); err == nil {
		t.Fatal("expected validateKubeResourceName to reject empty")
	}
	if _, err := validateKubeResourceName("pod name", "a..b"); err == nil {
		t.Fatal("expected validateKubeResourceName to reject ..")
	}

	kindCases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{in: "", wantErr: true},
		{in: "-deploy", wantErr: true},
		{in: "a..b", wantErr: true},
		{in: "pod$", wantErr: true},
		{in: "secret", wantErr: true},
		{in: "SECRETS", wantErr: true},
		{in: "crontab", wantErr: true},
		{in: "Deploy", want: "deployment"},
		{in: "SVC", want: "service"},
		{in: "cm", want: "configmap"},
	}
	for _, tc := range kindCases {
		got, err := validateKubeKind(tc.in)
		if tc.wantErr && err == nil {
			t.Errorf("validateKubeKind(%q) expected error, got %q", tc.in, got)
		}
		if !tc.wantErr && (err != nil || got != tc.want) {
			t.Errorf("validateKubeKind(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}
}

func TestNamespacesAndPodsEdgeCases(t *testing.T) {
	ctx := context.Background()
	var seenArgs [][]string

	svc := NewService()
	svc.execFn = func(_ context.Context, _ []string, args ...string) (string, error) {
		seenArgs = append(seenArgs, append([]string(nil), args...))
		if len(args) >= 2 && args[len(args)-3] == "namespaces" {
			return `{"items":[{"metadata":{"name":"default"}},{"metadata":{"name":"sandbox"}}]}`, nil
		}
		return `{"items":[
			{
				"metadata":{"name":"pod-init-fail-msg","namespace":"ns1"},
				"spec":{"containers":[{"name":"app"}]},
				"status":{"phase":"Pending","initContainerStatuses":[{"name":"init","state":{"terminated":{"reason":"Error","exitCode":1}}}]}
			},
			{
				"metadata":{"name":"pod-init-exitcode","namespace":"ns1"},
				"spec":{"containers":[{"name":"app"}]},
				"status":{"phase":"Pending","initContainerStatuses":[{"name":"init","state":{"terminated":{"exitCode":2}}}]}
			},
			{
				"metadata":{"name":"pod-init-wait-reason","namespace":"ns1"},
				"spec":{"containers":[{"name":"app"}]},
				"status":{"phase":"Pending","initContainerStatuses":[{"name":"init","state":{"waiting":{"reason":"ImagePullBackOff"}}}]}
			},
			{
				"metadata":{"name":"pod-init-progress","namespace":"ns1"},
				"spec":{"containers":[{"name":"app"}]},
				"status":{"phase":"Pending","initContainerStatuses":[
					{"name":"init-0","state":{"terminated":{"exitCode":0}}},
					{"name":"init-1","state":{"waiting":{"reason":"PodInitializing"}}}
				]}
			},
			{
				"metadata":{"name":"pod-exitcode","namespace":"ns1"},
				"status":{"phase":"Failed","containerStatuses":[{"name":"worker","ready":false,"restartCount":3,"state":{"terminated":{"exitCode":137}}}]}
			},
			{
				"metadata":{"name":"pod-completed","namespace":"ns1"},
				"spec":{"containers":[{"name":"job"}]},
				"status":{"phase":"Succeeded","containerStatuses":[{"name":"job","ready":false,"state":{"terminated":{"reason":"Completed","exitCode":0}}}]}
			},
			{
				"metadata":{"name":"pod-running-sidecar-done","namespace":"ns1"},
				"spec":{"containers":[{"name":"main"},{"name":"init-done"}]},
				"status":{"phase":"Running","containerStatuses":[
					{"name":"main","ready":true,"state":{"running":{"startedAt":"2026-12-01T00:00:00Z"}}},
					{"name":"init-done","ready":false,"state":{"terminated":{"reason":"Completed","exitCode":0}}}
				]}
			},
			{
				"metadata":{"name":"pod-last-oom","namespace":"ns1"},
				"spec":{"containers":[{"name":"api"}]},
				"status":{"phase":"Running","containerStatuses":[
					{"name":"api","ready":false,"restartCount":1,"lastState":{"terminated":{"reason":"OOMKilled","exitCode":137}}}
				]}
			},
			{
				"metadata":{"name":"pod-nodelost","namespace":"ns1","deletionTimestamp":"2026-12-01T10:00:00Z"},
				"spec":{"containers":[{"name":"api"}]},
				"status":{"phase":"Running","reason":"NodeLost"}
			},
			{
				"metadata":{"name":"pod-evicted","namespace":"ns1"},
				"spec":{"containers":[{"name":"api"}]},
				"status":{"phase":"Failed","reason":"Evicted"}
			}
		]}`, nil
	}

	ns, err := svc.Namespaces(ctx, "prod-eu")
	if err != nil {
		t.Fatalf("Namespaces: %v", err)
	}
	if !reflect.DeepEqual(ns, []string{"default", "sandbox"}) {
		t.Fatalf("Namespaces = %v", ns)
	}

	pods, err := svc.Pods(ctx, "prod-eu", "_all")
	if err != nil {
		t.Fatalf("Pods: %v", err)
	}
	wantPhases := []string{
		"Init:Error",
		"Init:ExitCode:2",
		"Init:ImagePullBackOff",
		"Init:1/2",
		"ExitCode:137",
		"Completed",
		"Running",
		"OOMKilled",
		"NodeLost",
		"Evicted",
	}
	if len(pods) != len(wantPhases) {
		t.Fatalf("got %d pods, want %d", len(pods), len(wantPhases))
	}
	for i, want := range wantPhases {
		if pods[i].Phase != want {
			t.Errorf("pods[%d] (%s) Phase = %q, want %q", i, pods[i].Name, pods[i].Phase, want)
		}
	}
	// Container inferred from containerStatuses when spec.containers is empty
	if pods[4].Ready != "0/1" || !reflect.DeepEqual(pods[4].Containers, []string{"worker"}) || pods[4].Restarts != 3 {
		t.Fatalf("unexpected containerStatuses-only pod: %+v", pods[4])
	}
	if !reflect.DeepEqual(seenArgs[0], []string{"--context", "prod-eu", "get", "namespaces", "-o", "json"}) {
		t.Fatalf("unexpected namespaces args: %v", seenArgs[0])
	}
	if !reflect.DeepEqual(seenArgs[1], []string{"--context", "prod-eu", "--all-namespaces", "get", "pods", "-o", "json"}) {
		t.Fatalf("unexpected pods args: %v", seenArgs[1])
	}

	// Specific namespace without context
	if _, err := svc.Pods(ctx, "", "sandbox"); err != nil {
		t.Fatalf("Pods(sandbox): %v", err)
	}
	if !reflect.DeepEqual(seenArgs[2], []string{"-n", "sandbox", "get", "pods", "-o", "json"}) {
		t.Fatalf("unexpected sandbox pods args: %v", seenArgs[2])
	}

	// Error & invalid JSON paths
	svc.execFn = func(_ context.Context, _ []string, _ ...string) (string, error) {
		return "", &KubectlError{Message: "api unavailable"}
	}
	if _, err := svc.Namespaces(ctx, ""); err == nil {
		t.Fatal("expected Namespaces exec error")
	}
	if _, err := svc.Pods(ctx, "", "sandbox"); err == nil {
		t.Fatal("expected Pods exec error")
	}
	svc.execFn = func(_ context.Context, _ []string, _ ...string) (string, error) {
		return "{bad-json", nil
	}
	if _, err := svc.Namespaces(ctx, ""); err == nil {
		t.Fatal("expected Namespaces invalid JSON error")
	}
	if _, err := svc.Pods(ctx, "", "sandbox"); err == nil {
		t.Fatal("expected Pods invalid JSON error")
	}

	// Init container running state directly
	status := derivePodStatus("", "Pending", "", []rawContainerStatus{
		{Name: "init-run", State: rawContainerState{Running: &struct {
			StartedAt string `json:"startedAt"`
		}{StartedAt: "2026-12-01T00:00:00Z"}}},
	}, nil)
	if status != "Init:0/1" {
		t.Fatalf("derivePodStatus(init running) = %q, want Init:0/1", status)
	}

	// Terminated with reason "Error" and exitCode 0 still reports Error
	errStatus := derivePodStatus("", "Running", "", nil, []rawContainerStatus{
		{Name: "app", State: rawContainerState{Terminated: &struct {
			Reason   string `json:"reason"`
			ExitCode int    `json:"exitCode"`
		}{Reason: "Error", ExitCode: 0}}},
	})
	if errStatus != "Error" {
		t.Fatalf("derivePodStatus(Error exit 0) = %q, want Error", errStatus)
	}
}

func TestPodLogsAndEventsErrorPaths(t *testing.T) {
	ctx := context.Background()

	// buildPodEventsArgsWithSort without context, _all ns, and empty sortBy
	args, err := buildPodEventsArgsWithSort("", "_all", "api-1", "")
	if err != nil {
		t.Fatalf("buildPodEventsArgsWithSort: %v", err)
	}
	want := []string{"get", "events", "--field-selector", "involvedObject.name=api-1,involvedObject.kind=Pod"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args = %v, want %v", args, want)
	}
	if _, err := buildPodEventsArgsWithSort("ctx", "bad;ns", "api-1", ".lastTimestamp"); err == nil {
		t.Fatal("expected invalid namespace error")
	}
	if _, err := buildPodLogsArgsWithOptions("ctx", "bad;ns", "api-1", "", 50, false); err == nil {
		t.Fatal("expected invalid namespace error")
	}
	if _, err := buildPodLogsArgsWithOptions("bad;ctx", "ns", "api-1", "", 50, false); err == nil {
		t.Fatal("expected invalid context error")
	}

	svc := NewService()
	if _, err := svc.PodLogsForContextWithOptions(ctx, "ctx", "ns", "--bad", "", 10, false); err == nil {
		t.Fatal("expected PodLogsForContextWithOptions validation error")
	}

	// First call succeeds immediately
	svc.execFn = func(_ context.Context, _ []string, _ ...string) (string, error) {
		return "event-ok", nil
	}
	if out, err := svc.PodEvents(ctx, "ctx", "ns", "api-1"); err != nil || out != "event-ok" {
		t.Fatalf("PodEvents success = (%q, %v)", out, err)
	}

	// Cancelled context returns original error without fallback
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	svc.execFn = func(_ context.Context, _ []string, _ ...string) (string, error) {
		calls++
		return "", &KubectlError{Message: "cannot sort by .lastTimestamp"}
	}
	if _, err := svc.PodEvents(cancelCtx, "ctx", "ns", "api-1"); err == nil || calls != 1 {
		t.Fatalf("expected 1 call on cancelled ctx, got calls=%d err=%v", calls, err)
	}

	// Non-sort error returns immediately without fallback
	calls = 0
	svc.execFn = func(_ context.Context, _ []string, _ ...string) (string, error) {
		calls++
		return "", &KubectlError{Message: "forbidden"}
	}
	if _, err := svc.PodEvents(ctx, "ctx", "ns", "api-1"); err == nil || calls != 1 || err.Error() != "forbidden" {
		t.Fatalf("expected immediate forbidden error, got calls=%d err=%v", calls, err)
	}

	// Fallback 1 fails with non-sort error
	calls = 0
	svc.execFn = func(_ context.Context, _ []string, _ ...string) (string, error) {
		calls++
		if calls == 1 {
			return "", &KubectlError{Message: "jsonpath error"}
		}
		return "", &KubectlError{Message: "connection refused"}
	}
	if _, err := svc.PodEvents(ctx, "ctx", "ns", "api-1"); err == nil || calls != 2 || err.Error() != "connection refused" {
		t.Fatalf("expected fallback1 non-sort error, got calls=%d err=%v", calls, err)
	}

	// Fallback 1 also fails with sort error -> Fallback 2 runs unsorted and succeeds
	var lastArgs []string
	calls = 0
	svc.execFn = func(_ context.Context, _ []string, args ...string) (string, error) {
		calls++
		lastArgs = append([]string(nil), args...)
		if calls == 1 {
			return "", &KubectlError{Message: "sort-by failed on lastTimestamp"}
		}
		if calls == 2 {
			return "", &KubectlError{Message: "sort-by failed on creationTimestamp"}
		}
		return "unsorted-events", nil
	}
	out, err := svc.PodEvents(ctx, "ctx", "ns", "api-1")
	if err != nil || out != "unsorted-events" || calls != 3 {
		t.Fatalf("expected fallback2 success, calls=%d out=%q err=%v", calls, out, err)
	}
	for _, a := range lastArgs {
		if strings.HasPrefix(a, "--sort-by=") {
			t.Fatalf("fallback2 should omit --sort-by, got %v", lastArgs)
		}
	}

	if isKubectlSortError(nil) {
		t.Fatal("isKubectlSortError(nil) must be false")
	}
	if isKubectlSortError(errors.New("unauthorized")) {
		t.Fatal("isKubectlSortError(unauthorized) must be false")
	}
	if !isKubectlSortError(errors.New("field is not found")) {
		t.Fatal("expected field is not found to be detected as sort error")
	}
}

func TestWorkloadsAndClusterScopedResourceOps(t *testing.T) {
	ctx := context.Background()
	var calls [][]string
	svc := NewService()
	svc.execFn = func(_ context.Context, _ []string, args ...string) (string, error) {
		calls = append(calls, append([]string(nil), args...))
		if len(args) > 0 && args[0] == "--all-namespaces" {
			return `{
				"items": [
					"not-an-object",
					{"kind": "ConfigMap", "metadata": {"name": "ignored"}},
					{"kind": "Deployment", "metadata": {"name": "solo", "namespace": "a"}, "spec": {}, "status": {"readyReplicas": 1}},
					{
						"kind": "Service",
						"metadata": {"name": "lb-svc", "namespace": "a"},
						"spec": {"type": "LoadBalancer", "externalIPs": ["198.51.100.1"], "ports": [{"port": 80}]},
						"status": {"loadBalancer": {"ingress": [{"ip": "203.0.113.2"}, {"hostname": "lb.example.com"}]}}
					},
					{
						"kind": "Ingress",
						"metadata": {"name": "web-ing", "namespace": "a"},
						"spec": {"ingressClassName": "traefik", "rules": [{"host": ""}, {"host": "a.example.com"}]},
						"status": {"loadBalancer": {"ingress": [{"ip": "203.0.113.9"}, {"hostname": "ing.example.com"}]}}
					}
				]
			}`, nil
		}
		return "ok", nil
	}

	wl, err := svc.ListWorkloads(ctx, "")
	if err != nil {
		t.Fatalf("ListWorkloads all: %v", err)
	}
	if len(wl.Deployments) != 1 || wl.Deployments[0].Desired != 1 {
		t.Fatalf("expected default Desired=1, got %+v", wl.Deployments)
	}
	if len(wl.Services) != 1 || wl.Services[0].ExternalIP != "198.51.100.1,203.0.113.2,lb.example.com" || !reflect.DeepEqual(wl.Services[0].Ports, []string{"80/TCP"}) {
		t.Fatalf("unexpected service parsing: %+v", wl.Services)
	}
	if len(wl.Ingresses) != 1 || !reflect.DeepEqual(wl.Ingresses[0].Hosts, []string{"a.example.com"}) || !reflect.DeepEqual(wl.Ingresses[0].Addresses, []string{"203.0.113.9", "ing.example.com"}) {
		t.Fatalf("unexpected ingress parsing: %+v", wl.Ingresses)
	}

	// Empty and invalid JSON
	if empty, err := parseWorkloadsJSON("ns", "  \n"); err != nil || len(empty.Deployments) != 0 || empty.Namespace != "ns" {
		t.Fatalf("parseWorkloadsJSON empty = (%+v, %v)", empty, err)
	}
	if _, err := parseWorkloadsJSON("ns", "{bad"); err == nil {
		t.Fatal("expected parseWorkloadsJSON error on invalid JSON")
	}
	if _, err := svc.ListWorkloads(ctx, "bad;ns"); err == nil {
		t.Fatal("expected ListWorkloads invalid namespace error")
	}

	// Cluster-scoped Describe / GetYAML omit -n even if namespace supplied
	if _, err := svc.DescribeResource(ctx, "node", "ignored-ns", "worker-1"); err != nil {
		t.Fatalf("DescribeResource node: %v", err)
	}
	if _, err := svc.GetResourceYAML(ctx, "pv", "ignored-ns", "pv-1"); err != nil {
		t.Fatalf("GetResourceYAML pv: %v", err)
	}
	if _, err := svc.RolloutRestartDeployment(ctx, "", "api"); err != nil {
		t.Fatalf("RolloutRestartDeployment empty ns: %v", err)
	}
	if _, err := svc.ScaleDeployment(ctx, "", "api", 0); err != nil {
		t.Fatalf("ScaleDeployment 0: %v", err)
	}
	if _, err := svc.ScaleDeployment(ctx, "", "api", maxScaleReplicas); err != nil {
		t.Fatalf("ScaleDeployment max: %v", err)
	}
	if _, err := svc.DeletePod(ctx, "", "pod-1"); err != nil {
		t.Fatalf("DeletePod empty ns: %v", err)
	}

	wantTail := [][]string{
		{"describe", "node", "worker-1"},
		{"get", "persistentvolume", "pv-1", "-o", "yaml"},
		{"rollout", "restart", "deployment/api"},
		{"scale", "deployment/api", "--replicas=0"},
		{"scale", "deployment/api", "--replicas=1000"},
		{"delete", "pod", "pod-1"},
	}
	if !reflect.DeepEqual(calls[1:], wantTail) {
		t.Fatalf("cluster/empty-ns calls = %v, want %v", calls[1:], wantTail)
	}

	// Additional validation error branches
	if _, err := svc.DescribeResource(ctx, "pod", "_all", "p"); err == nil {
		t.Error("DescribeResource(_all) should fail")
	}
	if _, err := svc.DescribeResource(ctx, "pod", "ns", "--bad"); err == nil {
		t.Error("DescribeResource bad name should fail")
	}
	if _, err := svc.GetResourceYAML(ctx, "pod", "_all", "p"); err == nil {
		t.Error("GetResourceYAML(_all) should fail")
	}
	if _, err := svc.GetResourceYAML(ctx, "pod", "ns", "--bad"); err == nil {
		t.Error("GetResourceYAML bad name should fail")
	}
	if _, err := svc.RolloutRestartDeployment(ctx, "ns", "--bad"); err == nil {
		t.Error("RolloutRestartDeployment bad name should fail")
	}
	if _, err := svc.ScaleDeployment(ctx, "_all", "api", 1); err == nil {
		t.Error("ScaleDeployment(_all) should fail")
	}
	if _, err := svc.ScaleDeployment(ctx, "ns", "--bad", 1); err == nil {
		t.Error("ScaleDeployment bad name should fail")
	}
	if _, err := svc.DeletePod(ctx, "_all", "p"); err == nil {
		t.Error("DeletePod(_all) should fail")
	}

	// ListWorkloads runKubectl error
	svc.execFn = func(_ context.Context, _ []string, _ ...string) (string, error) {
		return "", &KubectlError{Message: "list failed"}
	}
	if _, err := svc.ListWorkloads(ctx, "prod"); err == nil {
		t.Fatal("expected ListWorkloads exec error")
	}
}

func TestLocalRunKubectlEnvHelpersAndLimitedBuffer(t *testing.T) {
	// limitedBuffer edge cases
	zero := &limitedBuffer{maxBytes: 0}
	if n, err := zero.Write([]byte("hello")); err != nil || n != 5 || zero.String() != "" || zero.truncated {
		t.Fatalf("unexpected zero limitedBuffer state: n=%d err=%v str=%q trunc=%v", n, err, zero.String(), zero.truncated)
	}
	lb := &limitedBuffer{maxBytes: 8}
	if _, err := lb.Write([]byte("1234")); err != nil || lb.truncated || lb.String() != "1234" {
		t.Fatalf("unexpected partial write: str=%q trunc=%v err=%v", lb.String(), lb.truncated, err)
	}
	if _, err := lb.Write([]byte("5678")); err != nil || lb.truncated {
		t.Fatalf("exact fit should not truncate: trunc=%v err=%v", lb.truncated, err)
	}
	if n, err := lb.Write([]byte("99")); err != nil || n != 2 || !lb.truncated || lb.String() != "12345678" {
		t.Fatalf("overflow write failed: n=%d str=%q trunc=%v err=%v", n, lb.String(), lb.truncated, err)
	}

	// hasJSONOutputArg
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"get", "pods", "-o=json"}, true},
		{[]string{"get", "pods", "--output=json"}, true},
		{[]string{"get", "pods", "-o", "json"}, true},
		{[]string{"get", "pods", "--output", "json"}, true},
		{[]string{"get", "pods", "-o", "yaml"}, false},
		{[]string{"get", "pods", "-o"}, false},
	} {
		if got := hasJSONOutputArg(tc.args); got != tc.want {
			t.Errorf("hasJSONOutputArg(%v) = %v, want %v", tc.args, got, tc.want)
		}
	}

	// mergeEnvOverrides
	merged := mergeEnvOverrides([]string{"A=1", "B=2", "NOEQ"}, []string{"B=20", "C=30"})
	wantMerged := []string{"A=1", "NOEQ", "B=20", "C=30"}
	if !reflect.DeepEqual(merged, wantMerged) {
		t.Fatalf("mergeEnvOverrides = %v, want %v", merged, wantMerged)
	}

	// Exercise runKubectl / runKubectlWithEnv via fake kubectl script
	script := `
case "$1" in
  env) printf "KUBECONFIG=%s" "$KUBECONFIG" ;;
  fail-stderr) echo "custom stderr failure" >&2; exit 1 ;;
  fail-silent) exit 2 ;;
  big)
    s="xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
    s="$s$s$s$s$s$s$s$s"
    s="$s$s$s$s$s$s$s$s"
    s="$s$s$s$s"
    i=0
    while [ "$i" -lt 260 ]; do
      printf '%s' "$s"
      i=$((i + 1))
    done
    ;;
  *) echo "ok:$*" ;;
esac`
	t.Setenv("PATH", writeFakeKubectlScript(t, script))
	t.Setenv("KUBECONFIG", "/old/kube")

	//nolint:staticcheck // intentionally testing nil ctx handling
	out, err := runKubectl(nil, "ping")
	if err != nil || strings.TrimSpace(out) != "ok:ping" {
		t.Fatalf("runKubectl(nil, ping) = (%q, %v)", out, err)
	}
	envOut, err := runKubectlWithEnv(context.Background(), []string{"KUBECONFIG=/new/kube"}, "env")
	if err != nil || envOut != "KUBECONFIG=/new/kube" {
		t.Fatalf("runKubectlWithEnv env override = (%q, %v)", envOut, err)
	}
	if _, err := runKubectl(context.Background(), "fail-stderr"); err == nil || err.Error() != "custom stderr failure" {
		t.Fatalf("expected stderr error, got %v", err)
	}
	if _, err := runKubectl(context.Background(), "fail-silent"); err == nil || !strings.Contains(err.Error(), "exit status 2") {
		t.Fatalf("expected exit status error, got %v", err)
	}

	bigOut, err := runKubectl(context.Background(), "big")
	if err != nil || !strings.HasSuffix(bigOut, "... [output truncated at 2 MiB]") {
		t.Fatalf("expected truncation notice on non-JSON output, err=%v len=%d", err, len(bigOut))
	}
	bigJSON, err := runKubectl(context.Background(), "big", "-o", "json")
	if err != nil || strings.Contains(bigJSON, "output truncated") || len(bigJSON) != maxKubectlOutputBytes {
		t.Fatalf("expected raw capped JSON without suffix, err=%v len=%d", err, len(bigJSON))
	}

	// Service.runKubectl routes locally when execFn and SSH are unset
	svc := NewServiceWithConfig("/custom/kc.yaml")
	localOut, err := svc.runKubectl(context.Background(), "hello")
	if err != nil || strings.TrimSpace(localOut) != "ok:--kubeconfig /custom/kc.yaml hello" {
		t.Fatalf("Service.runKubectl local = (%q, %v)", localOut, err)
	}
}

func TestSSHTransportOverviewErrorsAndNodesEdgeCases(t *testing.T) {
	ctx := context.Background()

	// SetTransportSSH without configured runner
	unconfigured := NewService()
	if err := unconfigured.SetTransportSSH("host-1"); err == nil {
		t.Fatal("expected error when sshRunner is nil")
	}

	// SetTransportSSH without host lookup accepts host and reports hostID as hostName
	noLookupRunner := &fakeSSHErrRunner{
		handler: func(hostID, command string) (string, string, error) {
			switch {
			case strings.Contains(command, "'version' '--client' '-o' 'json'"):
				return `{"clientVersion":{"gitVersion":"v1.34.0"}}`, "", nil
			case strings.Contains(command, "'config' 'current-context'"):
				return "remote-prod\n", "", nil
			case strings.Contains(command, "'config' 'view' '-o' 'json'"):
				return `{"current-context":"remote-prod","clusters":[{"name":"c1","cluster":{"server":"https://remote:6443"}}],"contexts":[{"name":"remote-prod","context":{"cluster":"c1","user":"admin"}}]}`, "", nil
			default:
				return "", "", nil
			}
		},
	}
	svc := NewService()
	svc.SetSSHRunner(noLookupRunner, nil)
	if err := svc.SetTransportSSH("host-1"); err != nil {
		t.Fatalf("SetTransportSSH without lookup failed: %v", err)
	}
	if mode, id, name := svc.Transport(); mode != "ssh" || id != "host-1" || name != "host-1" {
		t.Fatalf("Transport() = (%q, %q, %q)", mode, id, name)
	}

	ov := svc.Overview(ctx)
	if ov.Transport != "ssh" || !ov.KubectlAvailable || !ov.KubeconfigFound || ov.CurrentContext != "remote-prod" {
		t.Fatalf("unexpected SSH overview: %+v", ov)
	}
	if len(ov.Contexts) != 1 || ov.Contexts[0].Namespace != "default" || !ov.Contexts[0].Current || ov.Contexts[0].Server != "https://remote:6443" {
		t.Fatalf("unexpected SSH overview contexts: %+v", ov.Contexts)
	}

	// SSH overview fallback synthesizes context when config view fails
	noLookupRunner.handler = func(hostID, command string) (string, string, error) {
		switch {
		case strings.Contains(command, "'version' '--client' '-o' 'json'"):
			return "", "", errors.New("unsupported")
		case strings.Contains(command, "'version' '--client'"):
			return "Client Version: v1.30.0", "", nil
		case strings.Contains(command, "'config' 'current-context'"):
			return "fallback-ctx\n", "", nil
		case strings.Contains(command, "'config' 'view' '-o' 'json'"):
			return "{invalid", "", nil
		default:
			return "", "", nil
		}
	}
	ovFallback := svc.Overview(ctx)
	if ovFallback.CurrentContext != "fallback-ctx" || len(ovFallback.Contexts) != 1 || ovFallback.Contexts[0].Name != "fallback-ctx" {
		t.Fatalf("unexpected fallback SSH overview: %+v", ovFallback)
	}

	// SSH overview returns error when kubectl version fails completely
	noLookupRunner.handler = func(hostID, command string) (string, string, error) {
		return "", "ssh key locked", errors.New("exit 255")
	}
	ovErr := svc.Overview(ctx)
	if ovErr.KubectlAvailable || !strings.Contains(ovErr.Error, "ssh key locked") {
		t.Fatalf("expected SSH error overview, got %+v", ovErr)
	}

	// runKubectlOverSSH error precedence (stderr > stdout > err.Error()) and output truncation
	//nolint:staticcheck // intentionally testing nil ctx handling
	_, err := svc.runKubectlOverSSH(nil, &fakeSSHErrRunner{
		handler: func(_, _ string) (string, string, error) { return "out-msg", "", errors.New("raw-err") },
	}, "host-1", "get", "pods")
	if err == nil || err.Error() != "out-msg" {
		t.Fatalf("expected stdout fallback error message, got %v", err)
	}
	_, err = svc.runKubectlOverSSH(ctx, &fakeSSHErrRunner{
		handler: func(_, _ string) (string, string, error) { return "", "", errors.New("raw-err") },
	}, "host-1", "get", "pods")
	if err == nil || err.Error() != "raw-err" {
		t.Fatalf("expected raw err message, got %v", err)
	}
	bigSSHOut, err := svc.runKubectlOverSSH(ctx, &fakeSSHErrRunner{
		handler: func(_, _ string) (string, string, error) {
			return strings.Repeat("a", maxKubectlOutputBytes+10), "", nil
		},
	}, "host-1", "logs", "pod-1")
	if err != nil || !strings.HasSuffix(bigSSHOut, "... [output truncated at 2 MiB]") {
		t.Fatalf("expected SSH output truncation suffix, err=%v len=%d", err, len(bigSSHOut))
	}

	// Nodes edge cases: NotReady, empty role suffix, multiple sorted roles, missing InternalIP, --context
	noLookupRunner.handler = func(_, command string) (string, string, error) {
		if !strings.Contains(command, "'--context' 'prod'") {
			t.Errorf("expected --context prod in command: %s", command)
		}
		return `{"items":[
			{"metadata":{"name":"w1","labels":{"node-role.kubernetes.io/":""}},"status":{"conditions":[{"type":"Ready","status":"False"}]}},
			{"metadata":{"name":"w2","labels":{"node-role.kubernetes.io/edge":"","node-role.kubernetes.io/gpu":""}},"status":{"conditions":[{"type":"Ready","status":"True"}],"addresses":[{"type":"Hostname","address":"w2.local"}]}}
		]}`, "", nil
	}
	nodes, err := svc.Nodes(ctx, "prod")
	if err != nil {
		t.Fatalf("Nodes: %v", err)
	}
	if nodes[0].Status != "NotReady" || !reflect.DeepEqual(nodes[0].Roles, []string{"worker"}) || nodes[0].InternalIP != "" {
		t.Fatalf("unexpected node[0]: %+v", nodes[0])
	}
	if nodes[1].Status != "Ready" || !reflect.DeepEqual(nodes[1].Roles, []string{"edge", "gpu"}) || nodes[1].InternalIP != "" {
		t.Fatalf("unexpected node[1]: %+v", nodes[1])
	}

	// Nodes error paths
	if _, err := svc.Nodes(ctx, "bad;ctx"); err == nil {
		t.Fatal("expected Nodes invalid context error")
	}
	noLookupRunner.handler = func(_, _ string) (string, string, error) { return "", "err", errors.New("fail") }
	if _, err := svc.Nodes(ctx, ""); err == nil {
		t.Fatal("expected Nodes command error")
	}
	noLookupRunner.handler = func(_, _ string) (string, string, error) { return "{bad", "", nil }
	if _, err := svc.Nodes(ctx, ""); err == nil {
		t.Fatal("expected Nodes invalid JSON error")
	}
}

func TestProtectedNamespacesCreateAndCommandEdgeCases(t *testing.T) {
	ctx := context.Background()

	// BuildProtectedNamespaceSet normalization
	set := BuildProtectedNamespaceSet([]string{"  Prod-EU ", "", "   "})
	for _, want := range append([]string{"prod-eu"}, DefaultProtectedNamespaces...) {
		if !set[want] {
			t.Fatalf("expected %q in protected set: %v", want, set)
		}
	}

	runner := &fakeSSHErrRunner{}
	svc := NewService()
	svc.SetSSHRunner(runner, func(hostID string) (string, bool) { return "node-1", true })
	if err := svc.SetTransportSSH("h1"); err != nil {
		t.Fatal(err)
	}

	// CreateNamespaceWithProtected validation & protected checks
	for _, bad := range []string{"", "-bad", "bad-", "bad_ns"} {
		if _, err := svc.CreateNamespaceWithProtected(ctx, bad, nil, nil); err == nil {
			t.Errorf("CreateNamespaceWithProtected(%q) expected validation error", bad)
		}
	}
	if _, err := svc.CreateNamespaceWithProtected(ctx, "kube-system", nil, nil); err == nil {
		t.Fatal("expected default protected namespace to be rejected")
	}
	if _, err := svc.CreateNamespaceWithProtected(ctx, "STAGING", nil, []string{"staging"}); err == nil {
		t.Fatal("expected extra protected namespace (case-insensitive) to be rejected")
	}

	// AlreadyExists is treated idempotently; blank labels skipped; label error ignored gracefully
	runner.handler = func(_, command string) (string, string, error) {
		if strings.Contains(command, "'create' 'namespace' 'sandbox'") {
			return "", `Error from server (AlreadyExists): namespaces "sandbox" already exists`, errors.New("exit 1")
		}
		return "", "label failed", errors.New("exit 1")
	}
	out, err := svc.CreateNamespaceWithProtected(ctx, "sandbox", map[string]string{"": "skip", "empty": "  ", "env": "dev"}, nil)
	if err != nil || out != "namespace/sandbox already exists" {
		t.Fatalf("expected idempotent AlreadyExists output, got (%q, %v)", out, err)
	}

	// Invalid labels fail
	runner.handler = func(_, _ string) (string, string, error) { return "namespace/sandbox created", "", nil }
	if _, err := svc.CreateNamespaceWithProtected(ctx, "sandbox", map[string]string{"bad key": "val"}, nil); err == nil {
		t.Fatal("expected invalid label key error")
	}
	if _, err := svc.CreateNamespaceWithProtected(ctx, "sandbox", map[string]string{"env": "bad val!"}, nil); err == nil {
		t.Fatal("expected invalid label value error")
	}

	// Unexpected create error propagates
	runner.handler = func(_, _ string) (string, string, error) { return "", "forbidden", errors.New("exit 1") }
	if _, err := svc.CreateNamespaceWithProtected(ctx, "sandbox", nil, nil); err == nil || err.Error() != "forbidden" {
		t.Fatalf("expected forbidden create error, got %v", err)
	}

	// RunCommandWithProtected parsing, quoting, empty, verb-less, and runtime errors
	runner.handler = func(_, _ string) (string, string, error) { return "ok", "", nil }
	for _, cmd := range []string{
		"",
		"kubectl",
		`get pods -n "unterminated`,
		`get pods -n 'unterminated`,
		`--context prod`,
		`--context`,
		`--context secret get pods`,
		`get pods -n secret`,
		`proxy`,
		`port-forward pod/api 8080:80`,
		`attach pod/api`,
		`delete -n sandbox ns/KUBE-SYSTEM`,
		`delete -n sandbox ns/prod-eu`,
		`label -n sandbox ns/kube-node-lease a=b`,
		`annotate -n sandbox ns/ingress-nginx a=b`,
		`patch -n sandbox ns/cert-manager -p '{}'`,
		`cp -n sandbox kube-public/pod-1:/tmp/a /tmp/b`,
	} {
		if _, err := svc.RunCommandWithProtected(ctx, cmd, "sandbox", []string{"Prod-EU"}); err == nil {
			t.Errorf("expected command %q to fail or be blocked", cmd)
		}
	}

	// Allowed edge cases: --all-namespaces=false, -v4, --context=prod, quoted/escaped args
	for _, cmd := range []string{
		`--context=prod -v4 get pods -n sandbox --all-namespaces=false`,
		`get pods -n "sandbox" --selector app\=web`,
		`cp -n sandbox ./local.txt sandbox/pod-1:/tmp/local.txt`,
		`get pods -n sandbox --`,
	} {
		if res, err := svc.RunCommandWithProtected(ctx, cmd, "sandbox", []string{"Prod-EU"}); err != nil || !res.OK {
			t.Errorf("expected command %q to succeed, got err=%v res=%+v", cmd, err, res)
		}
	}

	// RunCommandWithProtected runtime error populates Error and Output
	runner.handler = func(_, _ string) (string, string, error) { return "", "cluster down", errors.New("exit 1") }
	res, err := svc.RunCommandWithProtected(ctx, "get pods -n sandbox", "sandbox", nil)
	if err == nil || res.OK || res.Error != "cluster down" {
		t.Fatalf("expected runtime failure result, got res=%+v err=%v", res, err)
	}

	// splitKubectlCommand escape, mixed quotes, and whitespace edge cases
	parts, err := splitKubectlCommand("kubectl\tget\n'a\"b' \"c'd\" e\\ f")
	if err != nil {
		t.Fatalf("splitKubectlCommand: %v", err)
	}
	wantParts := []string{"kubectl", "get", `a"b`, `c'd`, "e f"}
	if !reflect.DeepEqual(parts, wantParts) {
		t.Fatalf("splitKubectlCommand = %v, want %v", parts, wantParts)
	}

	// argReferencesSecret and isTruthyKubectlBool edge cases
	if argReferencesSecret("   ") {
		t.Fatal("blank token must not reference secret")
	}
	if !argReferencesSecret("https://x/api/v1/secrets?limit=1") {
		t.Fatal("expected /secrets? query to be flagged")
	}
	if !argReferencesSecret("kind=cm,secret") {
		t.Fatal("expected comma-separated secret after = to be flagged")
	}
	if !isTruthyKubectlBool("true") || !isTruthyKubectlBool("1") || isTruthyKubectlBool("false") || isTruthyKubectlBool("not-a-bool") {
		t.Fatal("unexpected isTruthyKubectlBool results")
	}
}
