package dockerops

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestDockerOpsSecurity_DefaultCmdRunnerRedactsArgs(t *testing.T) {
	ctx := context.Background()

	// 1. Subcommand errors must not echo command payload arguments.
	_, err := defaultCmdRunner(ctx, "", "sh", "-c", "echo API_SECRET=super-secret-value-123 >&2; exit 42")
	if err == nil {
		t.Fatal("expected error from non-zero exit")
	}
	if !strings.Contains(err.Error(), "sh -c") {
		t.Errorf("expected binary and first arg in error, got %q", err.Error())
	}
	for _, leaked := range []string{"API_SECRET", "super-secret-value-123", "echo "} {
		if strings.Contains(err.Error(), leaked) {
			t.Errorf("error leaked raw command argument %q: %q", leaked, err.Error())
		}
	}

	// 2. Simulated docker exec keeps only subcommand ("exec") and drops subsequent args.
	binDir := t.TempDir()
	fakeDocker := filepath.Join(binDir, "docker")
	if err := os.WriteFile(fakeDocker, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatalf("write fake docker: %v", err)
	}
	_, err = defaultCmdRunner(ctx, "", fakeDocker, "exec", "ctr-1", "curl", "-H", "Authorization: Bearer tok-secret-999")
	if err == nil {
		t.Fatal("expected error from fake docker exec")
	}
	if !strings.Contains(err.Error(), fakeDocker+" exec:") {
		t.Errorf("expected docker subcommand in error, got %q", err.Error())
	}
	for _, leaked := range []string{"ctr-1", "curl", "Authorization", "tok-secret-999"} {
		if strings.Contains(err.Error(), leaked) {
			t.Errorf("error leaked exec argument %q: %q", leaked, err.Error())
		}
	}

	// 3. Sensitive first arg (assignments or secret values) must be redacted.
	for _, firstArg := range []string{
		"--token=super-secret-arg",
		"Bearer tok-secret-first",
		"postgres://alice:s3cr3t@db.local:5432/app",
	} {
		_, err = defaultCmdRunner(ctx, "", fakeDocker, firstArg)
		if err == nil {
			t.Fatalf("expected error for firstArg=%q", firstArg)
		}
		if !strings.Contains(err.Error(), "[REDACTED]") {
			t.Errorf("expected [REDACTED] for firstArg=%q, got %q", firstArg, err.Error())
		}
		if strings.Contains(err.Error(), "s3cr3t") || strings.Contains(err.Error(), "secret") {
			t.Errorf("error leaked sensitive firstArg=%q: %q", firstArg, err.Error())
		}
	}

	// 4. Zero-arg command failure still returns a clean error.
	_, err = defaultCmdRunner(ctx, "", fakeDocker)
	if err == nil {
		t.Fatal("expected error from zero-arg fake docker")
	}
	if !strings.HasPrefix(err.Error(), fakeDocker+":") {
		t.Errorf("unexpected zero-arg error format: %q", err.Error())
	}
}

func TestDockerOpsSecurity_InspectRedaction(t *testing.T) {
	payload := `[{
		"Id": "abcdef0123456789",
		"Name": "/secure-app",
		"State": {"Status": "running"},
		"Config": {
			"Image": "zenit/app:latest",
			"Entrypoint": ["./server", "--port", "8080", "--mode=prod"],
			"Cmd": [
				"--password", "s3cr3t-pass",
				"--api-key=s3cr3t-key",
				"--connection-string", "Server=db;Uid=app",
				"--session-secret=s3cr3t-sess",
				"--session-token", "tok-sess",
				"--hmac=deadbeef-hmac",
				"--bearer", "bearer-tok",
				"postgres://user:uri-pass@db:5432/app",
				"Authorization: Bearer secret-jwt-1",
				"Authorization: Bearer", "split-secret-jwt-2",
				"X-API-Key: secret-header-key",
				"-----BEGIN ENCRYPTED PRIVATE KEY-----",
				"DB_PASSWORD=inline-env-pass",
				"export API_TOKEN=shell-secret && ./run",
				"--flag=ok && SESSION_SECRET=hidden-sess",
				"-p", "8080",
				"--safe=value"
			],
			"Env": [
				"PLAIN_ENV=hello",
				"RAW_PEM=-----BEGIN ENCRYPTED PRIVATE KEY-----",
				"DB_CONNECTION_STRING=Server=tcp:db;Database=app",
				"SESSION_SECRET=sess-sec-123",
				"SESSION_TOKEN=sess-tok-456",
				"APP_HMAC=deadbeef-env",
				"API_BEARER=opaque-bearer-val",
				"RAW_AUTH_HEADER=Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig",
				"RAW_X_API_KEY=X-API-Key: secret-hdr-val"
			]
		},
		"NetworkSettings": {"Ports": {}, "Networks": {}}
	}]`

	c := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		return payload, nil
	})
	ins, err := c.InspectContainer(context.Background(), "secure-app")
	if err != nil {
		t.Fatalf("InspectContainer failed: %v", err)
	}

	if ins.Env["PLAIN_ENV"] != "hello" {
		t.Errorf("PLAIN_ENV = %q, want %q", ins.Env["PLAIN_ENV"], "hello")
	}
	for _, k := range []string{
		"RAW_PEM",
		"DB_CONNECTION_STRING",
		"SESSION_SECRET",
		"SESSION_TOKEN",
		"APP_HMAC",
		"API_BEARER",
		"RAW_AUTH_HEADER",
		"RAW_X_API_KEY",
	} {
		if ins.Env[k] != "[REDACTED]" {
			t.Errorf("Env[%q] = %q, want [REDACTED]", k, ins.Env[k])
		}
	}

	wantCmd := []string{
		"./server", "--port", "8080", "--mode=prod",
		"--password", "[REDACTED]",
		"--api-key=[REDACTED]",
		"--connection-string", "[REDACTED]",
		"--session-secret=[REDACTED]",
		"--session-token", "[REDACTED]",
		"--hmac=[REDACTED]",
		"--bearer", "[REDACTED]",
		"[REDACTED]",
		"[REDACTED]",
		"[REDACTED]", "[REDACTED]",
		"[REDACTED]",
		"[REDACTED]",
		"DB_PASSWORD=[REDACTED]",
		"[REDACTED]",
		"[REDACTED]",
		"-p", "8080",
		"--safe=value",
	}
	if !reflect.DeepEqual(ins.Command, wantCmd) {
		t.Errorf("Command mismatch:\n got: %#v\nwant: %#v", ins.Command, wantCmd)
	}

	joinedCmd := strings.Join(ins.Command, " ")
	for _, leaked := range []string{
		"s3cr3t-pass",
		"s3cr3t-key",
		"Server=db",
		"s3cr3t-sess",
		"tok-sess",
		"deadbeef-hmac",
		"bearer-tok",
		"uri-pass",
		"secret-jwt-1",
		"split-secret-jwt-2",
		"secret-header-key",
		"ENCRYPTED PRIVATE KEY",
		"inline-env-pass",
		"shell-secret",
		"hidden-sess",
	} {
		if strings.Contains(joinedCmd, leaked) {
			t.Errorf("Command leaked secret %q: %q", leaked, joinedCmd)
		}
	}
}

func TestDockerOpsSecurity_ValidateExecCommand(t *testing.T) {
	blocked := [][]string{
		// Combined short shell flags containing 'i' before '--'.
		{"sh", "-ic", "echo hi"},
		{"bash", "-il", "echo hi"},
		{"zsh", "-lic", "ls"},
		{"ash", "-ci", "id"},
		{"dash", "-l", "-ic", "pwd"},
		{"fish", "-i", "-c", "ls"},
		{"bash", "-c", "-i", "ls"},
		{"bash", "-ic", "--", "echo hi"},
		{"/bin/bash", "--interactive", "-c", "ls"},
		// Whitespace-flexible and variant destructive rm commands.
		{"rm", "-rf", "/"},
		{"rm", "-fr", "/"},
		{"sh", "-c", "rm   -rf   /"},
		{"sh", "-c", "rm\t-fr\t/"},
		{"sh", "-c", "rm -fr /*"},
		{"sh", "-c", "rm -r -f /"},
		{"sh", "-c", "rm  -f  -r  /"},
		{"sh", "-c", "rm -vrf /"},
		{"sh", "-c", "rm --recursive --force /"},
		{"sh", "-c", "rm -rf -- /"},
		{"sh", "-c", "rm -rf --no-preserve-root /"},
		{"sh", "-c", "rm -rf /; echo done"},
		{"sh", "-c", "rm -rf //"},
		{"sh", "-c", "rm -rf '/'"},
		{"/bin/rm", "-fr", "/"},
	}
	for _, cmd := range blocked {
		if _, err := validateExecCommand(cmd); err == nil {
			t.Errorf("expected validateExecCommand(%v) to be blocked", cmd)
		}
	}

	allowed := [][]string{
		{"sh", "-c", "echo ok", "--", "-i"},
		{"bash", "-c", "echo ok", "--", "-ic"},
		{"sh", "-c", "grep -i needle file"},
		{"grep", "-ic", "needle", "file"},
		{"sh", "-c", "rm -rf /tmp/build"},
		{"sh", "-c", "rm -fr /app/cache"},
		{"rm", "-rf", "./dist"},
		{"sh", "-c", "warm -rf /"},
	}
	for _, cmd := range allowed {
		if _, err := validateExecCommand(cmd); err != nil {
			t.Errorf("expected validateExecCommand(%v) to be allowed, got: %v", cmd, err)
		}
	}
}

func TestDockerOpsSecurity_ValidateWorkspaceComposeFileReturnsRealTarget(t *testing.T) {
	parent := t.TempDir()
	wsDir := filepath.Join(parent, "ws")
	outsideDir := filepath.Join(parent, "outside")
	for _, d := range []string{wsDir, outsideDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	realFile := filepath.Join(wsDir, "compose.real.yml")
	outsideFile := filepath.Join(outsideDir, "compose.yml")
	for _, f := range []string{realFile, outsideFile} {
		if err := os.WriteFile(f, []byte("services:\n  app:\n    image: alpine\n"), 0o600); err != nil {
			t.Fatalf("write %s: %v", f, err)
		}
	}

	inWorkspaceLink := filepath.Join(wsDir, "docker-compose.yml")
	if err := os.Symlink(realFile, inWorkspaceLink); err != nil {
		t.Fatalf("symlink inside workspace: %v", err)
	}
	escapeLink := filepath.Join(wsDir, "compose.escape.yml")
	if err := os.Symlink(outsideFile, escapeLink); err != nil {
		t.Fatalf("symlink escape: %v", err)
	}

	ws := config.Workspace{ID: "ws-1", Name: "WS", Path: wsDir}
	wantReal, err := filepath.EvalSymlinks(realFile)
	if err != nil {
		t.Fatalf("EvalSymlinks realFile: %v", err)
	}

	got, err := validateWorkspaceComposeFile(ws, inWorkspaceLink)
	if err != nil {
		t.Fatalf("expected in-workspace symlink to validate, got: %v", err)
	}
	if got != filepath.Clean(wantReal) {
		t.Errorf("validateWorkspaceComposeFile returned %q, want resolved real path %q", got, wantReal)
	}

	var gotArgs []string
	c := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		gotArgs = append([]string{name}, args...)
		return "ok", nil
	})
	res, err := c.ComposeAction(context.Background(), ws, inWorkspaceLink, "ps")
	if err != nil || !res.OK {
		t.Fatalf("ComposeAction failed: res=%+v err=%v", res, err)
	}
	wantArgs := []string{"docker", "compose", "-f", filepath.Clean(wantReal), "ps"}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Errorf("ComposeAction args = %v, want %v", gotArgs, wantArgs)
	}

	if _, err := validateWorkspaceComposeFile(ws, escapeLink); err == nil {
		t.Error("expected symlink pointing outside workspace to be rejected")
	}
}
