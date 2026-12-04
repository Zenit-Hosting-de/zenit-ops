package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/k8s"
)

const k8sToolCategory = "Kubernetes"

func k8sTools() []toolDefinition {
	return []toolDefinition{
		{
			Info: ToolInfo{
				Name:        "zenit_k8s_nodes",
				Category:    k8sToolCategory,
				Description: "Listet alle Kubernetes Cluster-Nodes (Status, Rollen, Version, Internal-IP, OS & Runtime) – lokal oder über einen konfigurierten SSH-Host (sshHostId).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"sshHostId": map[string]any{
						"type":        "string",
						"description": "Optionale SSH-Host-ID (z. B. ssh-cluster-1), um kubectl remote über SSH auszuführen.",
					},
					"context": map[string]any{
						"type":        "string",
						"description": "Optionaler kubeconfig-Kontext.",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_k8s_exec",
				Category:    k8sToolCategory,
				Description: "Führt einen abgesicherten kubectl-Befehl lokal oder über SSH (sshHostId) aus. Secrets sowie mutierende Befehle auf geschützten System-/Konfigurations-Namespaces (z. B. kube-system, default) sind blockiert; nicht-geschützte Namespaces (z. B. sandbox) sind frei testbar.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"command": map[string]any{
						"type":        "string",
						"description": "kubectl-Befehl (mit oder ohne führendes 'kubectl', z. B. 'get pods -n sandbox -o wide').",
					},
					"namespace": map[string]any{
						"type":        "string",
						"description": "Optionaler Namespace für Guardrail-Prüfungen (z. B. sandbox oder test-ns).",
					},
					"sshHostId": map[string]any{
						"type":        "string",
						"description": "Optionale SSH-Host-ID (z. B. ssh-cluster-1) für Remote-Ausführung über SSH.",
					},
					"protectedNamespaces": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optionale zusätzliche geschützte Namespaces für diesen Aufruf.",
					},
				},
				"required": []string{"command"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_k8s_create_namespace",
				Category:    k8sToolCategory,
				Description: "Erstellt (idempotent) einen Kubernetes Test-Namespace inkl. Labels (app.kubernetes.io/managed-by=zenit-ops) – lokal oder über SSH (sshHostId).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{
						"type":        "string",
						"description": "DNS-1123 Namespace-Name (z. B. sandbox).",
					},
					"sshHostId": map[string]any{
						"type":        "string",
						"description": "Optionale SSH-Host-ID (z. B. ssh-cluster-1) für Remote-Ausführung über SSH.",
					},
					"labels": map[string]any{
						"type":                 "object",
						"additionalProperties": map[string]any{"type": "string"},
						"description":          "Optionale zusätzliche Labels (z. B. {\"purpose\": \"testing\"}).",
					},
					"protectedNamespaces": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optionale zusätzliche geschützte Namespaces für diesen Aufruf.",
					},
				},
				"required": []string{"name"},
			},
		},
	}
}

func (s *Server) buildK8sService(sshHostID string) (*k8s.Service, error) {
	svc := k8s.NewService()
	hostID := strings.TrimSpace(sshHostID)
	if hostID == "" {
		return svc, nil
	}
	sshStore, err := s.ensureSSHStore()
	if err != nil {
		return nil, fmt.Errorf("SSH-Store nicht verfügbar: %w", err)
	}
	svc.SetSSHRunner(sshStore, func(id string) (string, bool) {
		h, ok := sshStore.Get(id)
		if !ok {
			return "", false
		}
		return h.Name, true
	})
	if err := svc.SetTransportSSH(hostID); err != nil {
		return nil, err
	}
	return svc, nil
}

func (s *Server) callK8sTool(ctx context.Context, name string, rawArgs json.RawMessage) (callToolResult, bool) {
	switch name {
	case "zenit_k8s_nodes":
		return s.toolK8sNodes(ctx, rawArgs), true
	case "zenit_k8s_exec":
		return s.toolK8sExec(ctx, rawArgs), true
	case "zenit_k8s_create_namespace":
		return s.toolK8sCreateNamespace(ctx, rawArgs), true
	default:
		return callToolResult{}, false
	}
}

func (s *Server) toolK8sNodes(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		SSHHostID string `json:"sshHostId"`
		Context   string `json:"context"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_k8s_nodes: %v", err))
	}
	svc, err := s.buildK8sService(args.SSHHostID)
	if err != nil {
		return toolError(err.Error())
	}
	nodes, err := svc.Nodes(ctx, args.Context)
	if err != nil {
		return toolError(err.Error())
	}
	if len(nodes) == 0 {
		return toolSuccess("Keine Kubernetes-Nodes gefunden.")
	}
	var sb strings.Builder
	mode, _, hostName := svc.Transport()
	if mode == "ssh" {
		fmt.Fprintf(&sb, "Kubernetes Nodes über SSH (%s) — %d Nodes:\n", hostName, len(nodes))
	} else {
		fmt.Fprintf(&sb, "Kubernetes Nodes (lokal) — %d Nodes:\n", len(nodes))
	}
	for _, n := range nodes {
		fmt.Fprintf(&sb, "- %s [%s] Rollen: %s | Version: %s | IP: %s | OS: %s\n",
			n.Name, n.Status, strings.Join(n.Roles, ","), n.Version, n.InternalIP, n.OSImage)
	}
	return toolSuccess(strings.TrimSpace(sb.String()))
}

func (s *Server) loadConfiguredProtectedNamespaces(extra []string) []string {
	var out []string
	if strings.TrimSpace(s.dataDir) != "" {
		if _, err := os.Stat(filepath.Join(s.dataDir, "config.json")); err == nil {
			if st, err := config.NewStore(s.dataDir); err == nil {
				out = append(out, st.GetK8sProtectedNamespaces()...)
			}
		}
	}
	out = append(out, extra...)
	return out
}

func (s *Server) toolK8sExec(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Command             string   `json:"command"`
		Namespace           string   `json:"namespace"`
		SSHHostID           string   `json:"sshHostId"`
		ProtectedNamespaces []string `json:"protectedNamespaces"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_k8s_exec: %v", err))
	}
	if strings.TrimSpace(args.Command) == "" {
		return toolError("Parameter 'command' ist erforderlich.")
	}
	ns := strings.TrimSpace(args.Namespace)
	svc, err := s.buildK8sService(args.SSHHostID)
	if err != nil {
		return toolError(err.Error())
	}
	protectedNS := s.loadConfiguredProtectedNamespaces(args.ProtectedNamespaces)
	res, err := svc.RunCommandWithProtected(ctx, args.Command, ns, protectedNS)
	if err != nil {
		return toolError(err.Error())
	}
	out := strings.TrimSpace(res.Output)
	if out == "" {
		out = "(keine Ausgabe)"
	}
	return toolSuccess(fmt.Sprintf("kubectl %s [%s | %d ms]:\n%s", strings.Join(res.Args, " "), res.Transport, res.DurationMs, out))
}

func (s *Server) toolK8sCreateNamespace(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Name                string            `json:"name"`
		SSHHostID           string            `json:"sshHostId"`
		Labels              map[string]string `json:"labels"`
		ProtectedNamespaces []string          `json:"protectedNamespaces"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_k8s_create_namespace: %v", err))
	}
	if strings.TrimSpace(args.Name) == "" {
		return toolError("Parameter 'name' ist erforderlich.")
	}
	svc, err := s.buildK8sService(args.SSHHostID)
	if err != nil {
		return toolError(err.Error())
	}
	protectedNS := s.loadConfiguredProtectedNamespaces(args.ProtectedNamespaces)
	out, err := svc.CreateNamespaceWithProtected(ctx, args.Name, args.Labels, protectedNS)
	if err != nil {
		return toolError(err.Error())
	}
	return toolSuccess(out)
}
