package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"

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

// SwitchContext switches the active kubeconfig context via `kubectl config use-context`.
func (s *Service) SwitchContext(ctx context.Context, contextName string) error {
	ctxName, err := validateRequiredKubeContext(contextName)
	if err != nil {
		return err
	}
	_, err = s.runKubectl(ctx, "config", "use-context", ctxName)
	return err
}
