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
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	defaultKubectlTimeout  = 20 * time.Second
	maxKubectlOutputBytes  = 2 * 1024 * 1024 // 2 MiB stdout cap
	maxKubectlStderrBytes  = 64 * 1024       // 64 KiB stderr cap
	maxScaleReplicas       = 1000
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
	Transport        string        `json:"transport,omitempty"`
	SSHHostID        string        `json:"sshHostId,omitempty"`
	SSHHostName      string        `json:"sshHostName,omitempty"`
	Error            string        `json:"error,omitempty"`
}

// PodInfo summarizes the runtime status of a Kubernetes pod.
type PodInfo struct {
	Name       string   `json:"name"`
	Namespace  string   `json:"namespace"`
	Phase      string   `json:"phase"`
	Ready      string   `json:"ready"`
	Restarts   int      `json:"restarts"`
	Node       string   `json:"node,omitempty"`
	CreatedAt  string   `json:"createdAt,omitempty"`
	Containers []string `json:"containers,omitempty"`
}

// DeploymentInfo summarizes a Kubernetes Deployment workload.
type DeploymentInfo struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Ready     int    `json:"ready"`
	Desired   int    `json:"desired"`
	Available int    `json:"available"`
	Updated   int    `json:"updated"`
	CreatedAt string `json:"createdAt,omitempty"`
}

// ServiceInfo summarizes a Kubernetes Service resource.
type ServiceInfo struct {
	Name       string   `json:"name"`
	Namespace  string   `json:"namespace"`
	Type       string   `json:"type"`
	ClusterIP  string   `json:"clusterIP,omitempty"`
	ExternalIP string   `json:"externalIP,omitempty"`
	Ports      []string `json:"ports,omitempty"`
	CreatedAt  string   `json:"createdAt,omitempty"`
}

// IngressInfo summarizes a Kubernetes Ingress resource.
type IngressInfo struct {
	Name      string   `json:"name"`
	Namespace string   `json:"namespace"`
	ClassName string   `json:"className,omitempty"`
	Hosts     []string `json:"hosts,omitempty"`
	Addresses []string `json:"addresses,omitempty"`
	CreatedAt string   `json:"createdAt,omitempty"`
}

// WorkloadList aggregates Deployments, Services, and Ingresses in a namespace (or all namespaces).
type WorkloadList struct {
	Namespace   string           `json:"namespace"`
	Deployments []DeploymentInfo `json:"deployments"`
	Services    []ServiceInfo    `json:"services"`
	Ingresses   []IngressInfo    `json:"ingresses"`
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

// Service implements Inspector using kubeconfig files and kubectl when present in PATH,
// or remotely over an SSH host when configured via SetSSHRunner / SetTransportSSH.
type Service struct {
	mu                 sync.RWMutex
	kubeconfigOverride string
	execFn             func(ctx context.Context, extraEnv []string, args ...string) (string, error)
	sshRunner          SSHRunner
	sshHostID          string
	sshHostLookup      func(hostID string) (string, bool)
}

// NewService creates a new Kubernetes Inspector/Service.
func NewService() *Service {
	return &Service{}
}

// NewServiceWithConfig creates a Service targeting a specific kubeconfig path (or multi-file path list).
func NewServiceWithConfig(path string) *Service {
	return &Service{kubeconfigOverride: path}
}

func (s *Service) resolveKubeconfigPaths() []string {
	if raw := strings.TrimSpace(s.kubeconfigOverride); raw != "" {
		return cleanPathList(raw)
	}
	if env := strings.TrimSpace(os.Getenv("KUBECONFIG")); env != "" {
		if parts := cleanPathList(env); len(parts) > 0 {
			return parts
		}
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	defaultCfg := filepath.Join(home, ".kube", "config")
	if _, err := os.Stat(defaultCfg); err == nil {
		return []string{defaultCfg}
	}
	// Fallback: discover *.config / *.yaml / *.yml files in ~/.kube/
	kubeDir := filepath.Join(home, ".kube")
	entries, err := os.ReadDir(kubeDir)
	if err == nil {
		var discovered []string
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			lower := strings.ToLower(entry.Name())
			if strings.HasSuffix(lower, ".config") || strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml") {
				discovered = append(discovered, filepath.Join(kubeDir, entry.Name()))
			}
		}
		sort.Strings(discovered)
		if len(discovered) > 0 {
			return discovered
		}
	}
	return []string{defaultCfg}
}

func (s *Service) resolveKubeconfigPath() string {
	paths := s.resolveKubeconfigPaths()
	if len(paths) == 0 {
		return ""
	}
	return strings.Join(paths, string(os.PathListSeparator))
}

func cleanPathList(raw string) []string {
	parts := filepath.SplitList(raw)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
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

// Overview reads all configured kubeconfig files (supporting multi-file KUBECONFIG merging)
// and checks kubectl availability without deprecated --short flags.
// When SSH transport is active, it inspects the remote host's kubectl and contexts over SSH.
func (s *Service) Overview(ctx context.Context) Overview {
	mode, hostID, hostName := s.Transport()
	if mode == "ssh" && hostID != "" {
		return s.overviewOverSSH(ctx, hostID, hostName)
	}

	cfgPaths := s.resolveKubeconfigPaths()
	ov := Overview{
		KubeconfigPath: strings.Join(cfgPaths, string(os.PathListSeparator)),
		Contexts:       []ContextInfo{},
		Transport:      "local",
	}

	if s.execFn != nil {
		ov.KubectlAvailable = true
		ov.KubectlVersion = s.detectKubectlVersion(ctx)
	} else if path, err := exec.LookPath("kubectl"); err == nil && path != "" {
		ov.KubectlAvailable = true
		ov.KubectlVersion = s.detectKubectlVersion(ctx)
	}

	clusterServers := make(map[string]string)
	seenContexts := make(map[string]bool)
	var parseErrs []string

	for _, cfgPath := range cfgPaths {
		raw, err := os.ReadFile(cfgPath)
		if err != nil {
			continue
		}
		ov.KubeconfigFound = true

		var kc rawKubeConfig
		if err := yaml.Unmarshal(raw, &kc); err != nil {
			parseErrs = append(parseErrs, fmt.Sprintf("%s: %v", cfgPath, err))
			continue
		}

		// Kubernetes kubeconfig merge rule: first non-empty current-context and first named entry win.
		if ov.CurrentContext == "" && strings.TrimSpace(kc.CurrentContext) != "" {
			ov.CurrentContext = strings.TrimSpace(kc.CurrentContext)
		}
		for _, cl := range kc.Clusters {
			if _, exists := clusterServers[cl.Name]; !exists && cl.Name != "" {
				clusterServers[cl.Name] = cl.Cluster.Server
			}
		}
		for _, c := range kc.Contexts {
			if c.Name == "" || seenContexts[c.Name] {
				continue
			}
			seenContexts[c.Name] = true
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
			})
		}
	}

	// Fill cluster servers that may have been declared in a later file and mark Current.
	for i := range ov.Contexts {
		if ov.Contexts[i].Server == "" {
			ov.Contexts[i].Server = clusterServers[ov.Contexts[i].Cluster]
		}
		ov.Contexts[i].Current = ov.Contexts[i].Name == ov.CurrentContext
	}

	if len(parseErrs) > 0 && len(ov.Contexts) == 0 {
		ov.Error = "failed to parse kubeconfig: " + strings.Join(parseErrs, "; ")
	}
	return ov
}

func (s *Service) detectKubectlVersion(ctx context.Context) string {
	if rawJSON, err := s.runKubectlRaw(ctx, "version", "--client", "-o", "json"); err == nil {
		var parsed struct {
			ClientVersion struct {
				GitVersion string `json:"gitVersion"`
			} `json:"clientVersion"`
		}
		if json.Unmarshal([]byte(rawJSON), &parsed) == nil && strings.TrimSpace(parsed.ClientVersion.GitVersion) != "" {
			return "Client Version: " + strings.TrimSpace(parsed.ClientVersion.GitVersion)
		}
	}
	if ver, err := s.runKubectlRaw(ctx, "version", "--client"); err == nil {
		for _, line := range strings.Split(ver, "\n") {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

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

	return parsePodsJSON(out)
}

type rawContainerState struct {
	Waiting *struct {
		Reason  string `json:"reason"`
		Message string `json:"message"`
	} `json:"waiting"`
	Terminated *struct {
		Reason   string `json:"reason"`
		ExitCode int    `json:"exitCode"`
	} `json:"terminated"`
	Running *struct {
		StartedAt string `json:"startedAt"`
	} `json:"running"`
}

type rawContainerStatus struct {
	Name                 string            `json:"name"`
	Ready                bool              `json:"ready"`
	RestartCount         int               `json:"restartCount"`
	State                rawContainerState `json:"state"`
	LastTerminationState rawContainerState `json:"lastState"`
}

func parsePodsJSON(out string) ([]PodInfo, error) {
	var resp struct {
		Items []struct {
			Metadata struct {
				Name              string `json:"name"`
				Namespace         string `json:"namespace"`
				CreationTimestamp string `json:"creationTimestamp"`
				DeletionTimestamp string `json:"deletionTimestamp"`
			} `json:"metadata"`
			Spec struct {
				NodeName   string `json:"nodeName"`
				Containers []struct {
					Name string `json:"name"`
				} `json:"containers"`
			} `json:"spec"`
			Status struct {
				Phase                 string               `json:"phase"`
				Reason                string               `json:"reason"`
				InitContainerStatuses []rawContainerStatus `json:"initContainerStatuses"`
				ContainerStatuses     []rawContainerStatus `json:"containerStatuses"`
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
		containers := make([]string, 0, len(it.Spec.Containers)+len(it.Status.ContainerStatuses))
		seenContainers := make(map[string]bool)
		for _, c := range it.Spec.Containers {
			if c.Name != "" && !seenContainers[c.Name] {
				seenContainers[c.Name] = true
				containers = append(containers, c.Name)
			}
		}
		for _, cs := range it.Status.ContainerStatuses {
			if cs.Ready {
				ready++
			}
			restarts += cs.RestartCount
			if cs.Name != "" && !seenContainers[cs.Name] {
				seenContainers[cs.Name] = true
				containers = append(containers, cs.Name)
			}
		}

		total := len(it.Spec.Containers)
		if total == 0 {
			total = len(it.Status.ContainerStatuses)
		}

		phase := derivePodStatus(
			it.Metadata.DeletionTimestamp,
			it.Status.Phase,
			it.Status.Reason,
			it.Status.InitContainerStatuses,
			it.Status.ContainerStatuses,
		)

		pods = append(pods, PodInfo{
			Name:       it.Metadata.Name,
			Namespace:  it.Metadata.Namespace,
			Phase:      phase,
			Ready:      formatReady(ready, total),
			Restarts:   restarts,
			Node:       it.Spec.NodeName,
			CreatedAt:  it.Metadata.CreationTimestamp,
			Containers: containers,
		})
	}
	return pods, nil
}

// derivePodStatus replicates kubectl's rich pod status resolution:
// DeletionTimestamp -> Terminating, InitContainer failures, Waiting.Reason (CrashLoopBackOff,
// ImagePullBackOff, ErrImagePull, CreateContainerConfigError), Terminated.Reason (OOMKilled, Error, Completed).
func derivePodStatus(deletionTS, phase, statusReason string, initStatuses, containerStatuses []rawContainerStatus) string {
	reason := strings.TrimSpace(phase)
	if r := strings.TrimSpace(statusReason); r != "" {
		reason = r
	}

	// 1. Check init containers first (matching kubectl printer semantics).
	for i, ics := range initStatuses {
		if ics.State.Terminated != nil {
			if ics.State.Terminated.ExitCode == 0 {
				continue
			}
			if r := strings.TrimSpace(ics.State.Terminated.Reason); r != "" {
				reason = "Init:" + r
			} else {
				reason = fmt.Sprintf("Init:ExitCode:%d", ics.State.Terminated.ExitCode)
			}
			break
		}
		if ics.State.Waiting != nil {
			if r := strings.TrimSpace(ics.State.Waiting.Reason); r != "" && r != "PodInitializing" {
				reason = "Init:" + r
				break
			}
		}
		if ics.State.Running != nil || ics.State.Waiting != nil {
			reason = fmt.Sprintf("Init:%d/%d", i, len(initStatuses))
			break
		}
	}

	// 2. Check regular container states; prioritize concrete waiting/terminated failure reasons.
	hasRunning := false
	failureReason := ""
	terminatedReason := ""
	for _, cs := range containerStatuses {
		if cs.State.Running != nil {
			hasRunning = true
		}
		if cs.State.Waiting != nil {
			if r := strings.TrimSpace(cs.State.Waiting.Reason); r != "" {
				failureReason = r
			}
		} else if cs.State.Terminated != nil {
			r := strings.TrimSpace(cs.State.Terminated.Reason)
			if r == "" && cs.State.Terminated.ExitCode != 0 {
				r = fmt.Sprintf("ExitCode:%d", cs.State.Terminated.ExitCode)
			}
			if r != "" {
				if cs.State.Terminated.ExitCode != 0 || r == "OOMKilled" || r == "Error" {
					failureReason = r
				} else {
					terminatedReason = r
				}
			}
		} else if !cs.Ready && cs.LastTerminationState.Terminated != nil {
			if r := strings.TrimSpace(cs.LastTerminationState.Terminated.Reason); r == "OOMKilled" && failureReason == "" {
				failureReason = r
			}
		}
	}

	if failureReason != "" {
		reason = failureReason
	} else if !hasRunning && terminatedReason != "" {
		reason = terminatedReason
	}

	// 3. A pod marked for deletion is always shown as Terminating (unless NodeLost).
	if strings.TrimSpace(deletionTS) != "" && reason != "NodeLost" {
		return "Terminating"
	}
	return reason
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
	return buildPodLogsArgsWithOptions(kubeContext, namespace, podName, "", tailLines, false)
}

func buildPodLogsArgsWithOptions(kubeContext, namespace, podName, container string, tailLines int, previous bool) ([]string, error) {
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

	containerName := strings.TrimSpace(container)
	if containerName != "" {
		containerName, err = validateKubeResourceName("container", containerName)
		if err != nil {
			return nil, err
		}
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
	)
	if containerName != "" {
		args = append(args, "-c", containerName)
	} else {
		args = append(args, "--all-containers=true", "--prefix=true")
	}
	if previous {
		args = append(args, "--previous")
	}
	return args, nil
}

func buildPodEventsArgs(kubeContext, namespace, podName string) ([]string, error) {
	return buildPodEventsArgsWithSort(kubeContext, namespace, podName, ".lastTimestamp")
}

func buildPodEventsArgsWithSort(kubeContext, namespace, podName, sortBy string) ([]string, error) {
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
		"involvedObject.name="+pod+",involvedObject.kind=Pod",
	)
	if sortBy != "" {
		args = append(args, "--sort-by="+sortBy)
	}
	return args, nil
}

// PodLogs fetches recent read-only logs across all containers of a pod via kubectl.
func (s *Service) PodLogs(ctx context.Context, kubeContext, namespace, podName string, tailLines int) (string, error) {
	return s.PodLogsForContextWithOptions(ctx, kubeContext, namespace, podName, "", tailLines, false)
}

// PodLogsWithOptions fetches pod logs with optional container targeting (-c), previous container
// logs (--previous), and prefixed multi-container output (--all-containers=true --prefix=true).
func (s *Service) PodLogsWithOptions(ctx context.Context, namespace, pod, container string, tail int, previous bool) (string, error) {
	return s.PodLogsForContextWithOptions(ctx, "", namespace, pod, container, tail, previous)
}

// PodLogsForContextWithOptions fetches pod logs for an explicit kubeContext with container/previous options.
func (s *Service) PodLogsForContextWithOptions(ctx context.Context, kubeContext, namespace, pod, container string, tail int, previous bool) (string, error) {
	args, err := buildPodLogsArgsWithOptions(kubeContext, namespace, pod, container, tail, previous)
	if err != nil {
		return "", err
	}
	return s.runKubectl(ctx, args...)
}

// PodEvents fetches read-only Kubernetes events associated with a Pod (involvedObject.kind=Pod)
// sorted by lastTimestamp, automatically falling back to creationTimestamp or unsorted output
// when events.k8s.io/v1 entries omit lastTimestamp.
func (s *Service) PodEvents(ctx context.Context, kubeContext, namespace, podName string) (string, error) {
	args, err := buildPodEventsArgsWithSort(kubeContext, namespace, podName, ".lastTimestamp")
	if err != nil {
		return "", err
	}
	out, err := s.runKubectl(ctx, args...)
	if err == nil {
		return out, nil
	}
	if ctx != nil && ctx.Err() != nil {
		return "", err
	}
	if !isKubectlSortError(err) {
		return "", err
	}

	// Fallback 1: creationTimestamp exists on all Kubernetes Event objects.
	fallback1, err1 := buildPodEventsArgsWithSort(kubeContext, namespace, podName, ".metadata.creationTimestamp")
	if err1 == nil {
		if out1, runErr1 := s.runKubectl(ctx, fallback1...); runErr1 == nil {
			return out1, nil
		} else if !isKubectlSortError(runErr1) {
			return "", runErr1
		}
	}

	// Fallback 2: unsorted query.
	fallback2, err2 := buildPodEventsArgsWithSort(kubeContext, namespace, podName, "")
	if err2 != nil {
		return "", err
	}
	return s.runKubectl(ctx, fallback2...)
}

func isKubectlSortError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "sort-by") ||
		strings.Contains(msg, "lasttimestamp") ||
		strings.Contains(msg, "creationtimestamp") ||
		strings.Contains(msg, "jsonpath") ||
		strings.Contains(msg, "cannot sort") ||
		strings.Contains(msg, "field is not found")
}

// SwitchContext switches the active kubeconfig context via `kubectl config use-context`.
func (s *Service) SwitchContext(ctx context.Context, contextName string) error {
	ctxName, err := validateRequiredKubeContext(contextName)
	if err != nil {
		return err
	}
	_, err = s.runKubectl(ctx, "config", "use-context", ctxName)
	return err
}

// ListWorkloads lists Deployments, Services, and Ingresses in namespace (or all namespaces when "" / "_all").
func (s *Service) ListWorkloads(ctx context.Context, namespace string) (WorkloadList, error) {
	ns, err := validateKubeNamespace(namespace)
	if err != nil {
		return WorkloadList{}, err
	}
	args := []string{}
	if ns != "" && ns != "_all" {
		args = append(args, "-n", ns)
	} else {
		args = append(args, "--all-namespaces")
	}
	args = append(args, "get", "deployments,services,ingresses", "-o", "json")

	out, err := s.runKubectl(ctx, args...)
	if err != nil {
		return WorkloadList{}, err
	}
	return parseWorkloadsJSON(ns, out)
}

func parseWorkloadsJSON(namespace, raw string) (WorkloadList, error) {
	wl := WorkloadList{
		Namespace:   namespace,
		Deployments: []DeploymentInfo{},
		Services:    []ServiceInfo{},
		Ingresses:   []IngressInfo{},
	}
	if strings.TrimSpace(raw) == "" {
		return wl, nil
	}

	var list struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return WorkloadList{}, err
	}

	for _, itemRaw := range list.Items {
		var meta struct {
			Kind     string `json:"kind"`
			Metadata struct {
				Name              string `json:"name"`
				Namespace         string `json:"namespace"`
				CreationTimestamp string `json:"creationTimestamp"`
			} `json:"metadata"`
		}
		if err := json.Unmarshal(itemRaw, &meta); err != nil {
			continue
		}

		switch meta.Kind {
		case "Deployment":
			var dep struct {
				Spec struct {
					Replicas *int `json:"replicas"`
				} `json:"spec"`
				Status struct {
					ReadyReplicas     int `json:"readyReplicas"`
					AvailableReplicas int `json:"availableReplicas"`
					UpdatedReplicas   int `json:"updatedReplicas"`
				} `json:"status"`
			}
			if json.Unmarshal(itemRaw, &dep) == nil {
				desired := 1
				if dep.Spec.Replicas != nil {
					desired = *dep.Spec.Replicas
				}
				wl.Deployments = append(wl.Deployments, DeploymentInfo{
					Name:      meta.Metadata.Name,
					Namespace: meta.Metadata.Namespace,
					Ready:     dep.Status.ReadyReplicas,
					Desired:   desired,
					Available: dep.Status.AvailableReplicas,
					Updated:   dep.Status.UpdatedReplicas,
					CreatedAt: meta.Metadata.CreationTimestamp,
				})
			}

		case "Service":
			var svc struct {
				Spec struct {
					Type        string   `json:"type"`
					ClusterIP   string   `json:"clusterIP"`
					ExternalIPs []string `json:"externalIPs"`
					Ports       []struct {
						Port       int    `json:"port"`
						TargetPort any    `json:"targetPort"`
						Protocol   string `json:"protocol"`
					} `json:"ports"`
				} `json:"spec"`
				Status struct {
					LoadBalancer struct {
						Ingress []struct {
							IP       string `json:"ip"`
							Hostname string `json:"hostname"`
						} `json:"ingress"`
					} `json:"loadBalancer"`
				} `json:"status"`
			}
			if json.Unmarshal(itemRaw, &svc) == nil {
				extIPs := append([]string(nil), svc.Spec.ExternalIPs...)
				for _, ing := range svc.Status.LoadBalancer.Ingress {
					if ing.IP != "" {
						extIPs = append(extIPs, ing.IP)
					} else if ing.Hostname != "" {
						extIPs = append(extIPs, ing.Hostname)
					}
				}
				ports := make([]string, 0, len(svc.Spec.Ports))
				for _, p := range svc.Spec.Ports {
					proto := p.Protocol
					if proto == "" {
						proto = "TCP"
					}
					ports = append(ports, fmt.Sprintf("%d/%s", p.Port, proto))
				}
				wl.Services = append(wl.Services, ServiceInfo{
					Name:       meta.Metadata.Name,
					Namespace:  meta.Metadata.Namespace,
					Type:       svc.Spec.Type,
					ClusterIP:  svc.Spec.ClusterIP,
					ExternalIP: strings.Join(extIPs, ","),
					Ports:      ports,
					CreatedAt:  meta.Metadata.CreationTimestamp,
				})
			}

		case "Ingress":
			var ing struct {
				Spec struct {
					IngressClassName string `json:"ingressClassName"`
					Rules            []struct {
						Host string `json:"host"`
					} `json:"rules"`
				} `json:"spec"`
				Status struct {
					LoadBalancer struct {
						Ingress []struct {
							IP       string `json:"ip"`
							Hostname string `json:"hostname"`
						} `json:"ingress"`
					} `json:"loadBalancer"`
				} `json:"status"`
			}
			if json.Unmarshal(itemRaw, &ing) == nil {
				hosts := make([]string, 0, len(ing.Spec.Rules))
				for _, r := range ing.Spec.Rules {
					if r.Host != "" {
						hosts = append(hosts, r.Host)
					}
				}
				addrs := make([]string, 0, len(ing.Status.LoadBalancer.Ingress))
				for _, lb := range ing.Status.LoadBalancer.Ingress {
					if lb.IP != "" {
						addrs = append(addrs, lb.IP)
					} else if lb.Hostname != "" {
						addrs = append(addrs, lb.Hostname)
					}
				}
				wl.Ingresses = append(wl.Ingresses, IngressInfo{
					Name:      meta.Metadata.Name,
					Namespace: meta.Metadata.Namespace,
					ClassName: ing.Spec.IngressClassName,
					Hosts:     hosts,
					Addresses: addrs,
					CreatedAt: meta.Metadata.CreationTimestamp,
				})
			}
		}
	}

	return wl, nil
}

// DescribeResource runs `kubectl describe <kind> <name>` with strict input validation.
func (s *Service) DescribeResource(ctx context.Context, kind, namespace, name string) (string, error) {
	k, err := validateKubeKind(kind)
	if err != nil {
		return "", err
	}
	ns, err := validateSingleNamespace(namespace)
	if err != nil {
		return "", err
	}
	resName, err := validateKubeResourceName("resource name", name)
	if err != nil {
		return "", err
	}
	args := []string{}
	if ns != "" && k != "node" && k != "namespace" && k != "persistentvolume" {
		args = append(args, "-n", ns)
	}
	args = append(args, "describe", k, resName)
	return s.runKubectl(ctx, args...)
}

// GetResourceYAML runs `kubectl get <kind> <name> -o yaml` with strict input validation
// (blocking raw Secrets to prevent accidental secret exfiltration).
func (s *Service) GetResourceYAML(ctx context.Context, kind, namespace, name string) (string, error) {
	k, err := validateKubeKind(kind)
	if err != nil {
		return "", err
	}
	ns, err := validateSingleNamespace(namespace)
	if err != nil {
		return "", err
	}
	resName, err := validateKubeResourceName("resource name", name)
	if err != nil {
		return "", err
	}
	args := []string{}
	if ns != "" && k != "node" && k != "namespace" && k != "persistentvolume" {
		args = append(args, "-n", ns)
	}
	args = append(args, "get", k, resName, "-o", "yaml")
	return s.runKubectl(ctx, args...)
}

// RolloutRestartDeployment triggers a rolling restart on a Deployment (`kubectl rollout restart deployment/<name>`).
func (s *Service) RolloutRestartDeployment(ctx context.Context, namespace, name string) (string, error) {
	ns, err := validateSingleNamespace(namespace)
	if err != nil {
		return "", err
	}
	depName, err := validateKubeResourceName("deployment name", name)
	if err != nil {
		return "", err
	}
	args := []string{}
	if ns != "" {
		args = append(args, "-n", ns)
	}
	args = append(args, "rollout", "restart", "deployment/"+depName)
	return s.runKubectl(ctx, args...)
}

// ScaleDeployment scales a Deployment to replicas (`kubectl scale deployment/<name> --replicas=<n>`).
func (s *Service) ScaleDeployment(ctx context.Context, namespace, name string, replicas int) (string, error) {
	ns, err := validateSingleNamespace(namespace)
	if err != nil {
		return "", err
	}
	depName, err := validateKubeResourceName("deployment name", name)
	if err != nil {
		return "", err
	}
	if replicas < 0 || replicas > maxScaleReplicas {
		return "", &KubectlError{Message: fmt.Sprintf("invalid replicas %d (must be between 0 and %d)", replicas, maxScaleReplicas)}
	}
	args := []string{}
	if ns != "" {
		args = append(args, "-n", ns)
	}
	args = append(args, "scale", "deployment/"+depName, "--replicas="+strconv.Itoa(replicas))
	return s.runKubectl(ctx, args...)
}

// DeletePod deletes a Pod (`kubectl delete pod <name>`).
func (s *Service) DeletePod(ctx context.Context, namespace, name string) (string, error) {
	ns, err := validateSingleNamespace(namespace)
	if err != nil {
		return "", err
	}
	podName, err := validateKubeResourceName("pod name", name)
	if err != nil {
		return "", err
	}
	args := []string{}
	if ns != "" {
		args = append(args, "-n", ns)
	}
	args = append(args, "delete", "pod", podName)
	return s.runKubectl(ctx, args...)
}

func formatReady(ready, total int) string {
	return fmt.Sprintf("%d/%d", ready, total)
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
