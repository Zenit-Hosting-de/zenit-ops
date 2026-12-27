package handoff

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestWriteRepoHandoffRejectsSymlinkEscapes(t *testing.T) {
	t.Run("symlinked .agent pointing outside repo is rejected", func(t *testing.T) {
		dataDir := t.TempDir()
		repoDir := t.TempDir()
		outsideDir := t.TempDir()

		if err := os.Symlink(outsideDir, filepath.Join(repoDir, config.AgentDirName)); err != nil {
			t.Fatalf("Symlink .agent: %v", err)
		}

		store, err := NewStore(dataDir)
		if err != nil {
			t.Fatalf("NewStore: %v", err)
		}
		_, err = store.Create(CreateInput{
			WorkspaceID:       "ws-symlink-agent",
			RepoPath:          repoDir,
			Title:             "Blocked",
			SyncToRepoHandoff: true,
		})
		if err == nil {
			t.Fatalf("expected error for symlinked .agent pointing outside repo")
		}
		if _, statErr := os.Stat(filepath.Join(outsideDir, "HANDOFF.md")); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("outside HANDOFF.md must not be created, stat err = %v", statErr)
		}
		if list, _ := store.List("ws-symlink-agent"); len(list) != 0 {
			t.Fatalf("expected no record persisted on rejected symlink write, got %d", len(list))
		}
	})

	t.Run("dangling symlinked .agent pointing outside repo is rejected", func(t *testing.T) {
		repoDir := t.TempDir()
		outsideMissing := filepath.Join(t.TempDir(), "does-not-exist")
		if err := os.Symlink(outsideMissing, filepath.Join(repoDir, config.AgentDirName)); err != nil {
			t.Fatalf("Symlink dangling .agent: %v", err)
		}
		if err := writeRepoHandoff(repoDir, "# blocked"); err == nil {
			t.Fatalf("expected error for dangling symlinked .agent")
		}
		if _, statErr := os.Stat(outsideMissing); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("dangling target must not be created, stat err = %v", statErr)
		}
	})

	t.Run("symlinked .agent pointing to repo root is rejected", func(t *testing.T) {
		repoDir := t.TempDir()
		if err := os.Symlink(".", filepath.Join(repoDir, config.AgentDirName)); err != nil {
			t.Fatalf("Symlink .agent -> .: %v", err)
		}
		if err := writeRepoHandoff(repoDir, "# blocked"); err == nil {
			t.Fatalf("expected error for .agent symlink pointing to repo root")
		}
	})

	t.Run("sibling prefix collision is rejected", func(t *testing.T) {
		parent := t.TempDir()
		repoDir := filepath.Join(parent, "repo")
		evilDir := filepath.Join(parent, "repo-evil")
		if err := os.MkdirAll(repoDir, 0o755); err != nil {
			t.Fatalf("MkdirAll repoDir: %v", err)
		}
		if err := os.MkdirAll(evilDir, 0o755); err != nil {
			t.Fatalf("MkdirAll evilDir: %v", err)
		}
		if err := os.Symlink(evilDir, filepath.Join(repoDir, config.AgentDirName)); err != nil {
			t.Fatalf("Symlink .agent -> repo-evil: %v", err)
		}
		if err := writeRepoHandoff(repoDir, "# blocked"); err == nil {
			t.Fatalf("expected error for prefix-collision symlink escape")
		}
		if _, statErr := os.Stat(filepath.Join(evilDir, "HANDOFF.md")); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("repo-evil/HANDOFF.md must not be created, stat err = %v", statErr)
		}
	})

	t.Run("symlinked .agent pointing to protected .git dir is rejected", func(t *testing.T) {
		repoDir := t.TempDir()
		gitDir := filepath.Join(repoDir, ".git")
		if err := os.MkdirAll(gitDir, 0o755); err != nil {
			t.Fatalf("MkdirAll .git: %v", err)
		}
		if err := os.Symlink(gitDir, filepath.Join(repoDir, config.AgentDirName)); err != nil {
			t.Fatalf("Symlink .agent -> .git: %v", err)
		}
		if err := writeRepoHandoff(repoDir, "# blocked"); !errors.Is(err, config.ErrProtectedPath) {
			t.Fatalf("expected ErrProtectedPath, got %v", err)
		}
	})

	t.Run("symlinked repoPath pointing to protected dir is rejected", func(t *testing.T) {
		parent := t.TempDir()
		gitDir := filepath.Join(parent, ".git")
		if err := os.MkdirAll(gitDir, 0o755); err != nil {
			t.Fatalf("MkdirAll .git: %v", err)
		}
		repoLink := filepath.Join(parent, "safe-name")
		if err := os.Symlink(gitDir, repoLink); err != nil {
			t.Fatalf("Symlink repoLink: %v", err)
		}
		if err := writeRepoHandoff(repoLink, "# blocked"); !errors.Is(err, config.ErrProtectedPath) {
			t.Fatalf("expected ErrProtectedPath, got %v", err)
		}
	})

	t.Run("symlinked HANDOFF.md pointing outside repo is rejected", func(t *testing.T) {
		repoDir := t.TempDir()
		agentDir := filepath.Join(repoDir, config.AgentDirName)
		if err := os.MkdirAll(agentDir, 0o755); err != nil {
			t.Fatalf("MkdirAll agentDir: %v", err)
		}
		outsideFile := filepath.Join(t.TempDir(), "secret.md")
		if err := os.WriteFile(outsideFile, []byte("original"), 0o600); err != nil {
			t.Fatalf("WriteFile outsideFile: %v", err)
		}
		if err := os.Symlink(outsideFile, filepath.Join(agentDir, "HANDOFF.md")); err != nil {
			t.Fatalf("Symlink HANDOFF.md: %v", err)
		}
		if err := writeRepoHandoff(repoDir, "# overwrite"); err == nil {
			t.Fatalf("expected error for symlinked HANDOFF.md pointing outside repo")
		}
		got, err := os.ReadFile(outsideFile)
		if err != nil {
			t.Fatalf("ReadFile outsideFile: %v", err)
		}
		if string(got) != "original" {
			t.Fatalf("outside file was modified: got %q", string(got))
		}
	})

	t.Run("dangling symlinked HANDOFF.md pointing outside repo is rejected", func(t *testing.T) {
		repoDir := t.TempDir()
		agentDir := filepath.Join(repoDir, config.AgentDirName)
		if err := os.MkdirAll(agentDir, 0o755); err != nil {
			t.Fatalf("MkdirAll agentDir: %v", err)
		}
		outsideMissing := filepath.Join(t.TempDir(), "missing.md")
		if err := os.Symlink(outsideMissing, filepath.Join(agentDir, "HANDOFF.md")); err != nil {
			t.Fatalf("Symlink dangling HANDOFF.md: %v", err)
		}
		if err := writeRepoHandoff(repoDir, "# overwrite"); err == nil {
			t.Fatalf("expected error for dangling symlinked HANDOFF.md")
		}
		if _, statErr := os.Stat(outsideMissing); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("dangling target must not be created, stat err = %v", statErr)
		}
	})

	t.Run("symlinked HANDOFF.md pointing to protected file is rejected", func(t *testing.T) {
		repoDir := t.TempDir()
		agentDir := filepath.Join(repoDir, config.AgentDirName)
		gitDir := filepath.Join(repoDir, ".git")
		if err := os.MkdirAll(agentDir, 0o755); err != nil {
			t.Fatalf("MkdirAll agentDir: %v", err)
		}
		if err := os.MkdirAll(gitDir, 0o755); err != nil {
			t.Fatalf("MkdirAll .git: %v", err)
		}
		gitConfig := filepath.Join(gitDir, "config")
		if err := os.WriteFile(gitConfig, []byte("[core]\n"), 0o600); err != nil {
			t.Fatalf("WriteFile .git/config: %v", err)
		}
		if err := os.Symlink(gitConfig, filepath.Join(agentDir, "HANDOFF.md")); err != nil {
			t.Fatalf("Symlink HANDOFF.md -> .git/config: %v", err)
		}
		if err := writeRepoHandoff(repoDir, "# blocked"); !errors.Is(err, config.ErrProtectedPath) {
			t.Fatalf("expected ErrProtectedPath, got %v", err)
		}
	})

	t.Run("in-repo symlinked .agent is allowed", func(t *testing.T) {
		repoDir := t.TempDir()
		realAgentDir := filepath.Join(repoDir, "docs", "agent")
		if err := os.MkdirAll(realAgentDir, 0o755); err != nil {
			t.Fatalf("MkdirAll realAgentDir: %v", err)
		}
		if err := os.Symlink(realAgentDir, filepath.Join(repoDir, config.AgentDirName)); err != nil {
			t.Fatalf("Symlink in-repo .agent: %v", err)
		}
		if err := writeRepoHandoff(repoDir, "# valid in-repo"); err != nil {
			t.Fatalf("writeRepoHandoff failed for in-repo symlinked .agent: %v", err)
		}
		got, err := os.ReadFile(filepath.Join(realAgentDir, "HANDOFF.md"))
		if err != nil {
			t.Fatalf("ReadFile real HANDOFF.md: %v", err)
		}
		if string(got) != "# valid in-repo" {
			t.Fatalf("unexpected content: %q", string(got))
		}
	})

	t.Run("in-repo symlinked HANDOFF.md is allowed and replaced atomically", func(t *testing.T) {
		repoDir := t.TempDir()
		agentDir := filepath.Join(repoDir, config.AgentDirName)
		if err := os.MkdirAll(agentDir, 0o755); err != nil {
			t.Fatalf("MkdirAll agentDir: %v", err)
		}
		inRepoTarget := filepath.Join(repoDir, "NOTES.md")
		if err := os.WriteFile(inRepoTarget, []byte("keep-notes"), 0o644); err != nil {
			t.Fatalf("WriteFile NOTES.md: %v", err)
		}
		handoffPath := filepath.Join(agentDir, "HANDOFF.md")
		if err := os.Symlink(inRepoTarget, handoffPath); err != nil {
			t.Fatalf("Symlink HANDOFF.md -> NOTES.md: %v", err)
		}
		if err := writeRepoHandoff(repoDir, "# atomic replacement"); err != nil {
			t.Fatalf("writeRepoHandoff failed for in-repo symlinked HANDOFF.md: %v", err)
		}
		got, err := os.ReadFile(handoffPath)
		if err != nil {
			t.Fatalf("ReadFile HANDOFF.md: %v", err)
		}
		if string(got) != "# atomic replacement" {
			t.Fatalf("unexpected HANDOFF.md content: %q", string(got))
		}
		notes, err := os.ReadFile(inRepoTarget)
		if err != nil {
			t.Fatalf("ReadFile NOTES.md: %v", err)
		}
		if string(notes) != "keep-notes" {
			t.Fatalf("NOTES.md should remain untouched via atomic rename, got %q", string(notes))
		}
	})
}

func TestAtomicWritePermissionsAndNoTempFiles(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()

	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	rec, err := store.Create(CreateInput{
		WorkspaceID:       "ws-atomic",
		RepoPath:          repoDir,
		Title:             "Atomic Durability",
		Summary:           "Uses fsutil.WriteFileAtomicWithDir.",
		SyncToRepoHandoff: true,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	handoffPath := filepath.Join(repoDir, config.AgentDirName, "HANDOFF.md")
	hi, err := os.Stat(handoffPath)
	if err != nil {
		t.Fatalf("Stat HANDOFF.md: %v", err)
	}
	if perm := hi.Mode().Perm(); perm != 0o644 {
		t.Errorf("HANDOFF.md perms = %o, want 0644", perm)
	}
	md, err := os.ReadFile(handoffPath)
	if err != nil {
		t.Fatalf("ReadFile HANDOFF.md: %v", err)
	}
	if string(md) != rec.Markdown {
		t.Errorf("HANDOFF.md mismatch")
	}

	wsFile := filepath.Join(dataDir, "handoffs", "ws-atomic.json")
	wi, err := os.Stat(wsFile)
	if err != nil {
		t.Fatalf("Stat ws-atomic.json: %v", err)
	}
	if perm := wi.Mode().Perm(); perm != 0o600 {
		t.Errorf("ws-atomic.json perms = %o, want 0600", perm)
	}

	for _, dir := range []string{filepath.Join(repoDir, config.AgentDirName), filepath.Join(dataDir, "handoffs")} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("ReadDir %s: %v", dir, err)
		}
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".tmp") {
				t.Errorf("unexpected leftover temp file %s in %s", entry.Name(), dir)
			}
		}
	}
}

func TestLoadAllSkipsDotfilesAndInvalidWorkspaceIDs(t *testing.T) {
	dataDir := t.TempDir()
	handoffsDir := filepath.Join(dataDir, "handoffs")
	if err := os.MkdirAll(handoffsDir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	// All of these filenames must be skipped even though they contain invalid JSON.
	skipped := []string{
		".hidden.json",
		".json",
		"..json",
		"...json",
		"   .json",
		" ws-padded .json",
	}
	for _, name := range skipped {
		if err := os.WriteFile(filepath.Join(handoffsDir, name), []byte("{corrupt"), 0o600); err != nil {
			t.Fatalf("WriteFile %q: %v", name, err)
		}
	}

	// Valid workspace file must still load normally.
	if err := os.WriteFile(filepath.Join(handoffsDir, "ws-valid.json"), []byte(`[{"id":"ho-1","workspaceId":"ws-valid","title":"OK","summary":"ok"}]`), 0o600); err != nil {
		t.Fatalf("WriteFile ws-valid.json: %v", err)
	}

	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore failed on skipped dotfiles/invalid IDs: %v", err)
	}
	if len(store.byWS) != 1 {
		t.Fatalf("expected only ws-valid loaded, got %d workspaces: %v", len(store.byWS), store.byWS)
	}
	list, err := store.List("ws-valid")
	if err != nil || len(list) != 1 || list[0].ID != "ho-1" {
		t.Fatalf("expected ws-valid record ho-1, got list=%+v err=%v", list, err)
	}
}
