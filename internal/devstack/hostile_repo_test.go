package devstack

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// A cloned repo may contain symlinks such as package.json -> /dev/zero; reading them
// unbounded would exhaust daemon memory while merely listing services.
func TestDiscoverServices_DeviceSymlinksAreNotReadUnbounded(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs /dev/zero")
	}
	root := t.TempDir()
	for _, rel := range []string{
		"package.json", "go.mod", "Cargo.toml", "pyproject.toml", "requirements.txt", "Makefile", ".env",
		filepath.Join(".agent", "services.json"),
	} {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/dev/zero", p); err != nil {
			t.Fatal(err)
		}
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = DiscoverServices(config.Workspace{ID: "ws-zero", Path: root})
		_ = buildCommandEnv(root, root, nil)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("discovery did not finish on /dev/zero symlinks")
	}
}

// Chunks of an over-long line must not split a multi-byte rune ("é" is 2 bytes, the cap is even
// but the line starts with an odd ASCII byte).
func TestScanLogLinesKeepsRunesWhole(t *testing.T) {
	line := []byte("x" + strings.Repeat("é", maxLogLineBytes))
	for rest := line; len(rest) > 0; {
		adv, tok, err := scanLogLines(rest, len(rest) <= maxLogLineBytes)
		if err != nil || adv == 0 || adv != len(tok) || len(tok) > maxLogLineBytes || !utf8.Valid(tok) {
			t.Fatalf("chunk adv=%d len=%d valid=%v err=%v", adv, len(tok), utf8.Valid(tok), err)
		}
		rest = rest[adv:]
	}
}

// A chunk edge inside "ESC[31m" would leave a broken colour code at both chunk ends.
func TestScanLogLinesKeepsANSISequencesWhole(t *testing.T) {
	const sgr = "\x1b[38;5;196m"
	line := []byte(strings.Repeat("x", maxLogLineBytes-5) + sgr + strings.Repeat("y", maxLogLineBytes))
	adv, tok, err := scanLogLines(line, false)
	if err != nil || adv != maxLogLineBytes-5 || len(tok) != adv {
		t.Fatalf("first chunk adv=%d len=%d err=%v", adv, len(tok), err)
	}
	if adv, _, _ := scanLogLines([]byte(strings.Repeat("x", maxLogLineBytes-6)+"\x1b[1m"+strings.Repeat("y", 10)), false); adv != maxLogLineBytes {
		t.Fatalf("complete sequence before the edge moved the split to %d", adv)
	}
}

func TestDiscoverServicesWarnsOnOversizedPackageJSON(t *testing.T) {
	root := t.TempDir()
	big := `{"name":"x","scripts":{"dev":"vite"},"pad":"` + strings.Repeat("a", maxRepoFileBytes) + `"}`
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	_, warnings := DiscoverServicesWithWarnings(config.Workspace{ID: "ws", Path: root})
	if len(warnings) != 1 || !strings.Contains(warnings[0], "package.json") || !strings.Contains(warnings[0], "1 MiB") {
		t.Fatalf("warnings = %q", warnings)
	}
}

// One output line longer than the scanner limit must neither stop log capture nor
// leave the service blocked on a full stdout pipe.
func TestStart_OverlongOutputLineKeepsDrainingAndCapsLogText(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell tools")
	}
	mgr := NewManager(t.TempDir(), nil)
	t.Cleanup(mgr.StopAllGlobal)
	ws := config.Workspace{ID: "ws-long", Path: t.TempDir()}
	rt, err := mgr.SaveCustomService(ws, CreateServiceRequest{
		Name:    "long-line",
		Command: `head -c 1200000 /dev/zero | tr '\000' a; echo; echo tail-marker`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Start(ws, rt.Spec.ID); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(30 * time.Second)
	for {
		logs := mgr.Logs(ws.ID, rt.Spec.ID, 0)
		sawTail := false
		for _, l := range logs {
			if len(l.Text) > maxLogLineBytes {
				t.Fatalf("log line of %d bytes exceeds cap %d", len(l.Text), maxLogLineBytes)
			}
			if strings.TrimSpace(l.Text) == "tail-marker" {
				sawTail = true
			}
		}
		if sawTail {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("service output after an over-long line never arrived (%d log lines)", len(logs))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Stop racing with Start must not leave a newly started process untracked: a later
// Start would replace it and nothing would ever stop it again.
func TestConcurrentStartStop_NoUntrackedProcesses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX sleep")
	}
	mgr := NewManager(t.TempDir(), nil)
	ws := config.Workspace{ID: "ws-race", Path: t.TempDir()}
	rt, err := mgr.SaveCustomService(ws, CreateServiceRequest{Name: "sleeper", Command: "exec sleep 30"})
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	pids := map[int]bool{}
	for round := 0; round < 40; round++ {
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				if i%3 == 2 {
					_, _ = mgr.Stop(ws.ID, rt.Spec.ID)
					return
				}
				if r, err := mgr.Start(ws, rt.Spec.ID); err == nil && r.PID > 0 {
					mu.Lock()
					pids[r.PID] = true
					mu.Unlock()
				}
			}(i)
		}
		wg.Wait()
	}
	mgr.StopAllGlobal()

	deadline := time.Now().Add(3 * time.Second)
	for pid := range pids {
		for processAlive(pid) {
			if time.Now().After(deadline) {
				p, _ := os.FindProcess(pid)
				_ = p.Kill()
				t.Fatalf("process %d outlived StopAllGlobal (untracked after a Start/Stop race)", pid)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}
