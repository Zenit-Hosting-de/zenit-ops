package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/environments"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/k8s"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
)

const (
	maxPromptLogsBytes   = 12 * 1024
	maxPromptEventsBytes = 4 * 1024
)

func parseDevOpsBoolQuery(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

type (
	k8sPodLogsContextOptions interface {
		PodLogsForContextWithOptions(ctx context.Context, kubeContext, namespace, pod, container string, tail int, previous bool) (string, error)
	}
	k8sPodLogsOptions interface {
		PodLogsWithOptions(ctx context.Context, namespace, pod, container string, tail int, previous bool) (string, error)
	}
	k8sContextSwitcher interface {
		SwitchContext(ctx context.Context, contextName string) error
	}
	k8sWorkloadLister interface {
		ListWorkloads(ctx context.Context, namespace string) (k8s.WorkloadList, error)
	}
	k8sResourceDescriber interface {
		DescribeResource(ctx context.Context, kind, namespace, name string) (string, error)
	}
	k8sResourceYAMLReader interface {
		GetResourceYAML(ctx context.Context, kind, namespace, name string) (string, error)
	}
	k8sRolloutRestarter interface {
		RolloutRestartDeployment(ctx context.Context, namespace, name string) (string, error)
	}
	k8sDeploymentScaler interface {
		ScaleDeployment(ctx context.Context, namespace, name string, replicas int) (string, error)
	}
	k8sPodDeleter interface {
		DeletePod(ctx context.Context, namespace, name string) (string, error)
	}
	k8sTransportSwitcher interface {
		SetTransportSSH(hostID string) error
		WithSSHHost(hostID string) *k8s.Service
	}
	k8sTransportReporter interface {
		Transport() (mode, hostID, hostName string)
	}
	k8sNodeLister interface {
		Nodes(ctx context.Context, kubeContext string) ([]k8s.NodeInfo, error)
	}
	k8sNamespaceCreator interface {
		CreateNamespace(ctx context.Context, name string, labels map[string]string) (string, error)
	}
	k8sNamespaceCreatorWithProtected interface {
		CreateNamespaceWithProtected(ctx context.Context, name string, labels map[string]string, protectedNamespaces []string) (string, error)
	}
	k8sCommandRunner interface {
		RunCommand(ctx context.Context, rawCommand, defaultNamespace string) (k8s.KubectlExecResult, error)
	}
	k8sCommandRunnerWithProtected interface {
		RunCommandWithProtected(ctx context.Context, rawCommand, defaultNamespace string, protectedNamespaces []string) (k8s.KubectlExecResult, error)
	}
)

func (s *Server) mergedK8sProtectedNamespaces(extra []string) []string {
	var out []string
	if s.deps.Store != nil {
		out = append(out, s.deps.Store.GetK8sProtectedNamespaces()...)
		if s.deps.Environments != nil {
			for _, ws := range s.deps.Store.ListWorkspaces() {
				for _, env := range s.deps.Environments.List(ws.ID) {
					if env.Protected || env.Kind == environments.KindProd {
						out = append(out, env.KubeNamespace)
					}
				}
			}
		}
	}
	out = append(out, extra...)
	return out
}

// k8sMutationBlocked applies the kubectl console's protected-namespace rule to the dedicated mutation endpoints.
func (s *Server) k8sMutationBlocked(w http.ResponseWriter, ns, kubectlCmd string) bool {
	if ns == "" {
		writeErr(w, http.StatusBadRequest, "namespace is required")
		return true
	}
	// "default" is where dev workloads live; the UI buttons stay usable there unless the user protected it.
	configured := s.mergedK8sProtectedNamespaces(nil)
	userProtected := slices.ContainsFunc(configured, func(c string) bool { return strings.EqualFold(strings.TrimSpace(c), ns) })
	if k8s.BuildProtectedNamespaceSet(configured)[strings.ToLower(ns)] && (!strings.EqualFold(ns, "default") || userProtected) {
		writeErr(w, http.StatusForbidden, fmt.Sprintf("namespace %q is protected", ns))
		return true
	}
	return s.k8sSSHPolicyBlocked(w, "", kubectlCmd+" -n "+ns)
}

// k8sContextMismatch refuses a mutation meant for a context other than the active one:
// the mutation methods always act on kubectl's current context.
func (s *Server) k8sContextMismatch(w http.ResponseWriter, r *http.Request, ctxName string) bool {
	if ctxName == "" {
		return false
	}
	var cur string
	if cc, ok := s.deps.Kubernetes.(interface{ CurrentContext(context.Context) string }); ok {
		cur = cc.CurrentContext(r.Context()) // one kubectl call instead of a full Overview (several SSH round trips)
	} else {
		cur = s.deps.Kubernetes.Overview(r.Context()).CurrentContext
	}
	if cur = strings.TrimSpace(cur); cur != "" && cur != ctxName {
		writeErr(w, http.StatusConflict, fmt.Sprintf("Kontext %q ist nicht aktiv (aktiv: %q). Bitte zuerst den Kontext wechseln.", ctxName, cur))
		return true
	}
	return false
}

// k8sSSHPolicyBlocked enforces the SSH group policy of the host kubectl runs on (explicit or global SSH transport).
func (s *Server) k8sSSHPolicyBlocked(w http.ResponseWriter, sshHostID, kubectlCmd string) bool {
	hostID := strings.TrimSpace(sshHostID)
	if t, ok := s.deps.Kubernetes.(k8sTransportReporter); ok && hostID == "" {
		if mode, id, _ := t.Transport(); mode == "ssh" {
			hostID = id
		}
	}
	if hostID == "" {
		return false
	}
	if err := s.sshHostPolicyErr(hostID, kubectlCmd); err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return true
	}
	return false
}

func (s *Server) k8sForSSHHost(sshHostID string) k8s.Inspector {
	trimmed := strings.TrimSpace(sshHostID)
	if trimmed == "" || s.deps.Kubernetes == nil {
		return s.deps.Kubernetes
	}
	if sw, ok := s.deps.Kubernetes.(k8sTransportSwitcher); ok {
		return sw.WithSSHHost(trimmed)
	}
	return s.deps.Kubernetes
}

func isK8sBlockedSecurityErr(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "blocked for security")
}

func (s *Server) handleK8sPodLogs(w http.ResponseWriter, r *http.Request) {
	if s.deps.Kubernetes == nil {
		writeErr(w, http.StatusServiceUnavailable, "kubernetes service not configured")
		return
	}

	ctxName := strings.TrimSpace(r.URL.Query().Get("context"))
	ns := strings.TrimSpace(r.URL.Query().Get("namespace"))
	pod := strings.TrimSpace(r.URL.Query().Get("pod"))
	container := strings.TrimSpace(r.URL.Query().Get("container"))
	previous := parseDevOpsBoolQuery(r.URL.Query().Get("previous"))
	if pod == "" {
		writeErr(w, http.StatusBadRequest, "pod parameter is required")
		return
	}

	tail := 150
	if rawTail := strings.TrimSpace(r.URL.Query().Get("tail")); rawTail != "" {
		if parsed, err := strconv.Atoi(rawTail); err == nil {
			tail = parsed
		}
	}

	var (
		logs string
		err  error
	)
	if op, ok := s.deps.Kubernetes.(k8sPodLogsContextOptions); ok {
		logs, err = op.PodLogsForContextWithOptions(r.Context(), ctxName, ns, pod, container, tail, previous)
	} else if ctxName == "" {
		if op, ok := s.deps.Kubernetes.(k8sPodLogsOptions); ok {
			logs, err = op.PodLogsWithOptions(r.Context(), ns, pod, container, tail, previous)
		} else {
			logs, err = s.deps.Kubernetes.PodLogs(r.Context(), ctxName, ns, pod, tail)
		}
	} else {
		logs, err = s.deps.Kubernetes.PodLogs(r.Context(), ctxName, ns, pod, tail)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	events, evErr := s.deps.Kubernetes.PodEvents(r.Context(), ctxName, ns, pod)
	if evErr != nil {
		events = fmt.Sprintf("(Pod-Events konnten nicht geladen werden: %s)", evErr.Error())
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"context":   ctxName,
		"namespace": ns,
		"pod":       pod,
		"container": container,
		"previous":  previous,
		"logs":      logs,
		"events":    events,
	})
}

func (s *Server) handleK8sSwitchContext(w http.ResponseWriter, r *http.Request) {
	if s.deps.Kubernetes == nil {
		writeErr(w, http.StatusServiceUnavailable, "kubernetes service not configured")
		return
	}
	op, ok := s.deps.Kubernetes.(k8sContextSwitcher)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "kubernetes context switching not supported")
		return
	}

	var body struct {
		Context     string `json:"context"`
		ContextName string `json:"contextName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	ctxName := strings.TrimSpace(body.Context)
	if ctxName == "" {
		ctxName = strings.TrimSpace(body.ContextName)
	}
	if ctxName == "" {
		writeErr(w, http.StatusBadRequest, "context is required")
		return
	}

	if err := op.SwitchContext(r.Context(), ctxName); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"switched":       true,
		"context":        ctxName,
		"currentContext": ctxName,
		"overview":       s.deps.Kubernetes.Overview(r.Context()),
	})
}

func (s *Server) handleK8sWorkloads(w http.ResponseWriter, r *http.Request) {
	if s.deps.Kubernetes == nil {
		writeErr(w, http.StatusServiceUnavailable, "kubernetes service not configured")
		return
	}
	op, ok := s.deps.Kubernetes.(k8sWorkloadLister)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "kubernetes workload listing not supported")
		return
	}

	ns := strings.TrimSpace(r.URL.Query().Get("namespace"))
	wl, err := op.ListWorkloads(r.Context(), ns)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if wl.Deployments == nil {
		wl.Deployments = []k8s.DeploymentInfo{}
	}
	if wl.Services == nil {
		wl.Services = []k8s.ServiceInfo{}
	}
	if wl.Ingresses == nil {
		wl.Ingresses = []k8s.IngressInfo{}
	}
	writeJSON(w, http.StatusOK, wl)
}

func (s *Server) handleK8sDescribe(w http.ResponseWriter, r *http.Request) {
	if s.deps.Kubernetes == nil {
		writeErr(w, http.StatusServiceUnavailable, "kubernetes service not configured")
		return
	}
	op, ok := s.deps.Kubernetes.(k8sResourceDescriber)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "kubernetes describe not supported")
		return
	}

	q := r.URL.Query()
	ctxName := strings.TrimSpace(q.Get("context"))
	kind := strings.TrimSpace(q.Get("kind"))
	ns := strings.TrimSpace(q.Get("namespace"))
	name := strings.TrimSpace(q.Get("name"))
	if kind == "" {
		writeErr(w, http.StatusBadRequest, "kind parameter is required")
		return
	}
	if name == "" {
		writeErr(w, http.StatusBadRequest, "name parameter is required")
		return
	}

	out, err := op.DescribeResource(r.Context(), kind, ns, name)
	if err != nil {
		if isK8sBlockedSecurityErr(err) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"context":   ctxName,
		"kind":      kind,
		"namespace": ns,
		"name":      name,
		"output":    out,
		"describe":  out,
	})
}

func (s *Server) handleK8sYAML(w http.ResponseWriter, r *http.Request) {
	if s.deps.Kubernetes == nil {
		writeErr(w, http.StatusServiceUnavailable, "kubernetes service not configured")
		return
	}
	op, ok := s.deps.Kubernetes.(k8sResourceYAMLReader)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "kubernetes yaml export not supported")
		return
	}

	q := r.URL.Query()
	ctxName := strings.TrimSpace(q.Get("context"))
	kind := strings.TrimSpace(q.Get("kind"))
	ns := strings.TrimSpace(q.Get("namespace"))
	name := strings.TrimSpace(q.Get("name"))
	if kind == "" {
		writeErr(w, http.StatusBadRequest, "kind parameter is required")
		return
	}
	if name == "" {
		writeErr(w, http.StatusBadRequest, "name parameter is required")
		return
	}

	out, err := op.GetResourceYAML(r.Context(), kind, ns, name)
	if err != nil {
		if isK8sBlockedSecurityErr(err) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"context":   ctxName,
		"kind":      kind,
		"namespace": ns,
		"name":      name,
		"yaml":      out,
		"output":    out,
	})
}

func (s *Server) handleK8sRolloutRestart(w http.ResponseWriter, r *http.Request) {
	if s.deps.Kubernetes == nil {
		writeErr(w, http.StatusServiceUnavailable, "kubernetes service not configured")
		return
	}
	op, ok := s.deps.Kubernetes.(k8sRolloutRestarter)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "kubernetes rollout restart not supported")
		return
	}

	var body struct {
		Context   string `json:"context"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	ctxName := strings.TrimSpace(body.Context)
	ns := strings.TrimSpace(body.Namespace)
	name := strings.TrimSpace(body.Name)
	if name == "" {
		writeErr(w, http.StatusBadRequest, "name is required")
		return
	}
	if s.k8sContextMismatch(w, r, ctxName) || s.k8sMutationBlocked(w, ns, "kubectl rollout restart deployment/"+name) {
		return
	}

	out, err := op.RolloutRestartDeployment(r.Context(), ns, name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"context":   ctxName,
		"namespace": ns,
		"name":      name,
		"output":    strings.TrimSpace(out),
	})
}

func (s *Server) handleK8sScaleDeployment(w http.ResponseWriter, r *http.Request) {
	if s.deps.Kubernetes == nil {
		writeErr(w, http.StatusServiceUnavailable, "kubernetes service not configured")
		return
	}
	op, ok := s.deps.Kubernetes.(k8sDeploymentScaler)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "kubernetes scale deployment not supported")
		return
	}

	var body struct {
		Context   string `json:"context"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
		Replicas  *int   `json:"replicas"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	ctxName := strings.TrimSpace(body.Context)
	ns := strings.TrimSpace(body.Namespace)
	name := strings.TrimSpace(body.Name)
	if name == "" {
		writeErr(w, http.StatusBadRequest, "name is required")
		return
	}
	if body.Replicas == nil {
		writeErr(w, http.StatusBadRequest, "replicas is required")
		return
	}
	if s.k8sContextMismatch(w, r, ctxName) || s.k8sMutationBlocked(w, ns, "kubectl scale deployment/"+name) {
		return
	}

	out, err := op.ScaleDeployment(r.Context(), ns, name, *body.Replicas)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"context":   ctxName,
		"namespace": ns,
		"name":      name,
		"replicas":  *body.Replicas,
		"output":    strings.TrimSpace(out),
	})
}

func (s *Server) handleK8sDeletePod(w http.ResponseWriter, r *http.Request) {
	if s.deps.Kubernetes == nil {
		writeErr(w, http.StatusServiceUnavailable, "kubernetes service not configured")
		return
	}
	op, ok := s.deps.Kubernetes.(k8sPodDeleter)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "kubernetes pod deletion not supported")
		return
	}

	var body struct {
		Context   string `json:"context"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
		Pod       string `json:"pod"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	q := r.URL.Query()
	ctxName := strings.TrimSpace(body.Context)
	if ctxName == "" {
		ctxName = strings.TrimSpace(q.Get("context"))
	}
	ns := strings.TrimSpace(body.Namespace)
	if ns == "" {
		ns = strings.TrimSpace(q.Get("namespace"))
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = strings.TrimSpace(body.Pod)
	}
	if name == "" {
		name = strings.TrimSpace(q.Get("name"))
	}
	if name == "" {
		name = strings.TrimSpace(q.Get("pod"))
	}
	if name == "" {
		writeErr(w, http.StatusBadRequest, "name is required")
		return
	}
	if s.k8sContextMismatch(w, r, ctxName) || s.k8sMutationBlocked(w, ns, "kubectl delete pod "+name) {
		return
	}

	out, err := op.DeletePod(r.Context(), ns, name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"deleted":   name,
		"context":   ctxName,
		"namespace": ns,
		"name":      name,
		"output":    strings.TrimSpace(out),
	})
}

func (s *Server) handleK8sSetTransport(w http.ResponseWriter, r *http.Request) {
	if s.deps.Kubernetes == nil {
		writeErr(w, http.StatusServiceUnavailable, "kubernetes service not configured")
		return
	}
	sw, ok := s.deps.Kubernetes.(k8sTransportSwitcher)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "kubernetes SSH transport switching not supported")
		return
	}
	var body struct {
		SSHHostID string `json:"sshHostId"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if err := sw.SetTransportSSH(strings.TrimSpace(body.SSHHostID)); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ov := s.deps.Kubernetes.Overview(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"transport": ov.Transport,
		"sshHostId": ov.SSHHostID,
		"overview":  ov,
	})
}

func (s *Server) handleK8sNodes(w http.ResponseWriter, r *http.Request) {
	if s.deps.Kubernetes == nil {
		writeErr(w, http.StatusServiceUnavailable, "kubernetes service not configured")
		return
	}
	op, ok := s.deps.Kubernetes.(k8sNodeLister)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "kubernetes node listing not supported")
		return
	}
	ctxName := strings.TrimSpace(r.URL.Query().Get("context"))
	nodes, err := op.Nodes(r.Context(), ctxName)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if nodes == nil {
		nodes = []k8s.NodeInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"nodes": nodes,
	})
}

func (s *Server) handleK8sCreateNamespace(w http.ResponseWriter, r *http.Request) {
	if s.deps.Kubernetes == nil {
		writeErr(w, http.StatusServiceUnavailable, "kubernetes service not configured")
		return
	}
	op, ok := s.deps.Kubernetes.(k8sNamespaceCreator)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "kubernetes namespace creation not supported")
		return
	}
	var body struct {
		Name                string            `json:"name"`
		Labels              map[string]string `json:"labels"`
		ProtectedNamespaces []string          `json:"protectedNamespaces"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	name := strings.ToLower(strings.TrimSpace(body.Name))
	if name == "" {
		writeErr(w, http.StatusBadRequest, "namespace name is required")
		return
	}
	var (
		out string
		err error
	)
	if opProt, ok := s.deps.Kubernetes.(k8sNamespaceCreatorWithProtected); ok {
		out, err = opProt.CreateNamespaceWithProtected(r.Context(), name, body.Labels, s.mergedK8sProtectedNamespaces(body.ProtectedNamespaces))
	} else {
		out, err = op.CreateNamespace(r.Context(), name, body.Labels)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	namespaces, _ := s.deps.Kubernetes.Namespaces(r.Context(), "")
	if namespaces == nil {
		namespaces = []string{}
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"created":    true,
		"name":       name,
		"output":     out,
		"namespaces": namespaces,
	})
}

func (s *Server) handleK8sExec(w http.ResponseWriter, r *http.Request) {
	if s.deps.Kubernetes == nil {
		writeErr(w, http.StatusServiceUnavailable, "kubernetes service not configured")
		return
	}
	var body struct {
		Command             string   `json:"command"`
		Namespace           string   `json:"namespace"`
		SSHHostID           string   `json:"sshHostId"`
		ProtectedNamespaces []string `json:"protectedNamespaces"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	kubectlCmd := strings.TrimSpace(body.Command)
	if !strings.HasPrefix(strings.ToLower(kubectlCmd), "kubectl ") {
		kubectlCmd = "kubectl " + kubectlCmd
	}
	if s.k8sSSHPolicyBlocked(w, body.SSHHostID, kubectlCmd) {
		return
	}
	target := s.k8sForSSHHost(body.SSHHostID)
	var (
		res k8s.KubectlExecResult
		err error
	)
	if opProt, ok := target.(k8sCommandRunnerWithProtected); ok {
		res, err = opProt.RunCommandWithProtected(r.Context(), body.Command, body.Namespace, s.mergedK8sProtectedNamespaces(body.ProtectedNamespaces))
	} else if op, ok := target.(k8sCommandRunner); ok {
		res, err = op.RunCommand(r.Context(), body.Command, body.Namespace)
	} else {
		writeErr(w, http.StatusNotImplemented, "kubernetes command execution not supported")
		return
	}
	if err != nil {
		if isK8sBlockedSecurityErr(err) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleK8sDebugPod(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Context     string `json:"context"`
		Namespace   string `json:"namespace"`
		Pod         string `json:"pod"`
		WorkspaceID string `json:"workspaceId"`
		LayerID     string `json:"layerId"`
		Tail        int    `json:"tail"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	pod := strings.TrimSpace(body.Pod)
	wsID := strings.TrimSpace(body.WorkspaceID)
	if pod == "" {
		writeErr(w, http.StatusBadRequest, "pod is required")
		return
	}
	if wsID == "" {
		writeErr(w, http.StatusBadRequest, "workspaceId is required")
		return
	}

	ws, ok := s.deps.Store.GetWorkspace(wsID)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	scopedWS := ws
	prov := ws.DefaultProvider
	agentName := "k8s-debug"
	targetLabel := ws.Name

	if layerID := strings.TrimSpace(body.LayerID); layerID != "" {
		layer, found := findLayer(ws, layerID)
		if !found {
			writeErr(w, http.StatusNotFound, "layer not found")
			return
		}
		scopedWS.Path = resolveWorkspaceLayerPath(ws.Path, layer.Path)
		if strings.TrimSpace(layer.Provider) != "" {
			prov = layer.Provider
		}
		agentName = "k8s-debug:" + layer.ID
		targetLabel = fmt.Sprintf("%s / %s", ws.Name, layer.Name)
	}

	ctxName := strings.TrimSpace(body.Context)
	ns := strings.TrimSpace(body.Namespace)
	tail := body.Tail
	if tail <= 0 {
		tail = 150
	}

	// Best-effort diagnostics fetch so debugging can proceed even if one kubectl call fails.
	logs, logErr := s.deps.Kubernetes.PodLogs(r.Context(), ctxName, ns, pod, tail)
	if logErr != nil {
		logs = fmt.Sprintf("(Logs nicht abrufbar: %s)", logErr.Error())
	} else if strings.TrimSpace(logs) == "" {
		logs = "(keine Log-Ausgabe vorhanden)"
	}

	events, evErr := s.deps.Kubernetes.PodEvents(r.Context(), ctxName, ns, pod)
	if evErr != nil {
		events = fmt.Sprintf("(Events nicht abrufbar: %s)", evErr.Error())
	} else if strings.TrimSpace(events) == "" {
		events = "(keine Events vorhanden)"
	}

	logsExcerpt := trimTailUTF8(strings.TrimSpace(logs), maxPromptLogsBytes)
	eventsExcerpt := trimTailUTF8(strings.TrimSpace(events), maxPromptEventsBytes)

	prompt := fmt.Sprintf(`Kubernetes Pod-Fehleranalyse & Debugging

Pod-Metadaten:
- Cluster-Kontext: %s
- Namespace: %s
- Pod: %s
- Ziel-Repository: %s (%s)

Kubernetes-Events:
`+"```"+`
%s
`+"```"+`

Aktuelle Pod-Logs (letzte %d Zeilen):
`+"```"+`
%s
`+"```"+`

Aufgabe:
1. Analysiere die Root-Cause anhand der Pod-Events und Logs (CrashLoopBackOff, OOM, Konfigurations-/Env-Fehler, Exception/Stacktrace, Readiness/Liveness-Probe etc.).
2. Lokalisiere die betroffenen Stellen im Codebase-Repository.
3. Entwickle und implementiere einen sauberen Fix (oder dokumentiere notwendige Cluster-/Konfigurationsänderungen, falls kein Code-Problem vorliegt).
4. Führe relevante lokale Tests bzw. Build-Checks zur Verifizierung aus und fasse Ursache + Lösung knapp zusammen.`,
		fallbackDash(ctxName),
		fallbackDash(ns),
		pod,
		targetLabel,
		scopedWS.Path,
		eventsExcerpt,
		tail,
		logsExcerpt,
	)

	job, err := s.deps.Runner.Enqueue(scopedWS, prov, "k8s_debug", prompt, agentName)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":     job,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}

func (s *Server) handleListGitHubIssues(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}

	repoPath := ws.Path
	if layerID := strings.TrimSpace(r.URL.Query().Get("layerId")); layerID != "" {
		if layer, found := findLayer(ws, layerID); found {
			repoPath = resolveWorkspaceLayerPath(ws.Path, layer.Path)
		}
	}

	// Prefer unified Forge auto-detection (supports PAT-only GitHub, GitHub Enterprise, and GitLab repos)
	// before falling back to the legacy `gh` CLI.
	if s.deps.Forge != nil {
		if client, detected, err := s.deps.Forge.ResolveClient(r.Context(), repoPath, "", ""); err == nil && strings.TrimSpace(detected.FullPath) != "" {
			forgeIssues, fErr := client.ListIssues(r.Context(), detected.FullPath, "open", limit)
			if fErr == nil {
				issues := make([]gitops.GitHubIssue, 0, len(forgeIssues))
				for _, it := range forgeIssues {
					labels := it.Labels
					if labels == nil {
						labels = []string{}
					}
					issues = append(issues, gitops.GitHubIssue{
						Number:    it.Number,
						Title:     it.Title,
						State:     it.State,
						URL:       it.URL,
						Author:    it.Author,
						Labels:    labels,
						UpdatedAt: it.UpdatedAt,
					})
				}
				writeJSON(w, http.StatusOK, map[string]any{
					"issues":   issues,
					"provider": detected.Provider,
				})
				return
			}
			if detected.Provider == gitforge.ProviderGitLab {
				writeJSON(w, http.StatusOK, map[string]any{
					"issues":   []gitops.GitHubIssue{},
					"error":    fErr.Error(),
					"provider": detected.Provider,
				})
				return
			}
		}
	}

	issues, err := gitops.ListGitHubIssues(r.Context(), repoPath, limit)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"issues": []gitops.GitHubIssue{},
			"error":  err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"issues": issues,
	})
}

func (s *Server) handleListGitHubRuns(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	limit := 15
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}

	repoPath := ws.Path
	if layerID := strings.TrimSpace(r.URL.Query().Get("layerId")); layerID != "" {
		if layer, found := findLayer(ws, layerID); found {
			repoPath = resolveWorkspaceLayerPath(ws.Path, layer.Path)
		}
	}

	// Prefer unified Forge auto-detection (supports PAT-only GitHub, GitHub Enterprise, and GitLab repos)
	// before falling back to the legacy `gh` CLI.
	if s.deps.Forge != nil {
		if client, detected, err := s.deps.Forge.ResolveClient(r.Context(), repoPath, "", ""); err == nil && strings.TrimSpace(detected.FullPath) != "" {
			pipelines, fErr := client.ListPipelines(r.Context(), detected.FullPath, limit)
			if fErr == nil {
				runs := make([]gitops.GitHubRun, 0, len(pipelines))
				for _, p := range pipelines {
					dbID, _ := strconv.ParseInt(strings.TrimSpace(p.ID), 10, 64)
					displayTitle := strings.TrimSpace(p.Name)
					if displayTitle == "" {
						displayTitle = strings.TrimSpace(p.Ref)
					}
					runs = append(runs, gitops.GitHubRun{
						DatabaseID:   dbID,
						DisplayTitle: displayTitle,
						WorkflowName: p.Name,
						Status:       p.Status,
						Conclusion:   p.Conclusion,
						HeadBranch:   p.Ref,
						URL:          p.URL,
						CreatedAt:    p.CreatedAt,
					})
				}
				writeJSON(w, http.StatusOK, map[string]any{
					"runs":     runs,
					"provider": detected.Provider,
				})
				return
			}
			if detected.Provider == gitforge.ProviderGitLab {
				writeJSON(w, http.StatusOK, map[string]any{
					"runs":     []gitops.GitHubRun{},
					"error":    fErr.Error(),
					"provider": detected.Provider,
				})
				return
			}
		}
	}

	runs, err := gitops.ListGitHubRuns(r.Context(), repoPath, limit)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"runs":  []gitops.GitHubRun{},
			"error": err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"runs": runs,
	})
}

func (s *Server) handleDebugGitHubRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := strings.TrimSpace(r.PathValue("runId"))
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if runID == "" {
		writeErr(w, http.StatusBadRequest, "runId is required")
		return
	}

	var body struct {
		LayerID     string `json:"layerId"`
		UsePipeline bool   `json:"usePipeline"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	logRepoPath := ws.Path
	layerID := strings.TrimSpace(body.LayerID)
	if layerID != "" {
		if layer, found := findLayer(ws, layerID); found {
			logRepoPath = resolveWorkspaceLayerPath(ws.Path, layer.Path)
		}
	}

	failedLog, logErr := gitops.FailedRunLog(r.Context(), logRepoPath, runID)
	if logErr != nil {
		// Fallback to workspace root if a layer path failed to locate the GitHub run.
		if logRepoPath != ws.Path {
			if rootLog, rootErr := gitops.FailedRunLog(r.Context(), ws.Path, runID); rootErr == nil {
				failedLog = rootLog
				logErr = nil
			}
		}
	}
	if logErr != nil {
		if strings.TrimSpace(failedLog) == "" {
			failedLog = fmt.Sprintf("(Fehler-Log konnte nicht direkt abgerufen werden: %s)", logErr.Error())
		}
	} else if strings.TrimSpace(failedLog) == "" {
		failedLog = "(Keine fehlgeschlagenen Step-Logs für diesen Run vorhanden.)"
	}

	prompt := fmt.Sprintf(`GitHub Actions CI-Fehler analysieren & beheben

Metadaten:
- Workspace: %s
- GitHub Actions Run-ID: %s

Fehlgeschlagenes CI-Log:
`+"```"+`
%s
`+"```"+`

Aufgabe:
1. Analysiere die genaue Ursache des fehlgeschlagenen CI-Runs (Build-, Lint-, Typ- oder Testfehler).
2. Behebe das Problem sauber im Code bzw. in der Workflow-Konfiguration.
3. Führe die betroffenen Build-/Test-/Lint-Schritte lokal aus, um den Fix zu verifizieren.
4. Fasse Ursache, geänderte Dateien und Testergebnis kurz zusammen.`,
		ws.Name,
		runID,
		failedLog,
	)

	if body.UsePipeline && len(ws.Layers) > 0 && s.deps.Pipeline != nil {
		startLayer := layerID
		if startLayer == "" {
			startLayer = ws.Layers[0].ID
		}
		run, err := s.pipelineStarter(r)(ws, pipeline.StartRequest{
			StartLayer: startLayer,
			Ticket:     prompt,
			AutoRetry:  true,
		})
		if err != nil {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"run": run,
		})
		return
	}

	scopedWS := ws
	prov := ws.DefaultProvider
	agentName := "ci-fix"
	if layerID != "" {
		layer, found := findLayer(ws, layerID)
		if !found {
			writeErr(w, http.StatusNotFound, "layer not found")
			return
		}
		scopedWS.Path = resolveWorkspaceLayerPath(ws.Path, layer.Path)
		if strings.TrimSpace(layer.Provider) != "" {
			prov = layer.Provider
		}
		agentName = "ci-fix:" + layer.ID
	}

	job, err := s.deps.Runner.Enqueue(scopedWS, prov, "ci_debug", prompt, agentName)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":     job,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}

func fallbackDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "—"
	}
	return v
}

func trimTailUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	start := len(s) - maxBytes
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return "... [gekürzt]\n" + s[start:]
}
