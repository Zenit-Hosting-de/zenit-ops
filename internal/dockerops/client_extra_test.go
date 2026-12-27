package dockerops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestNewClientAndRunnerHelpers(t *testing.T) {
	c := NewClient()
	if c == nil || c.runner == nil {
		t.Fatal("NewClient() returned nil client or runner")
	}

	dir := t.TempDir()
	out, err := defaultCmdRunner(context.Background(), dir, "sh", "-c", "pwd && echo ok")
	if err != nil {
		t.Fatalf("defaultCmdRunner success failed: %v (out=%q)", err, out)
	}
	if !strings.Contains(out, filepath.Base(dir)) || !strings.Contains(out, "ok") {
		t.Errorf("unexpected defaultCmdRunner output: %q", out)
	}

	// nil context falls back to background context, and non-zero exit formats command + error.
	var nilClient *Client
	out, err = nilClient.run(nil, "", "sh", "-c", "echo boom >&2; exit 7")
	if err == nil {
		t.Fatal("expected error from non-zero exit")
	}
	if !strings.Contains(out, "boom") {
		t.Errorf("expected stderr in output, got %q", out)
	}
	if !strings.Contains(err.Error(), "sh -c") {
		t.Errorf("expected command context in error, got %q", err.Error())
	}

	// withTimeout handles nil context and preserves existing deadlines.
	ctxNil, cancelNil := withTimeout(nil, time.Second)
	defer cancelNil()
	if _, ok := ctxNil.Deadline(); !ok {
		t.Error("expected deadline on context derived from nil")
	}

	wantDeadline := time.Now().Add(5 * time.Second)
	parent, cancelParent := context.WithDeadline(context.Background(), wantDeadline)
	defer cancelParent()
	ctxPreserved, cancelPreserved := withTimeout(parent, time.Minute)
	defer cancelPreserved()
	gotDeadline, ok := ctxPreserved.Deadline()
	if !ok || !gotDeadline.Equal(wantDeadline) {
		t.Errorf("withTimeout altered existing deadline: got %v (ok=%v), want %v", gotDeadline, ok, wantDeadline)
	}
}

func TestLimitedBuffer_EdgeCases(t *testing.T) {
	zero := &limitedBuffer{limit: 0}
	n, err := zero.Write([]byte("ignored"))
	if err != nil || n != len("ignored") {
		t.Fatalf("Write on zero-limit buffer = (%d, %v), want (%d, nil)", n, err, len("ignored"))
	}
	if zero.String() != "" || zero.truncated {
		t.Errorf("expected empty non-truncated output for zero limit, got %q (truncated=%v)", zero.String(), zero.truncated)
	}

	lb := &limitedBuffer{limit: 10}
	if _, err := lb.Write([]byte("12345")); err != nil {
		t.Fatal(err)
	}
	if got := lb.String(); got != "12345" {
		t.Errorf("untruncated String() = %q, want %q", got, "12345")
	}
	if _, err := lb.Write([]byte("67890123")); err != nil {
		t.Fatal(err)
	}
	if _, err := lb.Write([]byte("extra")); err != nil {
		t.Fatal(err)
	}
	out := lb.String()
	if !strings.HasPrefix(out, "1234567890") || !strings.Contains(out, "output truncated") {
		t.Errorf("unexpected truncated output: %q", out)
	}
}

func TestStatusAndVersionParsing_EdgeCases(t *testing.T) {
	tests := []struct {
		name       string
		raw        string
		wantClient string
		wantServer string
	}{
		{name: "empty", raw: "", wantClient: "", wantServer: ""},
		{name: "no pipe", raw: "Docker version 27.3.1\n", wantClient: "", wantServer: ""},
		{name: "crlf and single quotes", raw: "\r\n'27.3.1|27.3.0'\r\n", wantClient: "27.3.1", wantServer: "27.3.0"},
		{name: "double quotes and no value server", raw: "\"27.3.1|<no value>\"\n", wantClient: "27.3.1", wantServer: ""},
		{name: "no value client and valid server", raw: " <no value> | 27.2.0 \n", wantClient: "", wantServer: "27.2.0"},
		{name: "blank and malformed lines before valid line", raw: "\nnoise\n27.4.0|27.4.1\n", wantClient: "27.4.0", wantServer: "27.4.1"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cVer, sVer := parseDockerVersionOutput(tc.raw)
			if cVer != tc.wantClient || sVer != tc.wantServer {
				t.Errorf("parseDockerVersionOutput(%q) = (%q, %q), want (%q, %q)", tc.raw, cVer, sVer, tc.wantClient, tc.wantServer)
			}
		})
	}

	// Empty server version with nil context marks Docker unavailable while keeping client version.
	noServerClient := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		return "27.3.1|<no value>\n", nil
	})
	stNoServer := noServerClient.Status(nil)
	if stNoServer.Available || stNoServer.ClientVersion != "27.3.1" || stNoServer.ServerVersion != "" {
		t.Errorf("unexpected status when server version missing: %+v", stNoServer)
	}
	if !strings.Contains(stNoServer.Message, "nicht erreichbar") {
		t.Errorf("unexpected message when server missing: %q", stNoServer.Message)
	}

	// Daemon available, Compose v2 missing.
	noComposeClient := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		if len(args) > 0 && args[0] == "version" {
			return "27.3.1|27.3.0\n", nil
		}
		return "unknown shorthand flag", errors.New("exit status 125")
	})
	stNoCompose := noComposeClient.Status(context.Background())
	if !stNoCompose.Available || stNoCompose.ComposeV2 {
		t.Errorf("expected Available=true and ComposeV2=false, got %+v", stNoCompose)
	}
	if !strings.Contains(stNoCompose.Message, "Compose v2 nicht verfügbar") {
		t.Errorf("unexpected message without compose v2: %q", stNoCompose.Message)
	}
}

func TestListContainers_FilteringAndMalformedLines(t *testing.T) {
	var gotArgs []string
	psOutput := strings.Join([]string{
		"",
		"   ",
		"too\tfew\tcols\there",
		"\t\tnginx\trunning\tUp 1m",
		"aaa111\t/web-1\tnginx:latest\tRUNNING\tUp 2m\t\r",
		"bbb222\tdb-1\tpostgres:16\texited\tExited (0)\t<no value>\t<no value>\tdb\r",
	}, "\n")

	client := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		gotArgs = append([]string{name}, args...)
		return psOutput, nil
	})

	list, err := client.ListContainers(context.Background(), false)
	if err != nil {
		t.Fatalf("ListContainers(all=false) failed: %v", err)
	}
	wantArgs := []string{"docker", "ps", "--format", dockerPSFormat}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Errorf("args mismatch: got %v, want %v", gotArgs, wantArgs)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 valid containers, got %d: %+v", len(list), list)
	}
	if list[0].ID != "aaa111" || list[0].Name != "web-1" || list[0].State != "running" || list[0].Ports != "" || list[0].Project != "" {
		t.Errorf("unexpected list[0]: %+v", list[0])
	}
	if list[1].ID != "bbb222" || list[1].Ports != "" || list[1].Project != "" || list[1].Service != "db" {
		t.Errorf("unexpected list[1]: %+v", list[1])
	}

	errClient := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		return "", errors.New("daemon down")
	})
	errList, err := errClient.ListContainers(context.Background(), true)
	if err == nil {
		t.Fatal("expected error from ListContainers")
	}
	if errList == nil || len(errList) != 0 {
		t.Errorf("expected non-nil empty slice on error, got %#v", errList)
	}
}

func TestOverview_ListErrorAndProjectMatching(t *testing.T) {
	// ListContainers failure keeps Available=true and updates message.
	listErrClient := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		if len(args) > 0 && args[0] == "version" {
			return "27.3.1|27.3.0\n", nil
		}
		if len(args) >= 2 && args[0] == "compose" && args[1] == "version" {
			return "v2.29.7\n", nil
		}
		return "", errors.New("ps failed")
	})
	ovErr := listErrClient.Overview(context.Background(), config.Workspace{})
	if !ovErr.Status.Available {
		t.Fatal("expected Available=true even when ps fails")
	}
	if !strings.Contains(ovErr.Status.Message, "Container-Liste konnte nicht geladen werden") {
		t.Errorf("unexpected message on ps error: %q", ovErr.Status.Message)
	}
	if ovErr.Containers == nil || len(ovErr.Containers) != 0 {
		t.Errorf("expected non-nil empty containers, got %#v", ovErr.Containers)
	}

	// Match stacks by ws.Name, LayerName, and normalized project names.
	wsDir := t.TempDir()
	layerDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(wsDir, "docker-compose.yml"), []byte("services:\n  api:\n    image: alpine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(layerDir, "compose.yml"), []byte("services:\n  worker:\n    image: alpine\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	psOut := strings.Join([]string{
		"c1\tapp-1\talpine\trunning\tUp 1m\t\t__My! App\tapi",
		"c2\tworker-1\talpine\trunning\tUp 1m\t\tWorker Layer\tworker",
		"c3\tworker-2\talpine\texited\tExited\t\tWorker Layer\tworker",
		"c4\tignored-1\talpine\trunning\tUp 1m\t\t___\tother",
	}, "\n")
	client := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		switch args[0] {
		case "version":
			return "27.3.1|27.3.0\n", nil
		case "compose":
			return "v2.29.7\n", nil
		case "ps":
			return psOut, nil
		default:
			t.Fatalf("unexpected args: %v", args)
			return "", nil
		}
	})

	ws := config.Workspace{
		ID:   "ws-match",
		Name: "My App",
		Path: wsDir,
		Layers: []config.LayerConfig{
			{ID: "layer-id", Name: "Worker Layer", Path: layerDir},
		},
	}
	// Rename ws-based candidate to normalize to "myapp" matching "__My! App".
	psOut = strings.Replace(psOut, "__My! App", "__My!App", 1)
	ov := client.Overview(context.Background(), ws)
	byDir := make(map[string]ComposeStack, len(ov.Stacks))
	for _, st := range ov.Stacks {
		byDir[st.WorkingDir] = st
	}
	if byDir[wsDir].RunningHint != 1 {
		t.Errorf("expected wsDir stack RunningHint=1 via ws.Name match, got %d", byDir[wsDir].RunningHint)
	}
	if byDir[layerDir].RunningHint != 1 {
		t.Errorf("expected layerDir stack RunningHint=1 via LayerName match, got %d", byDir[layerDir].RunningHint)
	}

	if got := normalizeComposeProject("  __--My.App 2026! "); got != "myapp2026" {
		t.Errorf("normalizeComposeProject mismatch: got %q, want %q", got, "myapp2026")
	}
	if got := normalizeComposeProject("   "); got != "" {
		t.Errorf("normalizeComposeProject whitespace = %q, want empty", got)
	}
}

func TestActionErrors_ContainerRemoveExecCompose(t *testing.T) {
	runErr := errors.New("boom")
	client := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		return "  stderr detail  \n", runErr
	})

	ctx := context.Background()

	// ContainerAction normalizes case/whitespace and formats runner failures.
	resAct, err := client.ContainerAction(ctx, "app-1", "  RESTART  ")
	if !errors.Is(err, runErr) || resAct.OK || resAct.Action != "restart" || resAct.Output != "stderr detail" {
		t.Errorf("unexpected ContainerAction error result: res=%+v err=%v", resAct, err)
	}
	if !strings.Contains(resAct.Message, "fehlgeschlagen") {
		t.Errorf("unexpected ContainerAction error message: %q", resAct.Message)
	}

	// RemoveContainer error path.
	resRm, err := client.RemoveContainer(ctx, "app-1", false)
	if !errors.Is(err, runErr) || resRm.OK || resRm.Action != "rm" || resRm.Output != "stderr detail" {
		t.Errorf("unexpected RemoveContainer error result: res=%+v err=%v", resRm, err)
	}
	if !strings.Contains(resRm.Message, "konnte nicht entfernt werden") {
		t.Errorf("unexpected RemoveContainer error message: %q", resRm.Message)
	}

	// ExecContainer invalid ID and runner error path.
	resExecBadID, err := client.ExecContainer(ctx, "-bad", []string{"echo", "hi"})
	if err == nil || resExecBadID.OK || resExecBadID.Action != "exec" {
		t.Errorf("unexpected ExecContainer bad-ID result: res=%+v err=%v", resExecBadID, err)
	}
	resExecErr, err := client.ExecContainer(ctx, "app-1", []string{"echo", "hi"})
	if !errors.Is(err, runErr) || resExecErr.OK || resExecErr.Output != "stderr detail" {
		t.Errorf("unexpected ExecContainer error result: res=%+v err=%v", resExecErr, err)
	}
	if !strings.Contains(resExecErr.Message, "fehlgeschlagen") {
		t.Errorf("unexpected ExecContainer error message: %q", resExecErr.Message)
	}

	// ComposeAction runner error path.
	wsDir := t.TempDir()
	composePath := filepath.Join(wsDir, "docker-compose.yml")
	if err := os.WriteFile(composePath, []byte("services:\n  web:\n    image: nginx\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ws := config.Workspace{ID: "ws-err", Path: wsDir}
	resCompErr, err := client.ComposeAction(ctx, ws, "docker-compose.yml", "up")
	if !errors.Is(err, runErr) || resCompErr.OK || resCompErr.Target != composePath || resCompErr.Output != "stderr detail" {
		t.Errorf("unexpected ComposeAction error result: res=%+v err=%v", resCompErr, err)
	}
	if !strings.Contains(resCompErr.Message, "fehlgeschlagen") {
		t.Errorf("unexpected ComposeAction error message: %q", resCompErr.Message)
	}
}

func TestInspectContainer_EdgeCasesAndRedaction(t *testing.T) {
	ctx := context.Background()

	// Validation & runner errors.
	client := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		return "", errors.New("inspect failed")
	})
	if _, err := client.InspectContainer(ctx, "../bad"); err == nil {
		t.Error("expected validation error for bad ID")
	}
	if _, err := client.InspectContainer(ctx, "app-1"); err == nil {
		t.Error("expected runner error from InspectContainer")
	}

	// Invalid JSON and empty inspect list.
	for _, tc := range []struct {
		name    string
		payload string
		wantErr string
	}{
		{name: "malformed json", payload: "{not-json", wantErr: "JSON parsen"},
		{name: "empty array", payload: "[]", wantErr: "nicht gefunden"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
				return tc.payload, nil
			})
			_, err := c.InspectContainer(ctx, "app-1")
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("InspectContainer err = %v, want substring %q", err, tc.wantErr)
			}
		})
	}

	// Short ID, nil Health, Entrypoint+Cmd, unexposed port + multi-binding ports, malformed env entries.
	payload := `[{
		"Id": "shortid",
		"Name": "/worker",
		"State": {"Status": "Exited"},
		"Config": {
			"Image": "busybox",
			"Entrypoint": ["/bin/sh", "-c"],
			"Cmd": ["echo ok"],
			"Env": [
				"NOEQUALS",
				"=EMPTYKEY",
				"PLAIN=value",
				"CONN=redis://:secret@cache:6379/0",
				"CERT_DATA=public-label",
				"RAW=-----BEGIN RSA PRIVATE KEY-----"
			]
		},
		"NetworkSettings": {
			"Ports": {
				"9000/tcp": [],
				"80/tcp": [
					{"HostIp": "0.0.0.0", "HostPort": "8080"},
					{"HostIp": "::", "HostPort": "8080"}
				]
			},
			"Networks": {}
		}
	}]`
	c := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		return payload, nil
	})
	ins, err := c.InspectContainer(ctx, "worker")
	if err != nil {
		t.Fatalf("InspectContainer failed: %v", err)
	}
	if ins.ID != "shortid" || ins.State != "exited" || ins.Health != "" {
		t.Errorf("unexpected inspect metadata: %+v", ins)
	}
	wantCmd := []string{"/bin/sh", "-c", "echo ok"}
	if !reflect.DeepEqual(ins.Command, wantCmd) {
		t.Errorf("Command = %v, want %v", ins.Command, wantCmd)
	}
	if _, exists := ins.Env["NOEQUALS"]; exists {
		t.Error("expected env entry without '=' to be skipped")
	}
	if _, exists := ins.Env[""]; exists {
		t.Error("expected env entry with empty key to be skipped")
	}
	if ins.Env["PLAIN"] != "value" {
		t.Errorf("PLAIN env = %q, want %q", ins.Env["PLAIN"], "value")
	}
	for _, k := range []string{"CONN", "CERT_DATA", "RAW"} {
		if ins.Env[k] != "[REDACTED]" {
			t.Errorf("env %q = %q, want [REDACTED]", k, ins.Env[k])
		}
	}
	if len(ins.Ports) != 3 || ins.Ports[0].ContainerPort != "80/tcp" || ins.Ports[2].ContainerPort != "9000/tcp" || ins.Ports[2].HostPort != "" {
		t.Errorf("unexpected sorted/empty-binding ports: %+v", ins.Ports)
	}
}

func TestContainerStats_EdgeCases(t *testing.T) {
	ctx := context.Background()

	if _, err := NewClientWithRunner(nil).ContainerStats(ctx, "-bad"); err == nil {
		t.Error("expected validation error for bad container ID")
	}

	errClient := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		return "", errors.New("stats boom")
	})
	if _, err := errClient.ContainerStats(ctx, "app-1"); err == nil {
		t.Error("expected runner error from ContainerStats")
	}

	emptyClient := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		return "\n   \nbad\tline\tonly\t4\n", nil
	})
	if _, err := emptyClient.ContainerStats(ctx, "app-1"); err == nil || !strings.Contains(err.Error(), "Keine Container-Statistiken") {
		t.Errorf("expected empty-stats error, got %v", err)
	}

	partialClient := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		return "\nbad\tshort\n123abc\t/api\t0.5%\t10MiB / 1GiB\t1.0%\t<no value>\r\n", nil
	})
	st, err := partialClient.ContainerStats(ctx, "api")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if st.ID != "123abc" || st.Name != "api" || st.NetIO != "" || st.BlockIO != "" || st.PIDs != "" {
		t.Errorf("unexpected partial stats: %+v", st)
	}
}

func TestValidateExecCommandAndContainerID_EdgeCases(t *testing.T) {
	tooMany := make([]string, maxExecArgs+1)
	for i := range tooMany {
		tooMany[i] = "arg"
	}
	if _, err := validateExecCommand(tooMany); err == nil {
		t.Error("expected error when exec command exceeds maxExecArgs")
	}
	if _, err := validateExecCommand([]string{`C:\tools\bash`, "--interactive", "-c", "ls"}); err == nil {
		t.Error("expected error for --interactive shell flag")
	}
	if _, err := validateExecCommand([]string{"sh", "-c", ":(){ :|:& };:"}); err == nil {
		t.Error("expected error for fork bomb pattern")
	}
	if _, err := validateExecCommand([]string{"sh", "-c", "rm -rf /*"}); err == nil {
		t.Error("expected error for rm -rf /*")
	}
	if _, err := validateExecCommand([]string{"grep", "-i", "needle", "file"}); err != nil {
		t.Errorf("non-shell -i flag should be allowed: %v", err)
	}

	if err := validateContainerID(strings.Repeat("a", 129)); err == nil {
		t.Error("expected error for container ID longer than 128 chars")
	}
}

func TestComposeFilenameAndYAMLParsing_EdgeCases(t *testing.T) {
	if isComposeFilename("") || isComposeFilename("docker-compose..yml") || isComposeFilename("config.yaml") {
		t.Error("expected invalid compose filenames to be rejected")
	}
	if got := composeFileVariant("config.yaml"); got != "" {
		t.Errorf("composeFileVariant(non-compose) = %q, want empty", got)
	}
	if got := composeFileVariant("compose.staging.yaml"); got != "staging" {
		t.Errorf("composeFileVariant(staging) = %q, want %q", got, "staging")
	}
	if !shouldSkipScanDir("") {
		t.Error("expected empty dir name to be skipped")
	}
	if got := resolveLayerPath("", "   "); got != "" {
		t.Errorf("resolveLayerPath(empty) = %q, want empty", got)
	}
	if got := resolveLayerRoot("", "missing", nil); got != "" {
		t.Errorf("resolveLayerRoot(missing) = %q, want empty", got)
	}
	if isStrictlyWithinDir("/a/b", "/a/b") {
		t.Error("expected target equal to root not to be strictly within root")
	}

	// Nonexistent compose file returns empty results cleanly.
	if name, svcs := parseComposeFile(filepath.Join(t.TempDir(), "missing.yml")); name != "" || len(svcs) != 0 {
		t.Errorf("parseComposeFile(missing) = (%q, %v), want empty", name, svcs)
	}

	// Exercise quoted keys, escaped quotes, comments, sequences, merge keys, inline services mapping, and indent drop.
	dir := t.TempDir()
	fpath := filepath.Join(dir, "docker-compose.yml")
	content := strings.Join([]string{
		"---",
		"# comment",
		"notamappingline",
		`name: "demo#app" # inline comment`,
		"services: {} # inline mapping ignored",
		"services:",
		"  - sequence-item-ignored",
		"    <<: *defaults",
		"    api:",
		"      image: alpine",
		"    api:",
		"      image: duplicate",
		`    "web\"edge":`,
		"      image: caddy",
		"  networks:",
		"    default: {}",
		"...",
	}, "\n")
	if err := os.WriteFile(fpath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	proj, svcs := parseComposeFile(fpath)
	if proj != "demo#app" {
		t.Errorf("projectName = %q, want %q", proj, "demo#app")
	}
	wantSvcs := []string{"api", `web\"edge`}
	if !reflect.DeepEqual(svcs, wantSvcs) {
		t.Errorf("services = %v, want %v", svcs, wantSvcs)
	}

	// splitYAMLMappingLine edge cases.
	badMappings := []string{"", "- a: b", `"unclosed: val`, `"no-colon" val`, `"nospace":val`, "#hash: val", ": val", "http://host"}
	for _, line := range badMappings {
		if _, _, ok := splitYAMLMappingLine(line); ok {
			t.Errorf("splitYAMLMappingLine(%q) unexpectedly succeeded", line)
		}
	}

	// stripYAMLInlineComment & parseYAMLScalarValue edge cases.
	if got := stripYAMLInlineComment(""); got != "" {
		t.Errorf("stripYAMLInlineComment(empty) = %q", got)
	}
	if got := stripYAMLInlineComment("# full comment"); got != "" {
		t.Errorf("stripYAMLInlineComment(full comment) = %q", got)
	}
	if got := stripYAMLInlineComment("foo#bar\t# real"); got != "foo#bar" {
		t.Errorf("stripYAMLInlineComment(tab comment) = %q, want %q", got, "foo#bar")
	}
	if got := stripYAMLInlineComment(`'a # b' # c`); got != `'a # b'` {
		t.Errorf("stripYAMLInlineComment(quoted hash) = %q, want %q", got, `'a # b'`)
	}
	if got := parseYAMLScalarValue(`'  my-stack  ' # comment`); got != "my-stack" {
		t.Errorf("parseYAMLScalarValue = %q, want %q", got, "my-stack")
	}
}

func TestDiscoverAndValidateCompose_EdgeCases(t *testing.T) {
	wsDir := t.TempDir()
	// Directory named like a compose file should be ignored by discovery and rejected by validation.
	dirNamedCompose := filepath.Join(wsDir, "docker-compose.yml")
	if err := os.Mkdir(dirNamedCompose, 0o755); err != nil {
		t.Fatal(err)
	}
	// Real compose file + symlink duplicate inside workspace + relative layer with ID-only name.
	subDir := filepath.Join(wsDir, "app")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	overrideFile := filepath.Join(subDir, "docker-compose.override.yml")
	if err := os.WriteFile(overrideFile, []byte("services:\n  svc:\n    image: alpine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dupDir := filepath.Join(wsDir, "zzz")
	if err := os.MkdirAll(dupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dupLink := filepath.Join(dupDir, "compose.dup.yml")
	if err := os.Symlink(overrideFile, dupLink); err != nil {
		t.Fatal(err)
	}
	// Ignored dir should not be scanned.
	nmDir := filepath.Join(wsDir, "node_modules")
	if err := os.MkdirAll(nmDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nmDir, "docker-compose.yml"), []byte("services:\n  skip:\n    image: alpine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Protected .git compose file reached via symlink inside workspace.
	gitDir := filepath.Join(wsDir, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitCompose := filepath.Join(gitDir, "docker-compose.yml")
	if err := os.WriteFile(gitCompose, []byte("services:\n  x:\n    image: alpine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitLink := filepath.Join(wsDir, "compose.git.yml")
	if err := os.Symlink(gitCompose, gitLink); err != nil {
		t.Fatal(err)
	}

	ws := config.Workspace{
		ID:   "ws-edge",
		Path: wsDir,
		Layers: []config.LayerConfig{
			{ID: "empty-path", Path: "   "},
			{ID: "layer-app", Name: "", Path: "app"},
			{ID: "dup-root", Name: "Dup", Path: wsDir},
			{ID: "missing-layer", Name: "Missing", Path: filepath.Join(wsDir, "does-not-exist")},
		},
	}

	stacks := NewClientWithRunner(nil).DiscoverComposeStacks(ws)
	foundOverride := false
	for _, st := range stacks {
		if strings.Contains(st.FilePath, "node_modules") {
			t.Errorf("should skip node_modules, discovered %s", st.FilePath)
		}
		if st.FilePath == gitLink || strings.Contains(st.FilePath, ".git") {
			t.Errorf("should skip protected symlink target, discovered %s", st.FilePath)
		}
		if st.FilePath == overrideFile {
			foundOverride = true
			if st.LayerName != "layer-app" || st.Name != "layer-app (override)" {
				t.Errorf("unexpected layer fallback naming: %+v", st)
			}
		}
		if st.FilePath == dupLink {
			t.Errorf("expected duplicate symlink %s to be deduplicated", dupLink)
		}
	}
	if !foundOverride {
		t.Fatalf("expected override stack %s to be discovered (got %+v)", overrideFile, stacks)
	}

	// Root compose variant naming with ws.Name empty vs set.
	rootVarDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootVarDir, "compose.dev.yml"), []byte("services:\n  dev:\n    image: alpine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rootVarStacks := NewClientWithRunner(nil).DiscoverComposeStacks(config.Workspace{Path: rootVarDir})
	if len(rootVarStacks) != 1 || rootVarStacks[0].Name != filepath.Base(rootVarDir)+" (dev)" {
		t.Errorf("unexpected root variant stack naming: %+v", rootVarStacks)
	}

	// validateWorkspaceComposeFile edge cases.
	if _, err := validateWorkspaceComposeFile(config.Workspace{}, "docker-compose.yml"); err == nil {
		t.Error("expected error when no workspace roots configured")
	}
	if _, err := validateWorkspaceComposeFile(config.Workspace{
		Layers: []config.LayerConfig{{ID: "l1", Path: wsDir}},
	}, "app/docker-compose.override.yml"); err == nil {
		t.Error("expected error for relative compose path without ws.Path")
	}
	if _, err := validateWorkspaceComposeFile(ws, "missing/docker-compose.yml"); err == nil {
		t.Error("expected error for missing compose file")
	}
	if _, err := validateWorkspaceComposeFile(ws, "docker-compose.yml"); err == nil {
		t.Error("expected error when compose path is a directory")
	}
	if _, err := validateWorkspaceComposeFile(ws, "compose.git.yml"); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for symlink to .git, got %v", err)
	}
	if _, err := validateWorkspaceComposeFile(ws, "does-not-exist/docker-compose.yml"); err == nil {
		t.Error("expected error for missing file under missing layer")
	}
}
