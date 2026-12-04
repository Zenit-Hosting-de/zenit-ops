package k8s

import (
	"context"
	"strings"
	"testing"
)

type fakeSSHRunner struct {
	lastHost string
	lastCmd  string
	handler  func(hostID, command string) (string, error)
}

func (f *fakeSSHRunner) RunRemoteCommand(_ context.Context, hostID, command string) (string, string, error) {
	f.lastHost = hostID
	f.lastCmd = command
	if f.handler != nil {
		out, err := f.handler(hostID, command)
		return out, "", err
	}
	return "", "", nil
}

func TestSSHTransportNodesAndCreateNamespace(t *testing.T) {
	runner := &fakeSSHRunner{
		handler: func(hostID, command string) (string, error) {
			switch {
			case strings.Contains(command, "'get' 'nodes' '-o' 'json'"):
				return `{"items":[{"metadata":{"name":"k8s-prod-master-1","labels":{"node-role.kubernetes.io/control-plane":""},"creationTimestamp":"2026-01-01T00:00:00Z"},"status":{"conditions":[{"type":"Ready","status":"True"}],"addresses":[{"type":"InternalIP","address":"10.1.0.5"}],"nodeInfo":{"kubeletVersion":"v1.36.7","osImage":"Ubuntu 26.04.1 LTS","kernelVersion":"7.0.0","containerRuntimeVersion":"containerd://2.2.2"}}}]}`, nil
			case strings.Contains(command, "'create' 'namespace' 'sandbox'"):
				return "namespace/sandbox created\n", nil
			case strings.Contains(command, "'label' 'namespace' 'sandbox'"):
				return "namespace/sandbox labeled\n", nil
			default:
				return "ok\n", nil
			}
		},
	}

	svc := NewService()
	svc.SetSSHRunner(runner, func(hostID string) (string, bool) {
		if hostID == "ssh-k8s-node-1" {
			return "k8s-prod-master-1", true
		}
		return "", false
	})

	if err := svc.SetTransportSSH("unknown-host"); err == nil {
		t.Fatal("expected error for unknown SSH host")
	}
	if err := svc.SetTransportSSH("ssh-k8s-node-1"); err != nil {
		t.Fatalf("SetTransportSSH failed: %v", err)
	}

	mode, hostID, hostName := svc.Transport()
	if mode != "ssh" || hostID != "ssh-k8s-node-1" || hostName != "k8s-prod-master-1" {
		t.Fatalf("unexpected transport: %s %s %s", mode, hostID, hostName)
	}

	nodes, err := svc.Nodes(context.Background(), "")
	if err != nil {
		t.Fatalf("Nodes failed: %v", err)
	}
	if len(nodes) != 1 || nodes[0].Name != "k8s-prod-master-1" || nodes[0].Status != "Ready" || nodes[0].InternalIP != "10.1.0.5" {
		t.Fatalf("unexpected nodes: %+v", nodes)
	}

	out, err := svc.CreateNamespace(context.Background(), "sandbox", map[string]string{"purpose": "testing"})
	if err != nil {
		t.Fatalf("CreateNamespace failed: %v", err)
	}
	if !strings.Contains(out, "sandbox") {
		t.Fatalf("expected namespace output, got %q", out)
	}

	// Verify WithSSHHost does not mutate global local transport
	if err := svc.SetTransportSSH(""); err != nil {
		t.Fatalf("reset to local failed: %v", err)
	}
	scoped := svc.WithSSHHost("ssh-k8s-node-1")
	if m, _, _ := svc.Transport(); m != "local" {
		t.Fatalf("expected global transport local, got %s", m)
	}
	if m, id, _ := scoped.Transport(); m != "ssh" || id != "ssh-k8s-node-1" {
		t.Fatalf("expected scoped transport ssh, got %s %s", m, id)
	}
}

func TestRunCommandGuardrails(t *testing.T) {
	runner := &fakeSSHRunner{
		handler: func(hostID, command string) (string, error) {
			return "pod/test-nginx created\n", nil
		},
	}
	svc := NewService()
	svc.SetSSHRunner(runner, func(hostID string) (string, bool) { return "k8s-prod-master-1", true })
	_ = svc.SetTransportSSH("ssh-k8s-node-1")

	// Allowed in sandbox
	res, err := svc.RunCommand(context.Background(), "kubectl get pods -n sandbox", "sandbox")
	if err != nil || !res.OK {
		t.Fatalf("expected allowed command to succeed, err=%v res=%+v", err, res)
	}
	if runner.lastHost != "ssh-k8s-node-1" || !strings.Contains(runner.lastCmd, "kubectl 'get' 'pods' '-n' 'sandbox'") {
		t.Fatalf("unexpected ssh command: host=%s cmd=%s", runner.lastHost, runner.lastCmd)
	}

	// Blocked: secrets
	if _, err := svc.RunCommand(context.Background(), "get secrets -n sandbox", "sandbox"); err == nil {
		t.Fatal("expected secrets access to be blocked")
	}

	// Blocked: mutating default protected system namespace "default"
	if _, err := svc.RunCommand(context.Background(), "delete pod api-123 -n default", "sandbox"); err == nil {
		t.Fatal("expected delete in default protected namespace 'default' to be blocked")
	}

	// Allowed by default: non-system namespace "prod" unless explicitly configured
	if _, err := svc.RunCommand(context.Background(), "delete pod api-123 -n prod", "sandbox"); err != nil {
		t.Fatalf("expected non-system namespace 'prod' to be allowed when not configured as protected, got err=%v", err)
	}

	// Blocked: mutating user-configured protected namespace "prod"
	if _, err := svc.RunCommandWithProtected(context.Background(), "delete pod api-123 -n prod", "sandbox", []string{"prod"}); err == nil {
		t.Fatal("expected delete in configured protected namespace 'prod' to be blocked")
	}

	// Blocked: deleting protected system namespace
	if _, err := svc.RunCommand(context.Background(), "delete namespace kube-system", "sandbox"); err == nil {
		t.Fatal("expected deleting kube-system to be blocked")
	}
}
