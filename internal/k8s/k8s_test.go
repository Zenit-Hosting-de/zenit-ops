package k8s

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestKubeconfigReadOnlyDiscovery(t *testing.T) {
	kubePath := filepath.Join(t.TempDir(), "config")
	sample := `apiVersion: v1
kind: Config
current-context: prod-eu
clusters:
  - name: zenit-prod
    cluster:
      server: https://k8s.zenit-hosting.de:6443
contexts:
  - name: prod-eu
    context:
      cluster: zenit-prod
      user: ops-readonly
      namespace: hosting
`
	if err := os.WriteFile(kubePath, []byte(sample), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := NewServiceWithConfig(kubePath)
	ov := svc.Overview(context.Background())
	if !ov.KubeconfigFound {
		t.Fatal("expected kubeconfig to be found")
	}
	if ov.CurrentContext != "prod-eu" || len(ov.Contexts) != 1 {
		t.Fatalf("unexpected overview: %+v", ov)
	}
	if ov.Contexts[0].Server != "https://k8s.zenit-hosting.de:6443" || !ov.Contexts[0].Current {
		t.Fatalf("unexpected context entry: %+v", ov.Contexts[0])
	}
}
