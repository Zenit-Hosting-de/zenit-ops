package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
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
	"cordon":   true,
	"uncordon": true,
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
	// Not mutating API verbs, but they run code in or write into pods of the target namespace.
	"exec":      true,
	"debug":     true,
	"autoscale": true,
	"reconcile": true, // auth reconcile writes RBAC objects
}

// Commands refused outright: cp/kustomize read or write files on the kubectl host, drain/taint evict pods of
// every namespace (protected ones included), certificate approve mints client credentials like create token.
var blockedKubectlVerbs = map[string]bool{"cp": true, "kustomize": true, "drain": true, "taint": true, "certificate": true}

// Flags that redirect kubectl to another API server, swap credentials, print raw kubeconfig/API/Secret data
// (--resolve, --show-secrets, --vmodule response-body logging), or read/write files on the kubectl host.
var blockedKubectlFlags = []string{
	"--server", "--kubeconfig", "--token", "--as", "--as-group", "--as-uid", "--username", "--password",
	"--client-certificate", "--client-key", "--certificate-authority", "--insecure-skip-tls-verify",
	"--tls-server-name", "--raw", "--flatten", "--resolve", "--show-secrets", "--vmodule",
	"--profile-output", "--from-file", "--from-env-file",
}

// -o go-template-file=/path, jsonpath-file, custom-columns-file print a local file of the kubectl host (e.g. the raw kubeconfig).
var reFileOutputFormat = regexp.MustCompile(`(template|jsonpath|columns)-?file`)

// Long flags that never take the next token as their value in an allowed command (booleans, and the
// optional-value flags --dry-run/--validate/--cascade). Unlisted flags are assumed to take a value.
var boolKubectlFlags = map[string]bool{
	"--all": true, "--all-containers": true, "--all-namespaces": true, "--allow-missing-template-keys": true,
	"--command": true, "--delete-emptydir-data": true, "--follow": true, "--force": true, "--force-conflicts": true,
	"--ignore-errors": true, "--ignore-not-found": true, "--interactive": true, "--list": true, "--local": true,
	"--minify": true, "--no-headers": true, "--now": true, "--output-watch-events": true, "--overwrite": true,
	"--previous": true, "--privileged": true, "--prune": true, "--quiet": true, "--recursive": true, "--rm": true,
	"--save-config": true, "--server-side": true, "--show-kind": true, "--show-labels": true,
	"--show-managed-fields": true, "--stdin": true, "--timestamps": true, "--tty": true, "--wait": true,
	"--watch": true, "--watch-only": true, "--dry-run": true, "--validate": true, "--cascade": true,
}

// Built-in kubectl commands; anything else would run a kubectl-<name> plugin binary (e.g. view-secret).
var knownKubectlCommands = map[string]bool{
	"annotate": true, "api-resources": true, "api-versions": true, "apply": true, "attach": true, "auth": true,
	"autoscale": true, "certificate": true, "cluster-info": true, "completion": true, "config": true, "cordon": true,
	"cp": true, "create": true, "debug": true, "delete": true, "describe": true, "diff": true, "drain": true,
	"edit": true, "events": true, "exec": true, "explain": true, "expose": true, "get": true, "help": true,
	"kustomize": true, "label": true, "logs": true, "options": true, "patch": true, "plugin": true,
	"port-forward": true, "proxy": true, "replace": true, "rollout": true, "run": true, "scale": true, "set": true,
	"taint": true, "top": true, "uncordon": true, "version": true, "wait": true,
}

// Root-level boolean flags; cobra does not take the next token as their value.
var rootBoolKubectlFlags = map[string]bool{
	"--disable-compression": true, "--insecure-skip-tls-verify": true, "--match-server-version": true, "--warnings-as-errors": true,
	"--help": true, "-h": true,
}

// Shorthands that are boolean in every kubectl command that defines them (-f/-p are booleans only in logs).
var kubectlBoolShorthands = map[byte]bool{'A': true, 'R': true, 'i': true, 'q': true, 't': true, 'w': true}

// Commands whose arguments after "--" are a container command rather than kubectl arguments.
var commandAfterDashKubectlVerbs = map[string]bool{"exec": true, "run": true, "debug": true, "create": true}

// Read-only subcommands of otherwise mutating or flagged commands ("auth can-i delete pods" deletes nothing).
var readOnlyKubectlSubcommands = map[string]map[string]bool{
	"auth":    {"can-i": true, "whoami": true},
	"rollout": {"status": true, "history": true},
}

var kubeconfigMutatingSubcommands = []string{
	"set", "set-cluster", "set-credentials", "set-context", "unset",
	"delete-cluster", "delete-context", "delete-user", "rename-context",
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

	// An unusable default would be validated as the target but never passed to kubectl.
	ns, err := validateKubeNamespace(defaultNamespace)
	nsGiven := false
	if err == nil {
		nsGiven, err = validateInteractiveKubectlArgs(args, ns, protectedNamespaces)
	}
	if err != nil {
		res.Args = args
		res.Error = err.Error()
		res.DurationMs = time.Since(started).Milliseconds()
		return res, err
	}
	// Run in the namespace that was validated, not in the kubeconfig context's namespace.
	if !nsGiven && ns != "" && ns != "_all" {
		args = append([]string{"--namespace=" + ns}, args...)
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

// validateInteractiveKubectlArgs enforces the console guardrails and reports whether args select namespaces themselves.
// Checks are deliberately token-based (any position before "--") so flag values placed before the verb cannot hide it.
func validateInteractiveKubectlArgs(args []string, defaultNamespace string, extraProtected []string) (bool, error) {
	verbIdx := kubectlCommandIndex(args)
	verb := ""
	if verbIdx >= 0 {
		verb = strings.ToLower(strings.TrimSpace(args[verbIdx]))
	}
	explicitNS, allNS, bulk, positional, fromFile, printsObjects := false, false, false, false, false, false
	targetNS := strings.TrimSpace(defaultNamespace)
	if targetNS == "_all" {
		targetNS = "" // no single namespace: kubectl would fall back to the kubeconfig context's namespace
	}
	var words []string
	for i := 0; i < len(args); i++ {
		tok := strings.TrimSpace(args[i])
		lower := strings.ToLower(tok)
		if tok == "--" && !positional {
			if commandAfterDashKubectlVerbs[verb] {
				break // container command of exec/run/debug, not kubectl arguments
			}
			positional = true // everything after "--" is a resource argument for kubectl ("get -- secrets")
			continue
		}
		value := lower
		if j := strings.IndexByte(lower, '='); strings.HasPrefix(tok, "-") && j >= 0 {
			value = lower[j+1:] // e.g. --from=secret/db-creds
		}
		if isSecretRef(value) {
			return false, &KubectlError{Message: "reading or modifying Kubernetes Secrets is blocked for security"}
		}
		if reFileOutputFormat.MatchString(lower) {
			return false, &KubectlError{Message: "file-based output formats (go-template-file, jsonpath-file, custom-columns-file) read files on the kubectl host and are blocked in the web console"}
		}
		if positional || !strings.HasPrefix(tok, "-") {
			words = append(words, lower)
			continue
		}
		for _, f := range blockedKubectlFlags {
			if lower == f || strings.HasPrefix(lower, f+"=") {
				return false, &KubectlError{Message: fmt.Sprintf("kubectl flag %q is blocked for security in the web console", f)}
			}
		}
		// pflag reads "-itn ns" as -i -t -n ns and "-RA" as -R -A: skip leading boolean shorthands.
		if len(tok) > 2 && tok[1] != '-' {
			k := 1
			for ; k < len(tok) && (kubectlBoolShorthands[tok[k]] || (verb == "logs" && (tok[k] == 'f' || tok[k] == 'p'))); k++ {
				allNS = allNS || tok[k] == 'A'
			}
			if k == len(tok) {
				continue
			}
			tok, lower = "-"+tok[k:], "-"+lower[k:]
		}
		// pflag takes the next token as the value even if it starts with "-": "--cache-dir -n x" or "--cache-dir --"
		// would hide a namespace flag or "--" from kubectl while these checks still count it.
		if i+1 < len(args) && strings.HasPrefix(strings.TrimSpace(args[i+1]), "-") && kubectlFlagTakesNext(tok, verb) {
			return false, &KubectlError{Message: fmt.Sprintf("ambiguous kubectl flag %q followed by %q: write %s=<value> (or %s=true for a boolean flag)", tok, strings.TrimSpace(args[i+1]), tok, tok)}
		}
		switch {
		case strings.HasPrefix(tok, "-s"):
			return false, &KubectlError{Message: "kubectl flag \"-s\" (--server) is blocked for security in the web console"}
		case tok == "-n" || tok == "--namespace" || tok == "--context":
			if i+1 < len(args) {
				if tok != "--context" {
					targetNS, explicitNS = strings.TrimSpace(args[i+1]), true
				}
				i++
			}
		case strings.HasPrefix(tok, "--namespace="):
			targetNS, explicitNS = strings.TrimSpace(strings.TrimPrefix(tok, "--namespace=")), true
		case strings.HasPrefix(tok, "-n"):
			targetNS, explicitNS = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(tok, "-n"), "=")), true
		case tok == "-A" || boolFlagOn(lower, "--all-namespaces"):
			allNS = true
		case boolFlagOn(lower, "--all") || strings.HasPrefix(tok, "-l") || strings.HasPrefix(lower, "--selector") || strings.HasPrefix(lower, "--field-selector"):
			bulk = true
		case strings.HasPrefix(tok, "-v") || tok == "--v" || strings.HasPrefix(tok, "--v="):
			level := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(tok, "--v"), "-v"), "=")
			if level == "" && i+1 < len(args) {
				level = strings.TrimSpace(args[i+1])
			}
			if n, err := strconv.Atoi(level); err != nil || n >= 8 {
				return false, &KubectlError{Message: "kubectl verbosity -v=8 and higher logs API response bodies (Secrets included) and is blocked in the web console"}
			}
		case verb != "logs" && (strings.HasPrefix(tok, "-f") || strings.HasPrefix(tok, "-k") || strings.HasPrefix(lower, "--filename") || strings.HasPrefix(lower, "--kustomize")):
			fromFile = true
		case strings.HasPrefix(tok, "-o") || strings.HasPrefix(lower, "--output") || strings.HasPrefix(lower, "--template"):
			printsObjects = true
		}
	}

	if !knownKubectlCommands[verb] {
		return explicitNS, &KubectlError{Message: fmt.Sprintf("%q is not a built-in kubectl command (plugins are not allowed in the web console)", verb)}
	}
	// Block interactive terminal-only verbs that would hang headless execution.
	if verb == "edit" || verb == "proxy" || verb == "port-forward" || verb == "attach" {
		return explicitNS, &KubectlError{Message: fmt.Sprintf("interactive verb %q is not supported in the web console", verb)}
	}
	if blockedKubectlVerbs[verb] {
		return explicitNS, &KubectlError{Message: fmt.Sprintf("kubectl %s is blocked for security in the web console (host files, node-wide eviction or credential minting)", verb)}
	}
	// The kind is hidden in the manifest, so "get -f db-secret.yaml -o yaml" would print a Secret.
	if fromFile && printsObjects {
		return explicitNS, &KubectlError{Message: "printing objects selected by -f/-k (-o/--template) is blocked for security: a manifest can name a Secret"}
	}

	if slices.Contains(words, "config") && slices.Contains(words, "view") {
		return explicitNS, &KubectlError{Message: "kubectl config view prints kubeconfig credentials (auth-provider tokens, exec env) and is blocked in the web console; use config get-contexts"}
	}
	if slices.Contains(words, "config") {
		for _, sub := range kubeconfigMutatingSubcommands {
			if slices.Contains(words, sub) {
				return explicitNS, &KubectlError{Message: fmt.Sprintf("modifying the kubeconfig (config %s) is blocked for security in the web console", sub)}
			}
		}
	}

	if slices.Contains(words, "create") && slices.Contains(words, "token") {
		return explicitNS, &KubectlError{Message: "minting service account tokens (create token) is blocked for security"}
	}

	mutating := ""
	for _, w := range words {
		if mutatingKubectlVerbs[w] {
			mutating = w
			break
		}
	}
	// Only when the subcommand directly follows the command and nothing precedes it, so cobra resolves the same one.
	if len(words) > 0 && words[0] == verb && verbIdx+1 < len(args) && readOnlyKubectlSubcommands[verb][strings.ToLower(strings.TrimSpace(args[verbIdx+1]))] {
		mutating = ""
	}
	if mutating == "" {
		return explicitNS || allNS, nil
	}

	// Block mutating commands against protected namespaces (system defaults + user-configured namespaces).
	protected := BuildProtectedNamespaceSet(extraProtected)
	if allNS {
		return explicitNS, &KubectlError{Message: fmt.Sprintf("mutating kubectl verb %q across all namespaces is blocked for security (protected namespaces would be affected)", mutating)}
	}
	nsLower := strings.ToLower(targetNS)
	if nsLower == "" {
		return explicitNS, &KubectlError{Message: fmt.Sprintf("mutating kubectl verb %q requires an explicit namespace (-n), the kubeconfig default may be protected", mutating)}
	}
	if protected[nsLower] {
		return explicitNS, &KubectlError{Message: fmt.Sprintf("mutating kubectl verb %q is blocked for security on protected namespace %q (use a non-protected namespace like sandbox)", mutating, nsLower)}
	}
	// Also block mutating Namespace objects that are protected: `delete ns a kube-system`, `delete namespace/kube-system`, `delete ns --all`.
	if slices.ContainsFunc(words, isNamespaceRef) {
		if bulk {
			return explicitNS, &KubectlError{Message: "mutating namespaces by --all or selector is blocked for security"}
		}
		for _, w := range words {
			for _, part := range strings.Split(w, ",") {
				if name := part[strings.LastIndexByte(part, '/')+1:]; protected[name] {
					return explicitNS, &KubectlError{Message: fmt.Sprintf("mutating protected namespace %q is blocked for security", name)}
				}
			}
		}
	}
	return explicitNS || allNS, nil
}

// kubectlCommandIndex locates the command word like cobra does: a flag without "=" before it
// consumes the next token unless it is a root-level boolean flag. Returns -1 if there is none.
func kubectlCommandIndex(args []string) int {
	for i := 0; i < len(args); i++ {
		tok := strings.TrimSpace(args[i])
		if tok == "--" {
			return -1
		}
		if !strings.HasPrefix(tok, "-") {
			return i
		}
		if !strings.Contains(tok, "=") && (strings.HasPrefix(tok, "--") || len(tok) == 2) && !rootBoolKubectlFlags[strings.ToLower(tok)] {
			i++
		}
	}
	return -1
}

// kubectlFlagTakesNext reports whether pflag may read the token after flag tok (a combined shorthand reduced
// to its last letter) as the flag's value.
func kubectlFlagTakesNext(tok, verb string) bool {
	switch {
	case strings.Contains(tok, "=") || rootBoolKubectlFlags[tok] || boolKubectlFlags[tok]:
		return false
	case strings.HasPrefix(tok, "--"):
		return true
	}
	return len(tok) == 2 && !kubectlBoolShorthands[tok[1]] && (verb != "logs" || (tok[1] != 'f' && tok[1] != 'p'))
}

// boolFlagOn reports whether lower sets the boolean flag name to anything but an explicit false ("--all=1" is true).
func boolFlagOn(lower, name string) bool {
	v, ok := strings.CutPrefix(lower, name+"=")
	if !ok {
		return lower == name
	}
	b, err := strconv.ParseBool(v)
	return err != nil || b
}

func isNamespaceRef(arg string) bool {
	for _, part := range strings.Split(arg, ",") {
		if j := strings.IndexAny(part, "./"); j >= 0 {
			part = part[:j]
		}
		if part == "ns" || part == "namespace" || part == "namespaces" {
			return true
		}
	}
	return false
}

// isSecretRef reports whether a kubectl resource argument names Secrets, including lists
// ("pods,secrets"), kind/name ("secret/db") and group-qualified forms ("secrets.v1.").
func isSecretRef(arg string) bool {
	for _, part := range strings.Split(arg, ",") {
		if j := strings.IndexAny(part, "./"); j >= 0 {
			part = part[:j]
		}
		if part == "secret" || part == "secrets" {
			return true
		}
	}
	return false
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
