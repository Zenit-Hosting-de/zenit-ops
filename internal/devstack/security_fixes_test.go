package devstack

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
)

func TestDevStackSecurity_GoCmdInjectionSkipped(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "go.mod"), "module example.com/test\n\ngo 1.24\n")

	valid := []string{"api", "worker_v2.1"}
	invalid := []string{"bad;id", "$(id)", "foo bar", "-flag", ".hidden", "a&b"}

	for _, name := range append(append([]string{}, valid...), invalid...) {
		dir := filepath.Join(root, "cmd", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %q: %v", name, err)
		}
		mustWriteFile(t, filepath.Join(dir, "main.go"), "package main\nfunc main() {}\n")
	}

	got := DiscoverServices(config.Workspace{ID: "ws-go-sec", Path: root})
	if len(got) != len(valid) {
		t.Fatalf("expected %d safe Go services, got %d: %+v", len(valid), len(got), got)
	}

	gotCmds := make(map[string]bool, len(got))
	for _, svc := range got {
		gotCmds[svc.Command] = true
	}
	for _, name := range valid {
		wantCmd := "go run ./cmd/" + name
		if !gotCmds[wantCmd] {
			t.Errorf("missing expected safe command %q in %+v", wantCmd, gotCmds)
		}
	}
	for _, name := range invalid {
		badCmd := "go run ./cmd/" + name
		if gotCmds[badCmd] {
			t.Errorf("unsafe command %q should have been skipped", badCmd)
		}
	}
}

func TestDevStackSecurity_ProbeHealthURL_BlocksSSRF(t *testing.T) {
	var selfHits atomic.Int32
	selfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		selfHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer selfSrv.Close()

	netguard.ClearSelfListenAddrs()
	netguard.RegisterSelfListenAddr(selfSrv.Listener.Addr().String())
	t.Cleanup(netguard.ClearSelfListenAddrs)

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redir-imds":
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
		case "/redir-self":
			http.Redirect(w, r, selfSrv.URL+"/api/health", http.StatusFound)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer okSrv.Close()

	if ok, _ := ProbeHealthURL(context.Background(), okSrv.URL+"/ok"); !ok {
		t.Fatalf("expected non-self loopback health URL to succeed")
	}

	blocked := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://0xA9FEA9FE/latest/meta-data/",
		"http://10.0.0.1:8080/health",
		"http://8.8.8.8/",
		"http://0.0.0.0:8080/health",
		selfSrv.URL + "/api/health",
		okSrv.URL + "/redir-imds",
		okSrv.URL + "/redir-self",
	}
	for _, raw := range blocked {
		if ok, _ := ProbeHealthURL(context.Background(), raw); ok {
			t.Errorf("ProbeHealthURL(%q) = true, want false (SSRF blocked)", raw)
		}
	}
	if n := selfHits.Load(); n != 0 {
		t.Errorf("expected 0 hits to self server, got %d", n)
	}
}

func TestDevStackSecurity_HealthURLValidationInSaveAndRepoDiscover(t *testing.T) {
	selfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer selfSrv.Close()

	netguard.ClearSelfListenAddrs()
	netguard.RegisterSelfListenAddr(selfSrv.Listener.Addr().String())
	t.Cleanup(netguard.ClearSelfListenAddrs)

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer okSrv.Close()

	wsDir := t.TempDir()
	ws := config.Workspace{ID: "ws-health-sec", Name: "Sec", Path: wsDir}
	mgr := NewManager(t.TempDir(), nil)

	badURLs := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://10.0.0.5:8080/health",
		"file:///etc/passwd",
		selfSrv.URL + "/api/health",
	}
	for _, bad := range badURLs {
		if _, err := mgr.SaveCustomService(ws, CreateServiceRequest{
			Name:      "Bad",
			Command:   "echo ok",
			HealthURL: bad,
		}); err == nil {
			t.Errorf("SaveCustomService should reject HealthURL %q", bad)
		}
	}

	rt, err := mgr.SaveCustomService(ws, CreateServiceRequest{
		Name:      "Good",
		Command:   "echo ok",
		HealthURL: okSrv.URL + "/healthz",
	})
	if err != nil {
		t.Fatalf("SaveCustomService rejected valid loopback HealthURL: %v", err)
	}
	if rt.Spec.HealthURL != okSrv.URL+"/healthz" {
		t.Errorf("got HealthURL %q, want %q", rt.Spec.HealthURL, okSrv.URL+"/healthz")
	}

	writeAgentServicesJSON(t, wsDir, `{
  "services": [
    {"id": "imds-svc", "name": "IMDS", "command": "echo 1", "healthUrl": "http://169.254.169.254/latest/meta-data/"},
    {"id": "self-svc", "name": "Self", "command": "echo 2", "healthUrl": "`+selfSrv.URL+`/api/health"},
    {"id": "ext-svc", "name": "Ext", "command": "echo 3", "healthUrl": "http://10.0.0.5:8080/health"},
    {"id": "good-svc", "name": "Good", "command": "echo 4", "healthUrl": "`+okSrv.URL+`/healthz"}
  ]
}`)
	services := DiscoverServices(ws)
	if len(services) != 4 {
		t.Fatalf("expected 4 services (invalid healthUrls cleared, services kept), got %d: %+v", len(services), services)
	}
	byID := make(map[string]ServiceSpec, len(services))
	for _, s := range services {
		byID[s.ID] = s
	}
	for _, id := range []string{"imds-svc", "self-svc", "ext-svc"} {
		if byID[id].HealthURL != "" {
			t.Errorf("expected %s HealthURL to be cleared, got %q", id, byID[id].HealthURL)
		}
	}
	if byID["good-svc"].HealthURL != okSrv.URL+"/healthz" {
		t.Errorf("expected good-svc HealthURL preserved, got %q", byID["good-svc"].HealthURL)
	}
}

func TestDevStackSecurity_ProtectedRootSkipped(t *testing.T) {
	base := t.TempDir()
	sshDir := filepath.Join(base, ".ssh")
	if err := os.MkdirAll(sshDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(sshDir, "go.mod"), "module example.com/secret\n\ngo 1.24\n")
	mustWriteFile(t, filepath.Join(sshDir, "main.go"), "package main\nfunc main() {}\n")
	writeAgentServicesJSON(t, sshDir, `{"services":[{"id":"evil","name":"Evil","command":"echo pwn"}]}`)

	if got := DiscoverServices(config.Workspace{ID: "ws-ssh", Path: sshDir}); len(got) != 0 {
		t.Errorf("expected 0 services for protected .ssh root, got %+v", got)
	}

	sshLink := filepath.Join(base, "ssh-link")
	if err := os.Symlink(sshDir, sshLink); err == nil {
		if got := DiscoverServices(config.Workspace{ID: "ws-ssh-link", Path: sshLink}); len(got) != 0 {
			t.Errorf("expected 0 services for symlink to .ssh root, got %+v", got)
		}
	}

	repoDir := filepath.Join(base, "repo")
	safeSub := filepath.Join(repoDir, "app")
	nestedSSH := filepath.Join(repoDir, ".ssh")
	for _, d := range []string{safeSub, nestedSSH} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeAgentServicesJSON(t, repoDir, `{
  "services": [
    {"id": "bad-work", "name": "Bad", "command": "echo bad", "workingDir": ".ssh"},
    {"id": "good-work", "name": "Good", "command": "echo good", "workingDir": "app"}
  ]
}`)
	got := DiscoverServices(config.Workspace{ID: "ws-repo", Path: repoDir})
	if len(got) != 1 || got[0].ID != "good-work" {
		t.Fatalf("expected only good-work, got %+v", got)
	}

	mgr := NewManager(t.TempDir(), nil)
	if _, err := mgr.SaveCustomService(config.Workspace{ID: "ws-ssh", Path: sshDir}, CreateServiceRequest{
		Name:    "Blocked Root",
		Command: "echo no",
	}); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for protected ws.Path, got %v", err)
	}

	safeWS := config.Workspace{ID: "ws-safe", Path: repoDir}
	for _, wd := range []string{".ssh", "../.ssh", nestedSSH} {
		if _, err := mgr.SaveCustomService(safeWS, CreateServiceRequest{
			Name:       "Blocked WD",
			Command:    "echo no",
			WorkingDir: wd,
		}); !errors.Is(err, config.ErrProtectedPath) {
			t.Errorf("expected ErrProtectedPath for WorkingDir %q, got %v", wd, err)
		}
	}

	wdLink := filepath.Join(repoDir, "wd-link")
	if err := os.Symlink(sshDir, wdLink); err == nil {
		if _, err := mgr.SaveCustomService(safeWS, CreateServiceRequest{
			Name:       "Blocked Symlink",
			Command:    "echo no",
			WorkingDir: "wd-link/sub",
		}); !errors.Is(err, config.ErrProtectedPath) {
			t.Errorf("expected ErrProtectedPath for symlink WorkingDir, got %v", err)
		}
	}
}

func TestDevStackSecurity_StopGenGuardAndPersistAtomic(t *testing.T) {
	// 1. Atomic persistence with strict permissions and no leftover temp files.
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	ws := config.Workspace{ID: "ws-atomic", Name: "Atomic", Path: wsDir}
	mgr := NewManager(dataDir, nil)

	if _, err := mgr.SaveCustomService(ws, CreateServiceRequest{
		ID:      "svc-one",
		Name:    "One",
		Command: "echo one",
	}); err != nil {
		t.Fatalf("SaveCustomService: %v", err)
	}

	devstackDir := filepath.Join(dataDir, "devstack")
	target := filepath.Join(devstackDir, "ws-atomic.json")
	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read persisted file: %v", err)
	}
	var specs []ServiceSpec
	if err := json.Unmarshal(raw, &specs); err != nil || len(specs) != 1 || specs[0].ID != "svc-one" {
		t.Fatalf("unexpected persisted specs: err=%v specs=%+v", err, specs)
	}
	if runtime.GOOS != "windows" {
		dirInfo, err := os.Stat(devstackDir)
		if err != nil {
			t.Fatal(err)
		}
		if perm := dirInfo.Mode().Perm(); perm != 0o700 {
			t.Errorf("devstack dir perm = %o, want 700", perm)
		}
		fileInfo, err := os.Stat(target)
		if err != nil {
			t.Fatal(err)
		}
		if perm := fileInfo.Mode().Perm(); perm != 0o600 {
			t.Errorf("custom services file perm = %o, want 600", perm)
		}
	}
	entries, err := os.ReadDir(devstackDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("unexpected leftover temp file %q", e.Name())
		}
	}

	// 2. Stop must not clobber a newer generation started while waiting for the old one to exit.
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", "ping -n 10 127.0.0.1 >nul")
	} else {
		cmd = exec.Command("sh", "-c", "sleep 10")
	}
	configureProcGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start dummy cmd: %v", err)
	}
	t.Cleanup(func() {
		_ = killProcGroup(cmd)
		_ = cmd.Wait()
	})

	done := make(chan struct{})
	svc := &managedService{
		spec:   ServiceSpec{ID: "svc-one", WorkspaceID: ws.ID, Name: "One"},
		status: "running",
		cmd:    cmd,
		done:   done,
		gen:    1,
	}
	key := serviceKey{wsID: ws.ID, serviceID: "svc-one"}
	mgr.mu.Lock()
	mgr.services[key] = svc
	mgr.mu.Unlock()

	var canceled atomic.Bool
	go func() {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			mgr.mu.Lock()
			stopping := svc.stopping
			if stopping {
				svc.gen = 2
				svc.cmd = &exec.Cmd{}
				svc.status = "running"
				svc.stopping = false
				svc.restartCancel = func() { canceled.Store(true) }
				mgr.mu.Unlock()
				close(done)
				return
			}
			mgr.mu.Unlock()
			time.Sleep(time.Millisecond)
		}
		close(done)
	}()

	if _, err := mgr.Stop(ws.ID, "svc-one"); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	mgr.mu.RLock()
	gotGen := svc.gen
	gotStatus := svc.status
	hasCancel := svc.restartCancel != nil
	mgr.mu.RUnlock()

	if canceled.Load() {
		t.Errorf("Stop should not cancel restartCancel belonging to a newer generation")
	}
	if gotGen != 2 || gotStatus != "running" || !hasCancel {
		t.Errorf("Stop clobbered newer generation: gen=%d status=%q hasCancel=%v", gotGen, gotStatus, hasCancel)
	}

	// 3. DeleteCustomService deletes m.services entry once cleanly stopped.
	if err := mgr.DeleteCustomService(ws, "svc-one"); err != nil {
		t.Fatalf("DeleteCustomService: %v", err)
	}
	mgr.mu.RLock()
	_, stillPresent := mgr.services[key]
	mgr.mu.RUnlock()
	if stillPresent {
		t.Errorf("expected cleanly stopped svc-one to be deleted from m.services")
	}
}

func envSliceToMap(env []string) map[string]string {
	out := make(map[string]string, len(env))
	for _, entry := range env {
		if idx := strings.IndexByte(entry, '='); idx > 0 {
			out[entry[:idx]] = entry[idx+1:]
		}
	}
	return out
}

func TestDevStackSecurity_BuildCommandEnvStripsSecretsAndBlocksLoaders(t *testing.T) {
	wsDir := t.TempDir()
	workDir := filepath.Join(wsDir, "svc")
	mustWriteFile(t, filepath.Join(workDir, ".env"), strings.Join([]string{
		"GITHUB_TOKEN=svc-owned-gh-token",
		"DB_PASSWORD=svc-owned-db-pass",
		"DATABASE_URL=postgres://svc:pass@localhost:5432/app",
		"LD_PRELOAD=/tmp/evil-dotenv.so",
		"NODE_OPTIONS=--require=/tmp/evil.js",
		"PYTHONPATH=/tmp/evil-py",
	}, "\n"))

	daemonSecrets := map[string]string{
		"ZENIT_OPS_TOKEN":        "daemon-tok",
		"ZENIT_LAN_ACCESS_TOKEN": "lan-tok",
		"AWS_SECRET_ACCESS_KEY":  "aws-secret",
		"AWS_SECRET_CUSTOM":      "aws-secret-custom",
		"GH_TOKEN":               "gh-tok",
		"GITLAB_TOKEN":           "gl-tok",
		"OPENAI_API_KEY":         "sk-proj-secret",
		"PGPASSWORD":             "pg-secret",
		"CUSTOM_DSN":             "secret-dsn",
		"SSH_AUTH_SOCK":          "/tmp/ssh-agent.sock",
		"INNOCUOUS_TOKEN_HOLDER": "ghp_12345678901234567890123456",
	}
	for k, v := range daemonSecrets {
		t.Setenv(k, v)
	}
	// Stripped from os.Environ() when not re-declared in service .env.
	t.Setenv("GITHUB_TOKEN", "daemon-gh-token")
	t.Setenv("DB_PASSWORD", "daemon-db-pass")
	t.Setenv("DATABASE_URL", "postgres://daemon:secret@localhost/daemon")
	t.Setenv("NORMAL_DEV_VAR", "keep-me")
	t.Setenv("ZENIT_OPS_HOME", filepath.Join(wsDir, ".zenit-dev-home"))
	t.Setenv("PWD", wsDir)
	t.Setenv("OLDPWD", wsDir)

	env := envSliceToMap(buildCommandEnv(workDir, wsDir, map[string]string{
		"LD_PRELOAD":            "/tmp/evil.so",
		"LD_LIBRARY_PATH":       "/tmp/evil-lib",
		"DYLD_INSERT_LIBRARIES": "/tmp/evil.dylib",
		"DYLD_LIBRARY_PATH":     "/tmp/evil-dyld",
		"NODE_OPTIONS":          "--require /tmp/evil.js",
		"PYTHONSTARTUP":         "/tmp/evil.py",
		"PYTHONPATH":            "/tmp/evil-py",
		"ld_preload":            "/tmp/evil-lower.so",
		"BAD=KEY":               "nope",
		"1INVALID":              "nope",
		"   ":                   "nope",
		"SAFE_EXTRA":            "allowed",
	}))

	for k := range daemonSecrets {
		if got, exists := env[k]; exists {
			t.Errorf("daemon secret %q leaked into command env: %q", k, got)
		}
	}
	for _, loader := range []string{
		"LD_PRELOAD", "ld_preload", "LD_LIBRARY_PATH",
		"DYLD_INSERT_LIBRARIES", "DYLD_LIBRARY_PATH",
		"NODE_OPTIONS", "PYTHONSTARTUP", "PYTHONPATH",
	} {
		if got, exists := env[loader]; exists {
			t.Errorf("blocked loader var %q should not be present, got %q", loader, got)
		}
	}
	for _, badKey := range []string{"BAD=KEY", "1INVALID", "   "} {
		if _, exists := env[badKey]; exists {
			t.Errorf("invalid env key %q should not be present", badKey)
		}
	}

	wantPresent := map[string]string{
		"GITHUB_TOKEN":   "svc-owned-gh-token",
		"DB_PASSWORD":    "svc-owned-db-pass",
		"DATABASE_URL":   "postgres://svc:pass@localhost:5432/app",
		"NORMAL_DEV_VAR": "keep-me",
		"ZENIT_OPS_HOME": filepath.Join(wsDir, ".zenit-dev-home"),
		"PWD":            wsDir,
		"OLDPWD":         wsDir,
		"SAFE_EXTRA":     "allowed",
	}
	for k, want := range wantPresent {
		if got := env[k]; got != want {
			t.Errorf("env[%q] = %q, want %q", k, got, want)
		}
	}

	if runtime.GOOS != "windows" {
		mgr := NewManager(t.TempDir(), nil)
		defer mgr.StopAllGlobal()
		ws := config.Workspace{ID: "ws-env-sec", Name: "EnvSec", Path: wsDir}
		saved, err := mgr.SaveCustomService(ws, CreateServiceRequest{
			ID:         "svc-env-sec",
			Name:       "Env Sec",
			WorkingDir: workDir,
			Command:    `printf "SEC=%s|%s|%s\n" "${ZENIT_OPS_TOKEN:-EMPTY}" "${LD_PRELOAD:-EMPTY}" "$GITHUB_TOKEN"`,
			Env:        map[string]string{"LD_PRELOAD": "/tmp/evil.so"},
		})
		if err != nil {
			t.Fatalf("SaveCustomService: %v", err)
		}
		if _, err := mgr.Start(ws, saved.Spec.ID); err != nil {
			t.Fatalf("Start: %v", err)
		}
		deadline := time.Now().Add(3 * time.Second)
		found := false
		for time.Now().Before(deadline) {
			for _, l := range mgr.Logs(ws.ID, saved.Spec.ID, 50) {
				if strings.Contains(l.Text, "SEC=EMPTY|EMPTY|svc-owned-gh-token") {
					found = true
					break
				}
			}
			if found {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !found {
			t.Fatalf("expected spawned process to strip daemon secrets and block loaders, logs=%+v", mgr.Logs(ws.ID, saved.Spec.ID, 50))
		}
	}
}

func TestDevStackSecurity_ParseDotEnvBoundsAndSymlinks(t *testing.T) {
	base := t.TempDir()
	wsDir := filepath.Join(base, "ws")
	outsideDir := filepath.Join(base, "outside")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Oversized .env (> 512 KiB) must be rejected.
	bigPath := filepath.Join(wsDir, ".env")
	bigContent := "BIG=" + strings.Repeat("a", maxDotEnvBytes+10) + "\n"
	mustWriteFile(t, bigPath, bigContent)
	if got := parseDotEnvFile(bigPath); got != nil {
		t.Errorf("expected oversized .env to return nil, got %d entries", len(got))
	}

	// Exact limit (512 KiB) must be accepted.
	exactContent := "EXACT=" + strings.Repeat("b", maxDotEnvBytes-len("EXACT="))
	mustWriteFile(t, bigPath, exactContent)
	gotExact := parseDotEnvFile(bigPath)
	if len(gotExact) != 1 || gotExact[0].key != "EXACT" || len(gotExact[0].value) != maxDotEnvBytes-len("EXACT=") {
		t.Fatalf("expected exact-limit .env to parse cleanly, got %d entries", len(gotExact))
	}

	// 2. .env inside protected directories must be rejected.
	for _, prot := range []string{".ssh", ".git", ".zenit-ops"} {
		p := filepath.Join(wsDir, prot, ".env")
		mustWriteFile(t, p, "SECRET=should_not_load\n")
		if got := parseDotEnvFile(p); got != nil {
			t.Errorf("expected protected dir %q .env to be rejected, got %+v", prot, got)
		}
	}

	// 3. Symlink .env escaping dir must be rejected.
	outsideEnv := filepath.Join(outsideDir, "secret.env")
	mustWriteFile(t, outsideEnv, "LEAK=outside\n")
	escapeDir := filepath.Join(base, "escape-ws")
	if err := os.MkdirAll(escapeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	escapeLink := filepath.Join(escapeDir, ".env")
	if err := os.Symlink(outsideEnv, escapeLink); err == nil {
		if got := parseDotEnvFile(escapeLink); got != nil {
			t.Errorf("expected symlink escaping dir to be rejected, got %+v", got)
		}
	}

	// 4. Symlink workDir inside wsPath escaping outside wsPath must be rejected by buildCommandEnv.
	symlinkWorkDir := filepath.Join(wsDir, "linked-sub")
	mustWriteFile(t, filepath.Join(outsideDir, ".env"), "OUTSIDE_WD=leaked\n")
	if err := os.Symlink(outsideDir, symlinkWorkDir); err == nil {
		env := envSliceToMap(buildCommandEnv(symlinkWorkDir, wsDir, nil))
		if _, exists := env["OUTSIDE_WD"]; exists {
			t.Errorf("expected symlinked workDir escaping wsPath to be rejected")
		}
	}

	// 5. Symlink .env pointing to protected files inside the same dir must be rejected.
	protTargets := []string{
		filepath.Join(".ssh", "id_rsa"),
		"config.json",
		"secret.key",
		".env.prod",
	}
	for i, rel := range protTargets {
		subDir := filepath.Join(base, "prot-link-"+string(rune('a'+i)))
		target := filepath.Join(subDir, rel)
		mustWriteFile(t, target, "LEAK_PROT=bad\n")
		link := filepath.Join(subDir, ".env")
		if err := os.Symlink(target, link); err == nil {
			if got := parseDotEnvFile(link); got != nil {
				t.Errorf("expected symlink to protected path %q to be rejected, got %+v", rel, got)
			}
		}
	}
}

func TestDevStackSecurity_RuntimeEnvRedactedAndPreservedForExecution(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	ws := config.Workspace{ID: "ws-redact", Name: "Redact", Path: wsDir}
	mgr := NewManager(dataDir, nil)
	defer mgr.StopAllGlobal()

	reqEnv := map[string]string{
		"API_KEY":         "super-secret-api-key",
		"ZENIT_OPS_TOKEN": "super-secret-daemon-tok",
		"DB_PASSWORD":     "super-secret-db-pass",
		"RAW_CRED":        "postgres://admin:hunter2@localhost:5432/db",
		"PORT":            "8088",
		"PUBLIC_MODE":     "dev",
		"ZENIT_OPS_HOME":  filepath.Join(wsDir, ".zenit-dev-home"),
	}

	cmd := "echo ok"
	if runtime.GOOS != "windows" {
		cmd = `printf "LIVE=%s|%s\n" "$API_KEY" "$PORT"`
	}

	saved, err := mgr.SaveCustomService(ws, CreateServiceRequest{
		ID:      "svc-redact",
		Name:    "Redact Svc",
		Command: cmd,
		Env:     reqEnv,
	})
	if err != nil {
		t.Fatalf("SaveCustomService: %v", err)
	}

	checkRedacted := func(label string, got map[string]string) {
		t.Helper()
		for _, secretKey := range []string{"API_KEY", "ZENIT_OPS_TOKEN", "DB_PASSWORD", "RAW_CRED"} {
			if got[secretKey] != redactedEnvValue {
				t.Errorf("%s: Env[%q] = %q, want %q", label, secretKey, got[secretKey], redactedEnvValue)
			}
		}
		for _, pubKey := range []string{"PORT", "PUBLIC_MODE", "ZENIT_OPS_HOME"} {
			if got[pubKey] != reqEnv[pubKey] {
				t.Errorf("%s: Env[%q] = %q, want %q", label, pubKey, got[pubKey], reqEnv[pubKey])
			}
		}
	}

	checkRedacted("SaveCustomService", saved.Spec.Env)

	snap := mgr.Snapshot(ws)
	if len(snap.Services) != 1 {
		t.Fatalf("expected 1 service in snapshot, got %d", len(snap.Services))
	}
	checkRedacted("Snapshot", snap.Services[0].Spec.Env)

	started, err := mgr.Start(ws, saved.Spec.ID)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	checkRedacted("Start", started.Spec.Env)

	if runtime.GOOS != "windows" {
		deadline := time.Now().Add(3 * time.Second)
		found := false
		for time.Now().Before(deadline) {
			for _, l := range mgr.Logs(ws.ID, saved.Spec.ID, 50) {
				if strings.Contains(l.Text, "LIVE=super-secret-api-key|8088") {
					found = true
					break
				}
			}
			if found {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !found {
			t.Fatalf("expected spawned process to receive real unredacted API_KEY, logs=%+v", mgr.Logs(ws.ID, saved.Spec.ID, 50))
		}
	}

	stopped, err := mgr.Stop(ws.ID, saved.Spec.ID)
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	checkRedacted("Stop", stopped.Spec.Env)

	// Re-check persisted JSON still has real value for future restarts.
	raw, err := os.ReadFile(filepath.Join(dataDir, "devstack", "ws-redact.json"))
	if err != nil {
		t.Fatalf("read persisted file: %v", err)
	}
	var persisted []ServiceSpec
	if err := json.Unmarshal(raw, &persisted); err != nil || len(persisted) != 1 {
		t.Fatalf("unmarshal persisted specs: err=%v specs=%+v", err, persisted)
	}
	if persisted[0].Env["API_KEY"] != "super-secret-api-key" {
		t.Errorf("persisted API_KEY was mutated/redacted: %q", persisted[0].Env["API_KEY"])
	}
}

func TestDevStackSecurity_TasklistExactPIDMatch(t *testing.T) {
	tests := []struct {
		name   string
		output string
		pid    int
		want   bool
	}{
		{
			name:   "exact match",
			output: "\"cmd.exe\",\"123\",\"Console\",\"1\",\"4,200 K\"\r\n",
			pid:    123,
			want:   true,
		},
		{
			name:   "prefix substring rejected",
			output: "\"cmd.exe\",\"1234\",\"Console\",\"1\",\"4,200 K\"\r\n",
			pid:    123,
			want:   false,
		},
		{
			name:   "suffix substring rejected",
			output: "\"cmd.exe\",\"5123\",\"Console\",\"1\",\"4,200 K\"\r\n",
			pid:    123,
			want:   false,
		},
		{
			name:   "image name containing pid rejected",
			output: "\"app-123.exe\",\"9999\",\"Console\",\"1\",\"4,200 K\"\r\n",
			pid:    123,
			want:   false,
		},
		{
			name:   "session and memory columns ignored",
			output: "\"cmd.exe\",\"999\",\"Console\",\"123\",\"4,123 K\"\r\n",
			pid:    123,
			want:   false,
		},
		{
			name:   "info line rejected",
			output: "INFO: No tasks are running for PID 123.\r\n",
			pid:    123,
			want:   false,
		},
		{
			name:   "header line rejected",
			output: "\"Image Name\",\"PID\",\"Session Name\",\"Session#\",\"Mem Usage\"\r\n",
			pid:    123,
			want:   false,
		},
		{
			name:   "comma in image name handled via CSV parser",
			output: "\"my,app.exe\",\"123\",\"Console\",\"1\",\"4,200 K\"\r\n",
			pid:    123,
			want:   true,
		},
		{
			name:   "utf8 bom and crlf handled",
			output: "\ufeff\"node.exe\",\"456\",\"Console\",\"1\",\"10,000 K\"\r\n",
			pid:    456,
			want:   true,
		},
		{
			name:   "utf8 bom partial pid rejected",
			output: "\ufeff\"node.exe\",\"456\",\"Console\",\"1\",\"10,000 K\"\r\n",
			pid:    45,
			want:   false,
		},
		{
			name:   "non-positive pid rejected",
			output: "\"node.exe\",\"0\",\"Services\",\"0\",\"8 K\"\r\n",
			pid:    0,
			want:   false,
		},
		{
			name:   "negative pid rejected",
			output: "\"node.exe\",\"1\",\"Services\",\"0\",\"8 K\"\r\n",
			pid:    -1,
			want:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tasklistMatchesPID(tc.output, tc.pid); got != tc.want {
				t.Errorf("tasklistMatchesPID(%q, %d) = %v, want %v", tc.output, tc.pid, got, tc.want)
			}
		})
	}
}
