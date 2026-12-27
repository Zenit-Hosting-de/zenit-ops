package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"weak"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
)

func TestHistorySecurityAtomicWritePermsAndNoTempFiles(t *testing.T) {
	dataDir := t.TempDir()
	r, _, _, _ := newTestRunnerDeps(t, dataDir)

	r.RecordJobHistory(Job{
		ID:          "sec-job-1",
		WorkspaceID: "ws-atomic",
		Status:      JobCompleted,
		TaskSummary: "Atomic save check",
		Prompt:      "hello world",
		FinishedAt:  time.Now().UTC(),
	})

	jobsDir := filepath.Join(dataDir, "jobs")
	target := filepath.Join(jobsDir, "ws-atomic.json")
	fileInfo, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat history file: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := fileInfo.Mode().Perm(); perm != 0o600 {
			t.Fatalf("expected history file mode 0600, got %04o", perm)
		}
		dirInfo, err := os.Stat(jobsDir)
		if err != nil {
			t.Fatalf("stat jobs dir: %v", err)
		}
		if perm := dirInfo.Mode().Perm(); perm != 0o700 {
			t.Fatalf("expected jobs dir mode 0700, got %04o", perm)
		}
	}

	entries, err := os.ReadDir(jobsDir)
	if err != nil {
		t.Fatalf("readdir jobs dir: %v", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatalf("unexpected leftover temp file: %s", entry.Name())
		}
	}

	r2, _, _, _ := newTestRunnerDeps(t, dataDir)
	got, ok := r2.GetHistoryJob("ws-atomic", "sec-job-1")
	if !ok || got.TaskSummary != "Atomic save check" {
		t.Fatalf("expected reloaded history job, got ok=%v job=%+v", ok, got)
	}
}

func TestHistorySecurityBoundedReadsAndSymlinkRejection(t *testing.T) {
	dataDir := t.TempDir()
	outsideDir := t.TempDir()
	jobsDir := filepath.Join(dataDir, "jobs")
	if err := os.MkdirAll(jobsDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// 1. Oversized sparse file (> maxJobHistoryFileBytes) must be ignored without reading it into memory.
	oversizedPath := filepath.Join(jobsDir, "ws-huge.json")
	f, err := os.Create(oversizedPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxJobHistoryFileBytes + 1); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	// 2. Symlink escaping jobsDir must be rejected by os.OpenInRoot.
	outsideFile := filepath.Join(outsideDir, "secret.json")
	payload, _ := json.Marshal([]Job{{ID: "outside-job", WorkspaceID: "ws-symlink", TaskSummary: "leaked"}})
	if err := os.WriteFile(outsideFile, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	symlinkPath := filepath.Join(jobsDir, "ws-symlink.json")
	if err := os.Symlink(outsideFile, symlinkPath); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	// 3. Legacy file on disk with unredacted secrets must be redacted when loaded.
	legacyPayload, _ := json.Marshal([]Job{{
		ID:          "legacy-1",
		WorkspaceID: "ws-legacy",
		TaskSummary: "token ghp_legacySecretToken9999",
		Error:       "connect postgres://admin:legacyDbPass@db.internal:5432/app failed",
	}})
	if err := os.WriteFile(filepath.Join(jobsDir, "ws-legacy.json"), legacyPayload, 0o600); err != nil {
		t.Fatal(err)
	}

	// 4. Directory named <ws>.json must be ignored cleanly.
	if err := os.Mkdir(filepath.Join(jobsDir, "ws-dir.json"), 0o700); err != nil {
		t.Fatal(err)
	}

	store := newJobHistoryStore(jobsDir)
	if got := store.list("ws-huge", 10); len(got) != 0 {
		t.Fatalf("expected oversized history file to be rejected, got %+v", got)
	}
	if got := store.list("ws-symlink", 10); len(got) != 0 {
		t.Fatalf("expected symlink escape outside jobsDir to be rejected, got %+v", got)
	}
	if got := store.list("ws-dir", 10); len(got) != 0 {
		t.Fatalf("expected directory entry to be ignored, got %+v", got)
	}

	legacy := store.list("ws-legacy", 10)
	if len(legacy) != 1 {
		t.Fatalf("expected 1 legacy job, got %d", len(legacy))
	}
	if strings.Contains(legacy[0].TaskSummary, "ghp_legacySecretToken9999") ||
		strings.Contains(legacy[0].Error, "legacyDbPass") ||
		!strings.Contains(legacy[0].TaskSummary, historyRedactedPlaceholder) ||
		!strings.Contains(legacy[0].Error, historyRedactedPlaceholder) {
		t.Fatalf("expected legacy loaded job secrets redacted, got %+v", legacy[0])
	}
}

func TestHistorySecurityWorkspaceIDValidation(t *testing.T) {
	dataDir := t.TempDir()
	jobsDir := filepath.Join(dataDir, "jobs")
	if err := os.MkdirAll(jobsDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// Seed a dotfile that must never be loaded via workspace ID validation.
	dotPayload, _ := json.Marshal([]Job{{ID: "dot-job", WorkspaceID: ".hidden"}})
	if err := os.WriteFile(filepath.Join(jobsDir, ".hidden.json"), dotPayload, 0o600); err != nil {
		t.Fatal(err)
	}

	invalidIDs := []string{
		"",
		"   ",
		".",
		"..",
		".hidden",
		".ws-alpha.json.123.tmp",
		"ws..evil",
		"a/b",
		`a\b`,
		"c:ws",
		"ws\x00bad",
		"ws space",
		strings.Repeat("a", maxHistoryWorkspaceIDLen+1),
	}

	r, _, _, _ := newTestRunnerDeps(t, dataDir)
	store := newJobHistoryStore(jobsDir)
	for _, bad := range invalidIDs {
		if _, ok := validateHistoryWorkspaceID(bad); ok {
			t.Errorf("validateHistoryWorkspaceID(%q) = true, want false", bad)
		}
		r.RecordJobHistory(Job{ID: "bad", WorkspaceID: bad, TaskSummary: "nope"})
		if got := r.JobHistory(bad, 10); len(got) != 0 {
			t.Errorf("JobHistory(%q) returned %+v, want empty", bad, got)
		}
		if _, ok := r.GetHistoryJob(bad, "bad"); ok {
			t.Errorf("GetHistoryJob(%q) returned hit, want false", bad)
		}
		store.record(bad, Job{ID: "bad", WorkspaceID: bad})
		if got := store.list(bad, 10); len(got) != 0 {
			t.Errorf("store.list(%q) returned %+v, want empty", bad, got)
		}
		if _, ok := store.get(bad, "bad"); ok {
			t.Errorf("store.get(%q) returned hit, want false", bad)
		}
		if err := store.saveWorkspaceLocked(bad, []Job{{ID: "bad"}}); err == nil {
			t.Errorf("saveWorkspaceLocked(%q) succeeded, want error", bad)
		}
	}

	store.mu.Lock()
	if len(store.byWS) != 0 || len(store.loaded) != 0 {
		store.mu.Unlock()
		t.Fatalf("expected invalid workspace IDs not to pollute store maps: byWS=%v loaded=%v", store.byWS, store.loaded)
	}
	store.mu.Unlock()

	for _, good := range []string{"ws-alpha", "ws_1.v2", strings.Repeat("a", maxHistoryWorkspaceIDLen)} {
		if got, ok := validateHistoryWorkspaceID(good); !ok || got != good {
			t.Errorf("validateHistoryWorkspaceID(%q) = (%q, %v), want valid", good, got, ok)
		}
	}
}

func TestHistorySecuritySecretRedaction(t *testing.T) {
	dataDir := t.TempDir()
	r, _, _, _ := newTestRunnerDeps(t, dataDir)

	pemClosed := "-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEAsecretdata\n-----END RSA PRIVATE KEY-----"
	pemOpen := "-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEsecret"
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.sigValueAbcdef12345"
	gcpKey := "AIza" + strings.Repeat("B", 35)
	boundarySecret := "sk-proj-BOUNDARYSECRET123456"

	secrets := []string{
		"ghp_superSecretGitHub1234",
		"github_pat_1234567890abcdef",
		"glpat-gitlabSecret12345",
		"xoxb-1234567890-abcdef",
		"sk-proj-secretOpenAI1234",
		"AKIAIOSFODNN7EXAMPLE",
		gcpKey,
		jwt,
		"secretdata",
		"b3BlbnNzaC1rZXktdjEsecret",
		"authHeaderTokenXYZ123",
		"standaloneBearerToken987654",
		"dbPassSecret!",
		"httpsPassSecret",
		"querySecretVal",
		"hunter2inline",
		"my-inline-api-key",
		"jsonSecretVal",
		"BOUNDARYSECRET",
	}

	r.RecordJobHistory(Job{
		ID:          "redact-1",
		WorkspaceID: "ws-redact",
		Status:      JobFailed,
		TaskSummary: "ghp_superSecretGitHub1234 github_pat_1234567890abcdef glpat-gitlabSecret12345 xoxb-1234567890-abcdef",
		Error: "Authorization: Bearer authHeaderTokenXYZ123 failed; Bearer standaloneBearerToken987654; " +
			"postgres://admin:dbPassSecret!@db.local:5432/app https://alice:httpsPassSecret@example.com " +
			"https://example.com/hook?api_key=querySecretVal&ok=1",
		Output: "sk-proj-secretOpenAI1234 AKIAIOSFODNN7EXAMPLE " + gcpKey + " " + jwt +
			" DB_PASSWORD=hunter2inline OPENAI_API_KEY=\"my-inline-api-key\" {\"client_secret\": \"jsonSecretVal\"}\n" + pemClosed,
		Prompt:    strings.Repeat("p", maxStoredPromptRunes-20) + " " + boundarySecret,
		RawPrompt: pemOpen,
	})

	rawBytes, err := os.ReadFile(filepath.Join(dataDir, "jobs", "ws-redact.json"))
	if err != nil {
		t.Fatalf("read persisted history: %v", err)
	}
	rawStr := string(rawBytes)
	for _, secret := range secrets {
		if strings.Contains(rawStr, secret) {
			t.Errorf("persisted history JSON leaked secret %q", secret)
		}
	}
	if !strings.Contains(rawStr, historyRedactedPlaceholder) {
		t.Errorf("expected %q placeholder in persisted history", historyRedactedPlaceholder)
	}

	hist := r.JobHistory("ws-redact", 10)
	if len(hist) != 1 {
		t.Fatalf("expected 1 history item, got %d", len(hist))
	}
	got := hist[0]
	if !strings.Contains(got.Error, "&ok=1") {
		t.Errorf("expected benign query param ok=1 preserved in Error, got %q", got.Error)
	}
	if strings.Contains(got.Prompt, "sk-proj") || !strings.Contains(got.Prompt, historyRedactedPlaceholder) {
		t.Errorf("expected boundary secret redacted before truncation in Prompt, got suffix %q", got.Prompt[max(0, len(got.Prompt)-40):])
	}
	for _, field := range []string{got.TaskSummary, got.Error, got.Output, got.Prompt, got.RawPrompt} {
		for _, secret := range secrets {
			if strings.Contains(field, secret) {
				t.Errorf("in-memory history job leaked secret %q in field %q", secret, field)
			}
		}
		if once := redactHistorySecrets(field); once != field {
			t.Errorf("redactHistorySecrets is not idempotent: before=%q after=%q", field, once)
		}
	}
}

func TestHistorySecurityWeakMapCleanupAndWorkspaceLockRelease(t *testing.T) {
	dataDir := t.TempDir()

	// SetHandoffStore(nil) on a fresh Runner must not allocate an entry in runnerHandoffStates.
	fresh, _, _, _ := newTestRunnerDeps(t, dataDir)
	freshKey := weak.Make(fresh)
	fresh.SetHandoffStore(nil)
	if _, ok := runnerHandoffStates.Load(freshKey); ok {
		t.Fatal("expected SetHandoffStore(nil) on fresh Runner not to retain handoff state")
	}

	// Ephemeral Runner entries in both global weak maps must be evicted after GC.
	createEphemeral := func() weak.Pointer[Runner] {
		r, _, _, _ := newTestRunnerDeps(t, dataDir)
		hStore, err := handoff.NewStore(dataDir)
		if err != nil {
			t.Fatalf("handoff.NewStore: %v", err)
		}
		r.RecordJobHistory(Job{ID: "ephem-1", WorkspaceID: "ws-ephem", Status: JobCompleted})
		r.SetHandoffStore(hStore)
		wk := weak.Make(r)
		if _, ok := runnerHistoryStores.Load(wk); !ok {
			t.Fatal("expected runnerHistoryStores entry while Runner is alive")
		}
		if _, ok := runnerHandoffStates.Load(wk); !ok {
			t.Fatal("expected runnerHandoffStates entry while Runner is alive")
		}
		runtime.KeepAlive(r)
		return wk
	}

	ephemKey := createEphemeral()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		runtime.Gosched()
		_, hasHist := runnerHistoryStores.Load(ephemKey)
		_, hasHandoff := runnerHandoffStates.Load(ephemKey)
		if !hasHist && !hasHandoff {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := runnerHistoryStores.Load(ephemKey); ok {
		t.Fatal("expected runnerHistoryStores entry for collected Runner to be evicted")
	}
	if _, ok := runnerHandoffStates.Load(ephemKey); ok {
		t.Fatal("expected runnerHandoffStates entry for collected Runner to be evicted")
	}

	// Verify refcounted workspace locks serialize concurrent callers and release map entries.
	state := &autoHandoffState{}
	var active atomic.Int32
	var maxActive atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock := state.lockWorkspace("ws-lock-test")
			cur := active.Add(1)
			for {
				prev := maxActive.Load()
				if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(2 * time.Millisecond)
			active.Add(-1)
			unlock()
		}()
	}
	wg.Wait()
	if maxActive.Load() != 1 {
		t.Fatalf("expected mutual exclusion for same workspace lock, maxActive=%d", maxActive.Load())
	}
	state.locksMu.Lock()
	remaining := len(state.wsLocks)
	state.locksMu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected wsLocks map drained after unlocks, remaining=%d", remaining)
	}
}
