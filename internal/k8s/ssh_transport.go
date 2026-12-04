package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// SSHRunner executes shell commands on a configured SSH host.
type SSHRunner interface {
	RunRemoteCommand(ctx context.Context, hostID, command string) (stdout string, stderr string, err error)
}

// NodeInfo summarizes a Kubernetes cluster node.
type NodeInfo struct {
	Name          string   `json:"name"`
	Status        string   `json:"status"`
	Roles         []string `json:"roles"`
	Version       string   `json:"version,omitempty"`
	InternalIP    string   `json:"internalIP,omitempty"`
	OSImage       string   `json:"osImage,omitempty"`
	KernelVersion string   `json:"kernelVersion,omitempty"`
	Runtime       string   `json:"runtime,omitempty"`
	CreatedAt     string   `json:"createdAt,omitempty"`
}

// KubectlExecResult captures the output and metadata of an interactive kubectl command.
type KubectlExecResult struct {
	Command     string   `json:"command"`
	Args        []string `json:"args"`
	Transport   string   `json:"transport"`
	SSHHostID   string   `json:"sshHostId,omitempty"`
	SSHHostName string   `json:"sshHostName,omitempty"`
	OK          bool     `json:"ok"`
	Output      string   `json:"output"`
	Error       string   `json:"error,omitempty"`
	DurationMs  int64    `json:"durationMs"`
}

var (
	reValidDNS1123Label = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	reValidLabelKey     = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9_./-]{0,126}[A-Za-z0-9])?$`)
	reValidLabelVal     = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9_.-]{0,61}[A-Za-z0-9])?$`)
)

// DefaultProtectedNamespaces lists cluster-level system namespaces that cannot be modified
// or deleted via the interactive kubectl console by default. Additional user-configured
// namespaces (e.g. production namespaces) can be supplied per call or via config.
var DefaultProtectedNamespaces = []string{
	"kube-system",
	"kube-public",
	"kube-node-lease",
	"default",
	"ingress-nginx",
	"cert-manager",
}

// BuildProtectedNamespaceSet merges DefaultProtectedNamespaces with any caller-supplied
// protected namespaces into a normalized lowercase lookup set.
func BuildProtectedNamespaceSet(extra []string) map[string]bool {
	set := make(map[string]bool, len(DefaultProtectedNamespaces)+len(extra))
	for _, ns := range DefaultProtectedNamespaces {
		if norm := strings.ToLower(strings.TrimSpace(ns)); norm != "" {
			set[norm] = true
		}
	}
	for _, ns := range extra {
		if norm := strings.ToLower(strings.TrimSpace(ns)); norm != "" {
			set[norm] = true
		}
	}
	return set
}

var mutatingKubectlVerbs = map[string]bool{
	"delete":   true,
	"drain":    true,
	"cordon":   true,
	"uncordon": true,
	"taint":    true,
	"replace":  true,
	"patch":    true,
	"edit":     true,
	"apply":    true,
	"scale":    true,
	"rollout":  true,
	"set":      true,
	"create":   true,
	"run":      true,
	"expose":   true,
	"annotate": true,
	"label":    true,
}

// SetSSHRunner wires an SSH command runner and optional host-name lookup into the Kubernetes service.
func (s *Service) SetSSHRunner(runner SSHRunner, hostLookup func(hostID string) (string, bool)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sshRunner = runner
	s.sshHostLookup = hostLookup
}

// SetTransportSSH switches kubectl execution between local (hostID == "") and a remote SSH host.
func (s *Service) SetTransportSSH(hostID string) error {
	trimmed := strings.TrimSpace(hostID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if trimmed == "" {
		s.sshHostID = ""
		return nil
	}
	if s.sshRunner == nil {
		return &KubectlError{Message: "SSH transport is not configured on this server"}
	}
	if s.sshHostLookup != nil {
		if _, ok := s.sshHostLookup(trimmed); !ok {
			return &KubectlError{Message: fmt.Sprintf("SSH host %q not found", trimmed)}
		}
	}
	s.sshHostID = trimmed
	return nil
}

// Transport reports the active kubectl execution transport ("local" or "ssh") and SSH host details.
func (s *Service) Transport() (mode, hostID, hostName string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.sshRunner != nil && s.sshHostID != "" {
		name := s.sshHostID
		if s.sshHostLookup != nil {
			if resolved, ok := s.sshHostLookup(s.sshHostID); ok && strings.TrimSpace(resolved) != "" {
				name = resolved
			}
		}
		return "ssh", s.sshHostID, name
	}
	return "local", "", ""
}

// WithSSHHost returns a lightweight scoped copy of Service pinned to a specific SSH host
// without altering the global transport setting.
func (s *Service) WithSSHHost(hostID string) *Service {
	trimmed := strings.TrimSpace(hostID)
	s.mu.RLock()
	runner := s.sshRunner
	lookup := s.sshHostLookup
	override := s.kubeconfigOverride
	execFn := s.execFn
	s.mu.RUnlock()

	return &Service{
		kubeconfigOverride: override,
		execFn:             execFn,
		sshRunner:          runner,
		sshHostID:          trimmed,
		sshHostLookup:      lookup,
	}
}

func (s *Service) runKubectlOverSSH(ctx context.Context, runner SSHRunner, hostID string, args ...string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithTimeout(ctx, defaultKubectlTimeout)
	defer cancel()

	parts := make([]string, 0, len(args)+1)
	parts = append(parts, "kubectl")
	for _, arg := range args {
		parts = append(parts, shellQuote(arg))
	}
	cmd := strings.Join(parts, " ")
	out, stderr, err := runner.RunRemoteCommand(runCtx, hostID, cmd)
	if err != nil {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = strings.TrimSpace(out)
		}
		if msg == "" {
			msg = err.Error()
		}
		return "", &KubectlError{Message: msg}
	}
	if len(out) > maxKubectlOutputBytes && !hasJSONOutputArg(args) {
		out = out[:maxKubectlOutputBytes] + "\n... [output truncated at 2 MiB]"
	}
	return out, nil
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (s *Service) overviewOverSSH(ctx context.Context, hostID, hostName string) Overview {
	ov := Overview{
		KubeconfigPath: "ssh://" + hostName,
		Contexts:       []ContextInfo{},
		Transport:      "ssh",
		SSHHostID:      hostID,
		SSHHostName:    hostName,
	}

	ver := s.detectKubectlVersion(ctx)
	if ver == "" {
		// Try a lightweight fallback check to get a clear error message (e.g. locked SSH key).
		if _, err := s.runKubectlRaw(ctx, "version", "--client"); err != nil {
			ov.Error = fmt.Sprintf("SSH-kubectl auf %s fehlgeschlagen: %s", hostName, err.Error())
			return ov
		}
	}
	ov.KubectlAvailable = true
	ov.KubectlVersion = ver
	ov.KubeconfigFound = true

	if cur, err := s.runKubectlRaw(ctx, "config", "current-context"); err == nil {
		ov.CurrentContext = strings.TrimSpace(cur)
	}
	if rawCfg, err := s.runKubectlRaw(ctx, "config", "view", "-o", "json"); err == nil {
		var parsed struct {
			CurrentContext string `json:"current-context"`
			Clusters       []struct {
				Name    string `json:"name"`
				Cluster struct {
					Server string `json:"server"`
				} `json:"cluster"`
			} `json:"clusters"`
			Contexts []struct {
				Name    string `json:"name"`
				Context struct {
					Cluster   string `json:"cluster"`
					User      string `json:"user"`
					Namespace string `json:"namespace"`
				} `json:"context"`
			} `json:"contexts"`
		}
		if json.Unmarshal([]byte(rawCfg), &parsed) == nil {
			if ov.CurrentContext == "" {
				ov.CurrentContext = strings.TrimSpace(parsed.CurrentContext)
			}
			servers := make(map[string]string, len(parsed.Clusters))
			for _, cl := range parsed.Clusters {
				servers[cl.Name] = cl.Cluster.Server
			}
			for _, c := range parsed.Contexts {
				ns := strings.TrimSpace(c.Context.Namespace)
				if ns == "" {
					ns = "default"
				}
				ov.Contexts = append(ov.Contexts, ContextInfo{
					Name:      c.Name,
					Cluster:   c.Context.Cluster,
					Server:    servers[c.Context.Cluster],
					User:      c.Context.User,
					Namespace: ns,
					Current:   c.Name == ov.CurrentContext,
				})
			}
		}
	}
	if len(ov.Contexts) == 0 && ov.CurrentContext != "" {
		ov.Contexts = append(ov.Contexts, ContextInfo{
			Name:      ov.CurrentContext,
			Cluster:   hostName,
			Namespace: "default",
			Current:   true,
		})
	}
	return ov
}

// Nodes returns all Kubernetes nodes in the cluster.
func (s *Service) Nodes(ctx context.Context, kubeContext string) ([]NodeInfo, error) {
	ctxName, err := validateKubeContext(kubeContext)
	if err != nil {
		return []NodeInfo{}, err
	}
	args := []string{}
	if ctxName != "" {
		args = append(args, "--context", ctxName)
	}
	args = append(args, "get", "nodes", "-o", "json")

	out, err := s.runKubectl(ctx, args...)
	if err != nil {
		return []NodeInfo{}, err
	}

	var resp struct {
		Items []struct {
			Metadata struct {
				Name              string            `json:"name"`
				Labels            map[string]string `json:"labels"`
				CreationTimestamp string            `json:"creationTimestamp"`
			} `json:"metadata"`
			Status struct {
				Conditions []struct {
					Type   string `json:"type"`
					Status string `json:"status"`
				} `json:"conditions"`
				Addresses []struct {
					Type    string `json:"type"`
					Address string `json:"address"`
				} `json:"addresses"`
				NodeInfo struct {
					KubeletVersion          string `json:"kubeletVersion"`
					OSImage                 string `json:"osImage"`
					KernelVersion           string `json:"kernelVersion"`
					ContainerRuntimeVersion string `json:"containerRuntimeVersion"`
				} `json:"nodeInfo"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		return []NodeInfo{}, fmt.Errorf("failed to parse kubectl nodes json: %w", err)
	}

	nodes := make([]NodeInfo, 0, len(resp.Items))
	for _, item := range resp.Items {
		status := "NotReady"
		for _, cond := range item.Status.Conditions {
			if cond.Type == "Ready" {
				if cond.Status == "True" {
					status = "Ready"
				}
				break
			}
		}
		var roles []string
		for k := range item.Metadata.Labels {
			if strings.HasPrefix(k, "node-role.kubernetes.io/") {
				role := strings.TrimPrefix(k, "node-role.kubernetes.io/")
				if role != "" {
					roles = append(roles, role)
				}
			}
		}
		sort.Strings(roles)
		if len(roles) == 0 {
			roles = []string{"worker"}
		}
		internalIP := ""
		for _, addr := range item.Status.Addresses {
			if addr.Type == "InternalIP" {
				internalIP = addr.Address
				break
			}
		}
		nodes = append(nodes, NodeInfo{
			Name:          item.Metadata.Name,
			Status:        status,
			Roles:         roles,
			Version:       item.Status.NodeInfo.KubeletVersion,
			InternalIP:    internalIP,
			OSImage:       item.Status.NodeInfo.OSImage,
			KernelVersion: item.Status.NodeInfo.KernelVersion,
			Runtime:       item.Status.NodeInfo.ContainerRuntimeVersion,
			CreatedAt:     item.Metadata.CreationTimestamp,
		})
	}
	return nodes, nil
}

// CreateNamespace creates a Kubernetes namespace (idempotently) and applies optional labels.
func (s *Service) CreateNamespace(ctx context.Context, name string, labels map[string]string) (string, error) {
	return s.CreateNamespaceWithProtected(ctx, name, labels, nil)
}

// CreateNamespaceWithProtected creates a Kubernetes namespace (idempotently) while enforcing
// DefaultProtectedNamespaces plus any caller-configured protectedNamespaces.
func (s *Service) CreateNamespaceWithProtected(ctx context.Context, name string, labels map[string]string, protectedNamespaces []string) (string, error) {
	ns := strings.ToLower(strings.TrimSpace(name))
	if ns == "" || !reValidDNS1123Label.MatchString(ns) {
		return "", &KubectlError{Message: "invalid namespace name (must be lowercase DNS-1123 label, e.g. sandbox)"}
	}
	if BuildProtectedNamespaceSet(protectedNamespaces)[ns] {
		return "", &KubectlError{Message: fmt.Sprintf("namespace %q is protected", ns)}
	}

	var outputs []string
	out, err := s.runKubectl(ctx, "create", "namespace", ns)
	if err != nil {
		if !strings.Contains(strings.ToLower(err.Error()), "alreadyexists") &&
			!strings.Contains(strings.ToLower(err.Error()), "already exists") {
			return "", err
		}
		outputs = append(outputs, fmt.Sprintf("namespace/%s already exists", ns))
	} else if trimmed := strings.TrimSpace(out); trimmed != "" {
		outputs = append(outputs, trimmed)
	}

	mergedLabels := map[string]string{
		"app.kubernetes.io/managed-by": "zenit-ops",
	}
	for k, v := range labels {
		kk := strings.TrimSpace(k)
		vv := strings.TrimSpace(v)
		if kk == "" || vv == "" {
			continue
		}
		if !reValidLabelKey.MatchString(kk) || !reValidLabelVal.MatchString(vv) {
			return "", &KubectlError{Message: fmt.Sprintf("invalid label %q=%q", kk, vv)}
		}
		mergedLabels[kk] = vv
	}

	labelArgs := []string{"label", "namespace", ns, "--overwrite"}
	keys := make([]string, 0, len(mergedLabels))
	for k := range mergedLabels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		labelArgs = append(labelArgs, k+"="+mergedLabels[k])
	}
	if lOut, err := s.runKubectl(ctx, labelArgs...); err == nil && strings.TrimSpace(lOut) != "" {
		outputs = append(outputs, strings.TrimSpace(lOut))
	}

	return strings.Join(outputs, "\n"), nil
}

// RunCommand executes a validated kubectl command string (with optional leading "kubectl ")
// over the active transport (local or SSH) with security guardrails.
func (s *Service) RunCommand(ctx context.Context, rawCommand, defaultNamespace string) (KubectlExecResult, error) {
	return s.RunCommandWithProtected(ctx, rawCommand, defaultNamespace, nil)
}

// RunCommandWithProtected executes a validated kubectl command string while blocking
// mutating verbs on DefaultProtectedNamespaces plus any caller-supplied protectedNamespaces.
func (s *Service) RunCommandWithProtected(ctx context.Context, rawCommand, defaultNamespace string, protectedNamespaces []string) (KubectlExecResult, error) {
	mode, hostID, hostName := s.Transport()
	started := time.Now()
	res := KubectlExecResult{
		Command:     strings.TrimSpace(rawCommand),
		Transport:   mode,
		SSHHostID:   hostID,
		SSHHostName: hostName,
	}

	args, err := splitKubectlCommand(rawCommand)
	if err != nil {
		res.Error = err.Error()
		res.DurationMs = time.Since(started).Milliseconds()
		return res, err
	}
	if len(args) > 0 && strings.EqualFold(args[0], "kubectl") {
		args = args[1:]
	}
	if len(args) == 0 {
		err := &KubectlError{Message: "kubectl command is required (e.g. get pods -n sandbox)"}
		res.Error = err.Error()
		res.DurationMs = time.Since(started).Milliseconds()
		return res, err
	}

	if err := validateInteractiveKubectlArgs(args, defaultNamespace, protectedNamespaces); err != nil {
		res.Args = args
		res.Error = err.Error()
		res.DurationMs = time.Since(started).Milliseconds()
		return res, err
	}

	res.Args = args
	out, err := s.runKubectl(ctx, args...)
	res.DurationMs = time.Since(started).Milliseconds()
	if err != nil {
		res.Error = err.Error()
		res.Output = out
		return res, err
	}
	res.OK = true
	res.Output = out
	return res, nil
}

func validateInteractiveKubectlArgs(args []string, defaultNamespace string, extraProtected []string) error {
	// Block reading raw Kubernetes Secrets via get/describe/edit/patch/etc.
	verb := ""
	targetNS := strings.TrimSpace(defaultNamespace)
	for i := 0; i < len(args); i++ {
		tok := strings.TrimSpace(args[i])
		lower := strings.ToLower(tok)
		if verb == "" && !strings.HasPrefix(tok, "-") {
			verb = lower
		}
		if lower == "secret" || lower == "secrets" || strings.HasPrefix(lower, "secret/") || strings.HasPrefix(lower, "secrets/") || strings.Contains(lower, ",secret") {
			return &KubectlError{Message: "reading or modifying Kubernetes Secrets is blocked for security"}
		}
		if tok == "-n" || tok == "--namespace" {
			if i+1 < len(args) {
				targetNS = strings.TrimSpace(args[i+1])
			}
		} else if strings.HasPrefix(tok, "--namespace=") {
			targetNS = strings.TrimSpace(strings.TrimPrefix(tok, "--namespace="))
		} else if strings.HasPrefix(tok, "-n=") {
			targetNS = strings.TrimSpace(strings.TrimPrefix(tok, "-n="))
		}
	}

	// Block interactive terminal-only verbs that would hang headless execution.
	if verb == "edit" || verb == "proxy" || verb == "port-forward" || verb == "attach" {
		return &KubectlError{Message: fmt.Sprintf("interactive verb %q is not supported in the web console", verb)}
	}

	// Block mutating commands against protected namespaces (system defaults + user-configured namespaces).
	if mutatingKubectlVerbs[verb] {
		protected := BuildProtectedNamespaceSet(extraProtected)
		nsLower := strings.ToLower(strings.TrimSpace(targetNS))
		if protected[nsLower] {
			return &KubectlError{Message: fmt.Sprintf("mutating kubectl verb %q is blocked for security on protected namespace %q (use a non-protected namespace like sandbox)", verb, nsLower)}
		}
		// Also block `kubectl delete namespace <protected>`
		if verb == "delete" {
			for i := 1; i < len(args)-1; i++ {
				k := strings.ToLower(args[i])
				if k == "ns" || k == "namespace" || k == "namespaces" {
					cand := strings.ToLower(strings.TrimSpace(args[i+1]))
					if protected[cand] {
						return &KubectlError{Message: fmt.Sprintf("deleting protected namespace %q is blocked for security", cand)}
					}
				}
			}
		}
	}

	return nil
}

func splitKubectlCommand(raw string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	escaped := false

	for _, r := range strings.TrimSpace(raw) {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\' && !inSingle:
			escaped = true
		case r == '\'' && !inDouble:
			inSingle = !inSingle
		case r == '"' && !inSingle:
			inDouble = !inDouble
		case (r == ' ' || r == '\t' || r == '\n') && !inSingle && !inDouble:
			if cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if inSingle || inDouble {
		return nil, &KubectlError{Message: "unterminated quote in kubectl command"}
	}
	if cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args, nil
}
