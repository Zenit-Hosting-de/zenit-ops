package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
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
	reSecretPathSegment = regexp.MustCompile(`/(?:secrets?)(?:$|[/?#.,;=&])`)
	reShortFlagCluster  = regexp.MustCompile(`^-[a-zA-Z]+$`)
	reShortVerboseFlag  = regexp.MustCompile(`^-v[0-9]+$`)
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
	set := make(map[string]bool, len(DefaultProtectedNamespaces))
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

var readOnlyKubectlVerbs = map[string]bool{
	"get":           true,
	"describe":      true,
	"logs":          true,
	"top":           true,
	"events":        true,
	"explain":       true,
	"api-resources": true,
	"api-versions":  true,
	"version":       true,
	"cluster-info":  true,
	"diff":          true,
	"auth":          true,
}

var mutatingKubectlVerbs = map[string]bool{
	"delete":    true,
	"drain":     true,
	"cordon":    true,
	"uncordon":  true,
	"taint":     true,
	"replace":   true,
	"patch":     true,
	"apply":     true,
	"scale":     true,
	"rollout":   true,
	"set":       true,
	"create":    true,
	"run":       true,
	"expose":    true,
	"annotate":  true,
	"label":     true,
	"exec":      true,
	"cp":        true,
	"debug":     true,
	"autoscale": true,
}

var clusterLevelMutatingVerbs = map[string]bool{
	"cordon":   true,
	"uncordon": true,
	"drain":    true,
	"taint":    true,
}

var containerCommandVerbs = map[string]bool{
	"exec":  true,
	"run":   true,
	"debug": true,
}

var clusterScopedResourceKinds = map[string]bool{
	"node":                            true,
	"nodes":                           true,
	"no":                              true,
	"clusterrole":                     true,
	"clusterroles":                    true,
	"clusterrolebinding":              true,
	"clusterrolebindings":             true,
	"crd":                             true,
	"crds":                            true,
	"customresourcedefinition":        true,
	"customresourcedefinitions":       true,
	"pv":                              true,
	"persistentvolume":                true,
	"persistentvolumes":               true,
	"validatingwebhookconfiguration":  true,
	"validatingwebhookconfigurations": true,
	"mutatingwebhookconfiguration":    true,
	"mutatingwebhookconfigurations":   true,
	"storageclass":                    true,
	"storageclasses":                  true,
	"sc":                              true,
	"csidriver":                       true,
	"csidrivers":                      true,
	"apiservice":                      true,
	"apiservices":                     true,
	"priorityclass":                   true,
	"priorityclasses":                 true,
}

var blockedKubectlFlags = map[string]bool{
	"--kubeconfig":            true,
	"--kuberc":                true,
	"--as":                    true,
	"--as-group":              true,
	"--as-uid":                true,
	"--server":                true,
	"--token":                 true,
	"--username":              true,
	"--password":              true,
	"--client-certificate":    true,
	"--client-key":            true,
	"--certificate-authority": true,
	"--log-file":              true,
	"--log-dir":               true,
	"--log-flush-frequency":   true,
	"--log-backtrace-at":      true,
	"--filename":              true,
	"--kustomize":             true,
	"--raw":                   true,
}

var kubectlGlobalValueFlags = map[string]bool{
	"-n":                true,
	"--namespace":       true,
	"--context":         true,
	"--cluster":         true,
	"--user":            true,
	"--tls-server-name": true,
	"--request-timeout": true,
	"--cache-dir":       true,
	"--profile":         true,
	"--profile-output":  true,
	"-v":                true,
	"--v":               true,
	"--vmodule":         true,
}

var kubectlMutateValueFlags = map[string]bool{
	"--cascade":        true,
	"--dry-run":        true,
	"--field-selector": true,
	"--grace-period":   true,
	"-o":               true,
	"--output":         true,
	"-l":               true,
	"--selector":       true,
	"--template":       true,
	"--timeout":        true,
	"-p":               true,
	"--patch":          true,
	"--type":           true,
	"--field-manager":  true,
	"--replicas":       true,
	"-c":               true,
	"--container":      true,
	"--port":           true,
	"--target-port":    true,
	"--name":           true,
	"--image":          true,
	"--min":            true,
	"--max":            true,
	"--cpu-percent":    true,
	"--overrides":      true,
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

	const maxKubectlArgs = 256
	if len(args) > maxKubectlArgs {
		return "", &KubectlError{Message: fmt.Sprintf("too many kubectl arguments (%d > %d)", len(args), maxKubectlArgs)}
	}

	parts := []string{"kubectl"}
	for _, arg := range args {
		parts = append(parts, fsutil.ShellQuote(arg))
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
	verb := ""
	verbIdx := -1
	targetNS := strings.TrimSpace(defaultNamespace)
	allNamespaces := false
	afterDoubleDash := false

	for i := 0; i < len(args); i++ {
		tok := strings.TrimSpace(args[i])
		lower := strings.ToLower(tok)

		// Inspect every positional and flag arg (even after --) for secret references.
		if argReferencesSecret(tok) {
			return &KubectlError{Message: "reading or modifying Kubernetes Secrets is blocked for security"}
		}

		if !afterDoubleDash {
			if tok == "--" {
				afterDoubleDash = true
				continue
			}
			if flag := blockedKubectlFlag(tok, lower); flag != "" {
				return &KubectlError{Message: fmt.Sprintf("kubectl flag %q is blocked for security", flag)}
			}
			if tok == "-A" || lower == "--all-namespaces" {
				allNamespaces = true
				continue
			}
			if strings.HasPrefix(lower, "--all-namespaces=") {
				if isTruthyKubectlBool(strings.TrimPrefix(lower, "--all-namespaces=")) {
					allNamespaces = true
				}
				continue
			}
			if tok == "-n" || tok == "--namespace" {
				if i+1 >= len(args) {
					return &KubectlError{Message: fmt.Sprintf("flag %q requires a namespace value", tok)}
				}
				next := strings.TrimSpace(args[i+1])
				if argReferencesSecret(next) {
					return &KubectlError{Message: "reading or modifying Kubernetes Secrets is blocked for security"}
				}
				targetNS = next
				i++
				continue
			}
			if strings.HasPrefix(tok, "--namespace=") {
				targetNS = strings.TrimSpace(strings.TrimPrefix(tok, "--namespace="))
				continue
			}
			if strings.HasPrefix(tok, "-n=") {
				targetNS = strings.TrimSpace(strings.TrimPrefix(tok, "-n="))
				continue
			}
			if strings.HasPrefix(tok, "-n") && len(tok) > 2 {
				targetNS = strings.TrimSpace(strings.TrimPrefix(tok, "-n"))
				continue
			}
			if reShortFlagCluster.MatchString(tok) && strings.ContainsRune(tok[1:], 'A') {
				return &KubectlError{Message: fmt.Sprintf("short flag cluster %q containing -A (--all-namespaces) is blocked for security", tok)}
			}
			if verb == "" && strings.HasPrefix(tok, "-") {
				flagName := lower
				hasEq := strings.Contains(tok, "=")
				if hasEq {
					flagName = strings.SplitN(lower, "=", 2)[0]
				}
				if kubectlGlobalValueFlags[flagName] {
					if !hasEq {
						if i+1 >= len(args) {
							return &KubectlError{Message: fmt.Sprintf("flag %q requires a value", tok)}
						}
						next := strings.TrimSpace(args[i+1])
						if argReferencesSecret(next) {
							return &KubectlError{Message: "reading or modifying Kubernetes Secrets is blocked for security"}
						}
						i++
					}
					continue
				}
				if reShortVerboseFlag.MatchString(tok) {
					continue
				}
				return &KubectlError{Message: fmt.Sprintf("global flag %q before kubectl verb is not allowed for security", flagName)}
			}
		}

		if verb == "" {
			verb = lower
			verbIdx = i
		}
	}

	if verb == "" {
		return &KubectlError{Message: "kubectl command verb is required"}
	}

	// Block interactive terminal-only verbs that would hang headless execution.
	if verb == "edit" || verb == "proxy" || verb == "port-forward" || verb == "attach" {
		return &KubectlError{Message: fmt.Sprintf("interactive verb %q is not supported in the web console", verb)}
	}

	if !readOnlyKubectlVerbs[verb] && !mutatingKubectlVerbs[verb] {
		return &KubectlError{Message: fmt.Sprintf("kubectl verb %q is not allowed in the web console", verb)}
	}

	// Block mutating commands against all namespaces, empty/implicit namespaces, protected namespaces,
	// or cluster-scoped resources.
	if mutatingKubectlVerbs[verb] {
		if clusterLevelMutatingVerbs[verb] {
			return &KubectlError{Message: fmt.Sprintf("cluster-level mutating kubectl verb %q is blocked for security", verb)}
		}
		if allNamespaces {
			return &KubectlError{Message: fmt.Sprintf("mutating kubectl verb %q with --all-namespaces/-A is blocked for security", verb)}
		}
		protected := BuildProtectedNamespaceSet(extraProtected)
		nsLower := strings.ToLower(strings.TrimSpace(targetNS))
		if nsLower == "" {
			return &KubectlError{Message: fmt.Sprintf("mutating kubectl verb %q requires an explicit non-protected namespace", verb)}
		}
		if protected[nsLower] {
			return &KubectlError{Message: fmt.Sprintf("mutating kubectl verb %q is blocked for security on protected namespace %q (use a non-protected namespace like sandbox)", verb, nsLower)}
		}
		if verbIdx >= 0 {
			if err := validateMutatingResourceArgs(verb, args[verbIdx+1:], protected); err != nil {
				return err
			}
		}
	}

	return nil
}

func blockedKubectlFlag(tok, lower string) string {
	if strings.HasPrefix(lower, "--") {
		name := lower
		if idx := strings.IndexByte(lower, '='); idx >= 0 {
			name = lower[:idx]
		}
		if blockedKubectlFlags[name] {
			return name
		}
		return ""
	}
	for _, short := range []string{"-s", "-f", "-k"} {
		if tok == short || strings.HasPrefix(tok, short+"=") || (strings.HasPrefix(tok, short) && len(tok) > len(short)) {
			return short
		}
	}
	return ""
}

func validateMutatingResourceArgs(verb string, args []string, protected map[string]bool) error {
	sawNS := false
	nsSelectorFlag := ""
	inFlags := true
	for i := 0; i < len(args); i++ {
		tok := strings.TrimSpace(args[i])
		if inFlags && tok == "--" {
			if containerCommandVerbs[verb] {
				break
			}
			inFlags = false
			continue
		}
		if inFlags && strings.HasPrefix(tok, "-") {
			if flag := namespaceSelectorOrAllFlag(tok); flag != "" {
				if sawNS {
					return &KubectlError{Message: fmt.Sprintf("mutating namespace resources with %q (verb %q) is blocked for security", flag, verb)}
				}
				nsSelectorFlag = flag
			}
			if kubectlMutateFlagTakesValue(tok) && !strings.Contains(tok, "=") && i+1 < len(args) {
				i++
			}
			continue
		}
		if verb == "cp" {
			if colon := strings.IndexByte(tok, ':'); colon > 0 {
				left := tok[:colon]
				if isProtectedHostPath(left) {
					return &KubectlError{Message: fmt.Sprintf("mutating kubectl verb %q is blocked for security on protected host path %q", verb, left)}
				}
				if slash := strings.IndexByte(left, '/'); slash > 0 {
					cpNS := strings.ToLower(strings.TrimSpace(left[:slash]))
					if protected[cpNS] {
						return &KubectlError{Message: fmt.Sprintf("mutating kubectl verb %q is blocked for security on protected namespace %q", verb, cpNS)}
					}
				}
			} else if isProtectedHostPath(tok) {
				return &KubectlError{Message: fmt.Sprintf("mutating kubectl verb %q is blocked for security on protected host path %q", verb, tok)}
			}
			continue
		}
		// Skip label/annotation/set key=value assignments so values like env=node
		// are not misclassified as resource kinds.
		if strings.Contains(tok, "=") {
			continue
		}
		for _, part := range strings.Split(strings.ToLower(tok), ",") {
			part = strings.TrimSpace(part)
			if part == "" || strings.Contains(part, "=") {
				continue
			}
			if slash := strings.IndexByte(part, '/'); slash > 0 {
				kind := part[:slash]
				name := strings.TrimSpace(part[slash+1:])
				if isClusterScopedResourceKind(kind) {
					return &KubectlError{Message: fmt.Sprintf("mutating cluster-scoped resource %q with verb %q is blocked for security", normalizeResourceKind(kind), verb)}
				}
				if isNamespaceResourceKind(kind) && protected[name] {
					return &KubectlError{Message: fmt.Sprintf("mutating protected namespace %q with verb %q is blocked for security", name, verb)}
				}
				continue
			}
			if isClusterScopedResourceKind(part) {
				return &KubectlError{Message: fmt.Sprintf("mutating cluster-scoped resource %q with verb %q is blocked for security", normalizeResourceKind(part), verb)}
			}
			if isNamespaceResourceKind(part) {
				sawNS = true
				if nsSelectorFlag != "" {
					return &KubectlError{Message: fmt.Sprintf("mutating namespace resources with %q (verb %q) is blocked for security", nsSelectorFlag, verb)}
				}
				continue
			}
			if sawNS && protected[part] {
				return &KubectlError{Message: fmt.Sprintf("mutating protected namespace %q with verb %q is blocked for security", part, verb)}
			}
		}
	}
	return nil
}

func namespaceSelectorOrAllFlag(tok string) string {
	lower := strings.ToLower(strings.TrimSpace(tok))
	switch {
	case lower == "--all" || strings.HasPrefix(lower, "--all="):
		return "--all"
	case tok == "-A":
		return "-A"
	case tok == "-l" || strings.HasPrefix(tok, "-l="), strings.HasPrefix(tok, "-l") && len(tok) > 2:
		return "-l"
	case lower == "--selector" || strings.HasPrefix(lower, "--selector="):
		return "--selector"
	case lower == "--field-selector" || strings.HasPrefix(lower, "--field-selector="):
		return "--field-selector"
	}
	return ""
}

func isProtectedHostPath(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	norm := strings.ReplaceAll(trimmed, "\\", "/")
	if config.IsProtectedPath(trimmed) || config.IsProtectedPath(norm) {
		return true
	}
	cleaned := path.Clean(norm)
	lower := strings.ToLower(cleaned)
	for _, seg := range strings.Split(lower, "/") {
		switch seg {
		case ".ssh", ".zenit-ops", ".gnupg", ".git", ".aws", ".kube":
			return true
		}
	}
	rel := lower
	for strings.HasPrefix(rel, "../") {
		rel = strings.TrimPrefix(rel, "../")
	}
	for _, p := range []string{
		"/etc/shadow",
		"/etc/shadow-",
		"/etc/gshadow",
		"/etc/gshadow-",
		"/etc/sudoers",
		"/etc/sudoers.d",
		"/etc/ssh",
		"/etc/ssl/private",
		"/etc/kubernetes",
		"/proc",
		"/sys",
		"/dev",
	} {
		if lower == p || strings.HasPrefix(lower, p+"/") {
			return true
		}
		pRel := strings.TrimPrefix(p, "/")
		if (strings.HasPrefix(lower, "../") || strings.HasPrefix(lower, "./")) && (rel == pRel || strings.HasPrefix(rel, pRel+"/")) {
			return true
		}
	}
	return false
}

func argReferencesSecret(tok string) bool {
	lower := strings.ToLower(strings.TrimSpace(tok))
	if lower == "" {
		return false
	}
	if reSecretPathSegment.MatchString(lower) {
		return true
	}
	candidates := []string{lower}
	if strings.Contains(lower, "=") {
		candidates = append(candidates, strings.Split(lower, "=")...)
	}
	for _, cand := range candidates {
		for _, part := range strings.Split(cand, ",") {
			p := strings.TrimSpace(part)
			if p == "" {
				continue
			}
			if reSecretPathSegment.MatchString(p) {
				return true
			}
			if idx := strings.IndexByte(p, '/'); idx >= 0 {
				p = p[:idx]
			}
			if idx := strings.IndexByte(p, '.'); idx >= 0 {
				p = p[:idx]
			}
			if p == "secret" || p == "secrets" {
				return true
			}
		}
	}
	return false
}

func normalizeResourceKind(raw string) string {
	kind := strings.ToLower(strings.TrimSpace(raw))
	if idx := strings.IndexByte(kind, '.'); idx >= 0 {
		kind = kind[:idx]
	}
	return kind
}

func isNamespaceResourceKind(raw string) bool {
	kind := normalizeResourceKind(raw)
	return kind == "ns" || kind == "namespace" || kind == "namespaces"
}

func isClusterScopedResourceKind(raw string) bool {
	return clusterScopedResourceKinds[normalizeResourceKind(raw)]
}

func isTruthyKubectlBool(val string) bool {
	b, err := strconv.ParseBool(strings.TrimSpace(val))
	return err == nil && b
}

func kubectlMutateFlagTakesValue(flag string) bool {
	return kubectlGlobalValueFlags[flag] || kubectlMutateValueFlags[flag]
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
