package k8s

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	defaultKubectlTimeout = 20 * time.Second
	maxKubectlOutputBytes = 2 * 1024 * 1024 // 2 MiB stdout cap
	maxKubectlStderrBytes = 64 * 1024       // 64 KiB stderr cap
)

var (
	reValidKubeContext      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@/+-]{0,252}$`)
	reValidKubeResourceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,252}$`)
	reValidKubeKind         = regexp.MustCompile(`^[a-z][a-z0-9.-]{0,62}$`)
)

var allowedKubeKinds = map[string]string{
	"pod":                     "pod",
	"pods":                    "pod",
	"po":                      "pod",
	"deployment":              "deployment",
	"deployments":             "deployment",
	"deploy":                  "deployment",
	"service":                 "service",
	"services":                "service",
	"svc":                     "service",
	"ingress":                 "ingress",
	"ingresses":               "ingress",
	"ing":                     "ingress",
	"statefulset":             "statefulset",
	"statefulsets":            "statefulset",
	"sts":                     "statefulset",
	"daemonset":               "daemonset",
	"daemonsets":              "daemonset",
	"ds":                      "daemonset",
	"replicaset":              "replicaset",
	"replicasets":             "replicaset",
	"rs":                      "replicaset",
	"job":                     "job",
	"jobs":                    "job",
	"cronjob":                 "cronjob",
	"cronjobs":                "cronjob",
	"cj":                      "cronjob",
	"configmap":               "configmap",
	"configmaps":              "configmap",
	"cm":                      "configmap",
	"node":                    "node",
	"nodes":                   "node",
	"no":                      "node",
	"namespace":               "namespace",
	"namespaces":              "namespace",
	"ns":                      "namespace",
	"persistentvolumeclaim":   "persistentvolumeclaim",
	"persistentvolumeclaims":  "persistentvolumeclaim",
	"pvc":                     "persistentvolumeclaim",
	"persistentvolume":        "persistentvolume",
	"persistentvolumes":       "persistentvolume",
	"pv":                      "persistentvolume",
	"horizontalpodautoscaler": "horizontalpodautoscaler",
	"hpa":                     "horizontalpodautoscaler",
	"serviceaccount":          "serviceaccount",
	"serviceaccounts":         "serviceaccount",
	"sa":                      "serviceaccount",
	"endpoints":               "endpoints",
	"ep":                      "endpoints",
	"networkpolicy":           "networkpolicy",
	"networkpolicies":         "networkpolicy",
	"netpol":                  "networkpolicy",
	"event":                   "event",
	"events":                  "event",
}

func validateKubeContext(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if strings.HasPrefix(v, "-") || strings.Contains(v, "..") || !reValidKubeContext.MatchString(v) {
		return "", &KubectlError{Message: "invalid kubeContext"}
	}
	return v, nil
}

func validateRequiredKubeContext(raw string) (string, error) {
	v, err := validateKubeContext(raw)
	if err != nil {
		return "", err
	}
	if v == "" {
		return "", &KubectlError{Message: "contextName is required"}
	}
	return v, nil
}

func validateKubeNamespace(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" || v == "_all" {
		return v, nil
	}
	if strings.HasPrefix(v, "-") || strings.Contains(v, "..") || !reValidKubeResourceName.MatchString(v) {
		return "", &KubectlError{Message: "invalid namespace"}
	}
	return v, nil
}

func validateSingleNamespace(raw string) (string, error) {
	v, err := validateKubeNamespace(raw)
	if err != nil {
		return "", err
	}
	if v == "_all" {
		return "", &KubectlError{Message: "specific namespace is required (cannot use _all)"}
	}
	return v, nil
}

func validateKubeResourceName(label, raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", &KubectlError{Message: label + " is required"}
	}
	if strings.HasPrefix(v, "-") || strings.Contains(v, "..") || !reValidKubeResourceName.MatchString(v) {
		return "", &KubectlError{Message: "invalid " + label}
	}
	return v, nil
}

func validateKubeKind(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return "", &KubectlError{Message: "resource kind is required"}
	}
	if strings.HasPrefix(v, "-") || strings.Contains(v, "..") || !reValidKubeKind.MatchString(v) {
		return "", &KubectlError{Message: "invalid resource kind"}
	}
	if v == "secret" || v == "secrets" {
		return "", &KubectlError{Message: "reading raw Kubernetes Secrets is blocked for security"}
	}
	canonical, ok := allowedKubeKinds[v]
	if !ok {
		return "", &KubectlError{Message: fmt.Sprintf("unsupported or disallowed resource kind %q", raw)}
	}
	return canonical, nil
}

func (s *Service) withKubeconfigArgs(args []string) []string {
	kc := strings.TrimSpace(s.kubeconfigOverride)
	if kc == "" {
		return args
	}
	// Multi-file kubeconfig lists must be supplied via KUBECONFIG env, not --kubeconfig flag.
	if len(cleanPathList(kc)) > 1 {
		return args
	}
	out := make([]string, 0, len(args)+2)
	out = append(out, "--kubeconfig", kc)
	out = append(out, args...)
	return out
}

func (s *Service) kubeconfigEnv() []string {
	kc := strings.TrimSpace(s.kubeconfigOverride)
	if kc != "" {
		if parts := cleanPathList(kc); len(parts) > 1 {
			return []string{"KUBECONFIG=" + strings.Join(parts, string(os.PathListSeparator))}
		}
		return nil
	}
	// Preserve full multi-file KUBECONFIG env var when present.
	if env := strings.TrimSpace(os.Getenv("KUBECONFIG")); env != "" {
		if parts := cleanPathList(env); len(parts) > 0 {
			return []string{"KUBECONFIG=" + strings.Join(parts, string(os.PathListSeparator))}
		}
	}
	// If ~/.kube/config does not exist but fallback *.config/*.yaml files were discovered, pass them via KUBECONFIG.
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		defaultCfg := filepath.Join(home, ".kube", "config")
		if _, err := os.Stat(defaultCfg); err != nil {
			if discovered := s.resolveKubeconfigPaths(); len(discovered) > 0 && (len(discovered) > 1 || discovered[0] != defaultCfg) {
				return []string{"KUBECONFIG=" + strings.Join(discovered, string(os.PathListSeparator))}
			}
		}
	}
	return nil
}

func (s *Service) runKubectlRaw(ctx context.Context, args ...string) (string, error) {
	if s.execFn != nil {
		return s.execFn(ctx, s.kubeconfigEnv(), args...)
	}
	s.mu.RLock()
	runner := s.sshRunner
	hostID := s.sshHostID
	s.mu.RUnlock()
	if runner != nil && hostID != "" {
		return s.runKubectlOverSSH(ctx, runner, hostID, args...)
	}
	return runKubectlWithEnv(ctx, s.kubeconfigEnv(), args...)
}

func (s *Service) runKubectl(ctx context.Context, args ...string) (string, error) {
	s.mu.RLock()
	useSSH := s.sshRunner != nil && s.sshHostID != ""
	s.mu.RUnlock()
	if useSSH {
		return s.runKubectlRaw(ctx, args...)
	}
	return s.runKubectlRaw(ctx, s.withKubeconfigArgs(args)...)
}

// limitedBuffer caps captured process output to maxBytes to prevent OOM on massive kubectl responses.
type limitedBuffer struct {
	buf       bytes.Buffer
	maxBytes  int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	origLen := len(p)
	if l.maxBytes <= 0 {
		return origLen, nil
	}
	remaining := l.maxBytes - l.buf.Len()
	if remaining <= 0 {
		l.truncated = true
		return origLen, nil
	}
	if len(p) > remaining {
		_, _ = l.buf.Write(p[:remaining])
		l.truncated = true
		return origLen, nil
	}
	_, _ = l.buf.Write(p)
	return origLen, nil
}

func (l *limitedBuffer) String() string {
	return l.buf.String()
}

func runKubectl(ctx context.Context, args ...string) (string, error) {
	return runKubectlWithEnv(ctx, nil, args...)
}

func runKubectlWithEnv(ctx context.Context, extraEnv []string, args ...string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithTimeout(ctx, defaultKubectlTimeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "kubectl", args...)
	cmd.Stdin = strings.NewReader("")
	if len(extraEnv) > 0 {
		cmd.Env = mergeEnvOverrides(os.Environ(), extraEnv)
	}
	out := &limitedBuffer{maxBytes: maxKubectlOutputBytes}
	stderr := &limitedBuffer{maxBytes: maxKubectlStderrBytes}
	cmd.Stdout = out
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", &KubectlError{Message: msg}
	}
	res := out.String()
	if out.truncated && !hasJSONOutputArg(args) {
		res += "\n... [output truncated at 2 MiB]"
	}
	return res, nil
}

func hasJSONOutputArg(args []string) bool {
	for i := 0; i < len(args); i++ {
		if args[i] == "-o=json" || args[i] == "--output=json" {
			return true
		}
		if (args[i] == "-o" || args[i] == "--output") && i+1 < len(args) && args[i+1] == "json" {
			return true
		}
	}
	return false
}

func mergeEnvOverrides(base, overrides []string) []string {
	overrideKeys := make(map[string]bool, len(overrides))
	for _, kv := range overrides {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			overrideKeys[kv[:idx]] = true
		}
	}
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		if idx := strings.IndexByte(kv, '='); idx > 0 && overrideKeys[kv[:idx]] {
			continue
		}
		out = append(out, kv)
	}
	return append(out, overrides...)
}

// KubectlError wraps kubectl execution errors cleanly.
type KubectlError struct {
	Message string
}

func (e *KubectlError) Error() string { return e.Message }
