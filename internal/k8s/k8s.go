package k8s

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// ContextInfo describes a single kubeconfig context entry (read-only).
type ContextInfo struct {
	Name      string `json:"name"`
	Cluster   string `json:"cluster"`
	Server    string `json:"server,omitempty"`
	User      string `json:"user,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Current   bool   `json:"current"`
}

// Overview reports discovered kubeconfig contexts and kubectl availability.
type Overview struct {
	KubeconfigPath   string        `json:"kubeconfigPath"`
	KubeconfigFound  bool          `json:"kubeconfigFound"`
	CurrentContext   string        `json:"currentContext"`
	Contexts         []ContextInfo `json:"contexts"`
	KubectlAvailable bool          `json:"kubectlAvailable"`
	KubectlVersion   string        `json:"kubectlVersion,omitempty"`
	Error            string        `json:"error,omitempty"`
}

// PodInfo summarizes the runtime status of a Kubernetes pod.
type PodInfo struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Phase     string `json:"phase"`
	Ready     string `json:"ready"`
	Restarts  int    `json:"restarts"`
	Node      string `json:"node,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
}

// Inspector is the clean interface for read-only Kubernetes discovery,
// pod diagnostics, and event inspection.
type Inspector interface {
	Overview(ctx context.Context) Overview
	Namespaces(ctx context.Context, kubeContext string) ([]string, error)
	Pods(ctx context.Context, kubeContext, namespace string) ([]PodInfo, error)
	PodLogs(ctx context.Context, kubeContext, namespace, podName string, tailLines int) (string, error)
	PodEvents(ctx context.Context, kubeContext, namespace, podName string) (string, error)
}

// Service implements Inspector using ~/.kube/config and kubectl when present in PATH.
type Service struct {
	kubeconfigOverride string
}

// NewService creates a new read-only Kubernetes Inspector.
func NewService() *Service {
	return &Service{}
}

// NewServiceWithConfig creates an Inspector targeting a specific kubeconfig file (useful for tests).
func NewServiceWithConfig(path string) *Service {
	return &Service{kubeconfigOverride: path}
}

func (s *Service) resolveKubeconfigPath() string {
	if s.kubeconfigOverride != "" {
		return s.kubeconfigOverride
	}
	if env := strings.TrimSpace(os.Getenv("KUBECONFIG")); env != "" {
		parts := filepath.SplitList(env)
		if len(parts) > 0 && parts[0] != "" {
			return parts[0]
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".kube", "config")
}

type rawKubeConfig struct {
	CurrentContext string `yaml:"current-context"`
	Clusters       []struct {
		Name    string `yaml:"name"`
		Cluster struct {
			Server string `yaml:"server"`
		} `yaml:"cluster"`
	} `yaml:"clusters"`
	Contexts []struct {
		Name    string `yaml:"name"`
		Context struct {
			Cluster   string `yaml:"cluster"`
			User      string `yaml:"user"`
			Namespace string `yaml:"namespace"`
		} `yaml:"context"`
	} `yaml:"contexts"`
}

// Overview reads ~/.kube/config (read-only) and checks kubectl availability.
func (s *Service) Overview(ctx context.Context) Overview {
	cfgPath := s.resolveKubeconfigPath()
	ov := Overview{
		KubeconfigPath: cfgPath,
		Contexts:       []ContextInfo{},
	}

	if path, err := exec.LookPath("kubectl"); err == nil && path != "" {
		ov.KubectlAvailable = true
		if ver, err := runKubectl(ctx, "version", "--client", "--short"); err == nil {
			ov.KubectlVersion = strings.TrimSpace(strings.Split(ver, "\n")[0])
		} else if ver2, err2 := runKubectl(ctx, "version", "--client"); err2 == nil {
			ov.KubectlVersion = strings.TrimSpace(strings.Split(ver2, "\n")[0])
		}
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		ov.KubeconfigFound = false
		return ov
	}
	ov.KubeconfigFound = true

	var kc rawKubeConfig
	if err := yaml.Unmarshal(raw, &kc); err != nil {
		ov.Error = "failed to parse kubeconfig: " + err.Error()
		return ov
	}

	ov.CurrentContext = kc.CurrentContext
	clusterServers := make(map[string]string, len(kc.Clusters))
	for _, cl := range kc.Clusters {
		clusterServers[cl.Name] = cl.Cluster.Server
	}

	for _, c := range kc.Contexts {
		ns := c.Context.Namespace
		if ns == "" {
			ns = "default"
		}
		ov.Contexts = append(ov.Contexts, ContextInfo{
			Name:      c.Name,
			Cluster:   c.Context.Cluster,
			Server:    clusterServers[c.Context.Cluster],
			User:      c.Context.User,
			Namespace: ns,
			Current:   c.Name == kc.CurrentContext,
		})
	}
	return ov
}

var (
	reValidKubeContext      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@/+-]{0,252}$`)
	reValidKubeResourceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,252}$`)
)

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

func (s *Service) withKubeconfigArgs(args []string) []string {
	kc := strings.TrimSpace(s.kubeconfigOverride)
	if kc == "" {
		return args
	}
	out := make([]string, 0, len(args)+2)
	out = append(out, "--kubeconfig", kc)
	out = append(out, args...)
	return out
}

func (s *Service) runKubectl(ctx context.Context, args ...string) (string, error) {
	return runKubectl(ctx, s.withKubeconfigArgs(args)...)
}

// Namespaces queries namespaces for the selected context via kubectl.
func (s *Service) Namespaces(ctx context.Context, kubeContext string) ([]string, error) {
	ctxName, err := validateKubeContext(kubeContext)
	if err != nil {
		return []string{}, err
	}
	args := []string{}
	if ctxName != "" {
		args = append(args, "--context", ctxName)
	}
	args = append(args, "get", "namespaces", "-o", "json")

	out, err := s.runKubectl(ctx, args...)
	if err != nil {
		return []string{}, err
	}
	var resp struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		return []string{}, err
	}
	names := make([]string, 0, len(resp.Items))
	for _, it := range resp.Items {
		names = append(names, it.Metadata.Name)
	}
	return names, nil
}

// Pods queries pod status in a given context and namespace via kubectl.
func (s *Service) Pods(ctx context.Context, kubeContext, namespace string) ([]PodInfo, error) {
	ctxName, err := validateKubeContext(kubeContext)
	if err != nil {
		return []PodInfo{}, err
	}
	ns, err := validateKubeNamespace(namespace)
	if err != nil {
		return []PodInfo{}, err
	}
	args := []string{}
	if ctxName != "" {
		args = append(args, "--context", ctxName)
	}
	if ns != "" && ns != "_all" {
		args = append(args, "-n", ns)
	} else {
		args = append(args, "--all-namespaces")
	}
	args = append(args, "get", "pods", "-o", "json")

	out, err := s.runKubectl(ctx, args...)
	if err != nil {
		return []PodInfo{}, err
	}

	var resp struct {
		Items []struct {
			Metadata struct {
				Name              string `json:"name"`
				Namespace         string `json:"namespace"`
				CreationTimestamp string `json:"creationTimestamp"`
			} `json:"metadata"`
			Spec struct {
				NodeName string `json:"nodeName"`
			} `json:"spec"`
			Status struct {
				Phase             string `json:"phase"`
				ContainerStatuses []struct {
					Ready        bool `json:"ready"`
					RestartCount int  `json:"restartCount"`
				} `json:"containerStatuses"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		return []PodInfo{}, err
	}

	pods := make([]PodInfo, 0, len(resp.Items))
	for _, it := range resp.Items {
		ready := 0
		restarts := 0
		total := len(it.Status.ContainerStatuses)
		for _, cs := range it.Status.ContainerStatuses {
			if cs.Ready {
				ready++
			}
			restarts += cs.RestartCount
		}
		pods = append(pods, PodInfo{
			Name:      it.Metadata.Name,
			Namespace: it.Metadata.Namespace,
			Phase:     it.Status.Phase,
			Ready:     formatReady(ready, total),
			Restarts:  restarts,
			Node:      it.Spec.NodeName,
			CreatedAt: it.Metadata.CreationTimestamp,
		})
	}
	return pods, nil
}

const (
	defaultPodLogTail = 150
	minPodLogTail     = 10
	maxPodLogTail     = 1000
)

func clampTailLines(tailLines int) int {
	if tailLines <= 0 {
		return defaultPodLogTail
	}
	if tailLines < minPodLogTail {
		return minPodLogTail
	}
	if tailLines > maxPodLogTail {
		return maxPodLogTail
	}
	return tailLines
}

func buildPodLogsArgs(kubeContext, namespace, podName string, tailLines int) ([]string, error) {
	pod, err := validateKubeResourceName("pod name", podName)
	if err != nil {
		return nil, err
	}
	ctxName, err := validateKubeContext(kubeContext)
	if err != nil {
		return nil, err
	}
	ns, err := validateKubeNamespace(namespace)
	if err != nil {
		return nil, err
	}

	args := []string{}
	if ctxName != "" {
		args = append(args, "--context", ctxName)
	}
	if ns != "" && ns != "_all" {
		args = append(args, "-n", ns)
	}
	args = append(
		args,
		"logs",
		pod,
		fmt.Sprintf("--tail=%d", clampTailLines(tailLines)),
		"--all-containers=true",
	)
	return args, nil
}

func buildPodEventsArgs(kubeContext, namespace, podName string) ([]string, error) {
	pod, err := validateKubeResourceName("pod name", podName)
	if err != nil {
		return nil, err
	}
	ctxName, err := validateKubeContext(kubeContext)
	if err != nil {
		return nil, err
	}
	ns, err := validateKubeNamespace(namespace)
	if err != nil {
		return nil, err
	}

	args := []string{}
	if ctxName != "" {
		args = append(args, "--context", ctxName)
	}
	if ns != "" && ns != "_all" {
		args = append(args, "-n", ns)
	}
	args = append(
		args,
		"get",
		"events",
		"--field-selector",
		"involvedObject.name="+pod,
		"--sort-by=.lastTimestamp",
	)
	return args, nil
}

// PodLogs fetches recent read-only logs across all containers of a pod via kubectl.
func (s *Service) PodLogs(ctx context.Context, kubeContext, namespace, podName string, tailLines int) (string, error) {
	args, err := buildPodLogsArgs(kubeContext, namespace, podName, tailLines)
	if err != nil {
		return "", err
	}
	return s.runKubectl(ctx, args...)
}

// PodEvents fetches read-only Kubernetes events associated with a pod sorted by lastTimestamp.
func (s *Service) PodEvents(ctx context.Context, kubeContext, namespace, podName string) (string, error) {
	args, err := buildPodEventsArgs(kubeContext, namespace, podName)
	if err != nil {
		return "", err
	}
	return s.runKubectl(ctx, args...)
}

func formatReady(ready, total int) string {
	return fmt.Sprintf("%d/%d", ready, total)
}

func runKubectl(ctx context.Context, args ...string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "kubectl", args...)
	cmd.Stdin = strings.NewReader("")
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", &KubectlError{Message: msg}
	}
	return out.String(), nil
}

// KubectlError wraps kubectl execution errors cleanly.
type KubectlError struct {
	Message string
}

func (e *KubectlError) Error() string { return e.Message }
