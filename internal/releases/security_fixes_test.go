package releases

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestBuildCompareURLSecurityValidation(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		baseURL  string
		fullPath string
		fromTag  string
		toTag    string
		want     string
	}{
		{
			name:     "rejects file scheme",
			provider: "github",
			baseURL:  "file:///etc/passwd",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects uppercase FILE scheme",
			provider: "github",
			baseURL:  "FILE://github.com/etc/passwd",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects opaque data scheme",
			provider: "github",
			baseURL:  "data:text/html,<script>alert(1)</script>",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects data scheme with slashes",
			provider: "github",
			baseURL:  "data://text/html,payload",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects javascript scheme",
			provider: "github",
			baseURL:  "javascript:alert(1)",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects javascript scheme with slashes",
			provider: "github",
			baseURL:  "javascript://github.com/%0aalert(1)",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects ftp scheme",
			provider: "github",
			baseURL:  "ftp://github.com",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects protocol-relative baseURL",
			provider: "github",
			baseURL:  "//evil.example.com",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects empty host",
			provider: "github",
			baseURL:  "https://",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects empty hostname with port",
			provider: "github",
			baseURL:  "https://:8443",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects userinfo in baseURL",
			provider: "github",
			baseURL:  "https://user:pass@github.com",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects query in baseURL",
			provider: "github",
			baseURL:  "https://github.com?foo=bar",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects fragment in baseURL",
			provider: "github",
			baseURL:  "https://github.com#frag",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects whitespace in baseURL",
			provider: "github",
			baseURL:  "https://github.com extra",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "does not infer provider from path segment",
			provider: "",
			baseURL:  "https://evil.example.com/github",
			fullPath: "org/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects dot-dot traversal in repoPath",
			provider: "github",
			baseURL:  "https://github.com",
			fullPath: "org/../other/repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects dot-dot anywhere in repoPath",
			provider: "github",
			baseURL:  "https://github.com",
			fullPath: "org/repo..name",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects query in repoPath",
			provider: "github",
			baseURL:  "https://github.com",
			fullPath: "org/repo?admin=1",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects fragment in repoPath",
			provider: "github",
			baseURL:  "https://github.com",
			fullPath: "org/repo#section",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects space in repoPath",
			provider: "github",
			baseURL:  "https://github.com",
			fullPath: "org/my repo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects tab in repoPath",
			provider: "github",
			baseURL:  "https://github.com",
			fullPath: "org/my\trepo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects newline in repoPath",
			provider: "github",
			baseURL:  "https://github.com",
			fullPath: "org/my\nrepo",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "rejects backslash in repoPath",
			provider: "github",
			baseURL:  "https://github.com",
			fullPath: `org\repo`,
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "",
		},
		{
			name:     "allows valid http self-hosted url with port",
			provider: "gitlab",
			baseURL:  "http://git.internal:8080/",
			fullPath: "platform/app",
			fromTag:  "v1.0.0",
			toTag:    "v1.1.0",
			want:     "http://git.internal:8080/platform/app/-/compare/v1.0.0...v1.1.0",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := BuildCompareURL(tc.provider, tc.baseURL, tc.fullPath, tc.fromTag, tc.toTag); got != tc.want {
				t.Fatalf("BuildCompareURL(%q, %q, %q) = %q, want %q", tc.provider, tc.baseURL, tc.fullPath, got, tc.want)
			}
		})
	}
}

func TestServiceChecklistSliceIsolation(t *testing.T) {
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repoDir := t.TempDir()

	callerItems := []ChecklistItem{{ID: "tests", Label: "Tests green", Done: true}}
	returned, err := svc.UpdateChecklist("ws-iso", callerItems)
	if err != nil {
		t.Fatal(err)
	}

	// Mutate both the caller's input slice and the returned slice.
	callerItems[0].Done = false
	callerItems[0].Label = "mutated-input"
	returned[0].Done = false
	returned[0].Label = "mutated-return"

	plan1, err := svc.Plan(context.Background(), "ws-iso", "App", repoDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan1.Checklist) != 1 || !plan1.Checklist[0].Done || plan1.Checklist[0].Label != "Tests green" {
		t.Fatalf("stored checklist mutated via UpdateChecklist slice aliasing: %+v", plan1.Checklist)
	}

	// Mutate the slice returned by Plan().
	plan1.Checklist[0].Done = false
	plan1.Checklist[0].Label = "mutated-plan"

	plan2, err := svc.Plan(context.Background(), "ws-iso", "App", repoDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan2.Checklist) != 1 || !plan2.Checklist[0].Done || plan2.Checklist[0].Label != "Tests green" {
		t.Fatalf("stored checklist mutated via Plan slice aliasing: %+v", plan2.Checklist)
	}
}

func TestNewServiceRejectsAndPreservesCorruptOrOversizedStore(t *testing.T) {
	t.Run("missing releases.json succeeds", func(t *testing.T) {
		svc, err := NewService(t.TempDir())
		if err != nil || svc == nil {
			t.Fatalf("expected NewService to succeed on missing store, svc=%v err=%v", svc, err)
		}
	})

	t.Run("corrupt releases.json returns error and is preserved", func(t *testing.T) {
		dir := t.TempDir()
		storePath := filepath.Join(dir, "releases.json")
		corrupt := []byte("{not-valid-json")
		if err := os.WriteFile(storePath, corrupt, 0o600); err != nil {
			t.Fatal(err)
		}

		svc, err := NewService(dir)
		if err == nil || svc != nil {
			t.Fatalf("expected error and nil service for corrupt releases.json, got svc=%v err=%v", svc, err)
		}

		after, readErr := os.ReadFile(storePath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if string(after) != string(corrupt) {
			t.Fatalf("corrupt releases.json was altered: got %q, want %q", string(after), string(corrupt))
		}
	})

	t.Run("directory at releases.json returns error", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "releases.json"), 0o755); err != nil {
			t.Fatal(err)
		}
		if svc, err := NewService(dir); err == nil || svc != nil {
			t.Fatalf("expected error for directory store path, got svc=%v err=%v", svc, err)
		}
	})

	t.Run("oversized releases.json returns error", func(t *testing.T) {
		dir := t.TempDir()
		storePath := filepath.Join(dir, "releases.json")
		f, err := os.Create(storePath)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(maxReleasesStoreBytes + 1); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		_ = f.Close()

		svc, err := NewService(dir)
		if err == nil || svc != nil {
			t.Fatalf("expected error for oversized releases.json, got svc=%v err=%v", svc, err)
		}
		if !strings.Contains(err.Error(), "max size") {
			t.Fatalf("expected max size error, got %v", err)
		}
	})
}

func TestResolveSafeChangelogPathProtectedAndRealTarget(t *testing.T) {
	t.Run("rejects protected repo root directly", func(t *testing.T) {
		base := t.TempDir()
		for _, name := range []string{".ssh", ".git", ".zenit-ops"} {
			protectedDir := filepath.Join(base, name)
			if err := os.Mkdir(protectedDir, 0o700); err != nil {
				t.Fatal(err)
			}
			if _, err := resolveSafeChangelogPath(protectedDir, true); !errors.Is(err, config.ErrProtectedPath) {
				t.Fatalf("expected ErrProtectedPath for %s, got %v", name, err)
			}
			if _, err := PrependChangelogFile(protectedDir, "v1.0.0", "## v1.0.0\n- x"); !errors.Is(err, config.ErrProtectedPath) {
				t.Fatalf("expected PrependChangelogFile ErrProtectedPath for %s, got %v", name, err)
			}
			if content, exists := ReadExistingChangelog(protectedDir, 1024); exists || content != "" {
				t.Fatalf("expected ReadExistingChangelog rejection for %s, got (%q, %v)", name, content, exists)
			}
		}
	})

	t.Run("rejects symlink pointing to protected repo root", func(t *testing.T) {
		base := t.TempDir()
		protectedDir := filepath.Join(base, ".zenit-ops")
		if err := os.Mkdir(protectedDir, 0o700); err != nil {
			t.Fatal(err)
		}
		linkDir := filepath.Join(base, "safe-looking-repo")
		if err := os.Symlink(protectedDir, linkDir); err != nil {
			t.Fatal(err)
		}

		if _, err := resolveSafeChangelogPath(linkDir, true); !errors.Is(err, config.ErrProtectedPath) {
			t.Fatalf("expected ErrProtectedPath for symlinked protected root, got %v", err)
		}
	})

	t.Run("rejects internal symlink to protected file", func(t *testing.T) {
		repoDir := t.TempDir()
		secretEnv := filepath.Join(repoDir, ".env")
		if err := os.WriteFile(secretEnv, []byte("TOKEN=secret\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(secretEnv, filepath.Join(repoDir, "CHANGELOG.md")); err != nil {
			t.Fatal(err)
		}

		if _, err := resolveSafeChangelogPath(repoDir, true); !errors.Is(err, config.ErrProtectedPath) {
			t.Fatalf("expected ErrProtectedPath for symlink to .env, got %v", err)
		}
		if content, exists := ReadExistingChangelog(repoDir, 1024); exists || content != "" {
			t.Fatalf("expected ReadExistingChangelog to refuse symlink to .env, got (%q, %v)", content, exists)
		}
	})

	t.Run("returns realTarget for valid internal symlink", func(t *testing.T) {
		repoDir := t.TempDir()
		realNotes := filepath.Join(repoDir, "NOTES.md")
		if err := os.WriteFile(realNotes, []byte("# Notes\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		changelogLink := filepath.Join(repoDir, "CHANGELOG.md")
		if err := os.Symlink(realNotes, changelogLink); err != nil {
			t.Fatal(err)
		}

		got, err := resolveSafeChangelogPath(repoDir, true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want, err := filepath.EvalSymlinks(realNotes)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("resolveSafeChangelogPath() = %q, want resolved realTarget %q", got, want)
		}
	})

	t.Run("PrependChangelogFile rejects oversized CHANGELOG.md", func(t *testing.T) {
		repoDir := t.TempDir()
		p := filepath.Join(repoDir, "CHANGELOG.md")
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(maxChangelogFileBytes + 1); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		_ = f.Close()

		if _, err := PrependChangelogFile(repoDir, "v1.0.0", "## v1.0.0\n- big"); err == nil {
			t.Fatal("expected error for oversized CHANGELOG.md")
		}
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() != maxChangelogFileBytes+1 {
			t.Fatalf("oversized CHANGELOG.md was modified: size=%d", info.Size())
		}
	})
}

func TestUpdateChecklistRollbackOnSaveError(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	initial := []ChecklistItem{{ID: "orig", Label: "Original", Done: true}}
	if _, err := svc.UpdateChecklist("ws-1", initial); err != nil {
		t.Fatal(err)
	}

	// Replace storePath with a non-empty directory so saveLocked fails.
	if err := os.Remove(svc.storePath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(svc.storePath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svc.storePath, "keep"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.UpdateChecklist("ws-1", []ChecklistItem{{ID: "new", Label: "New", Done: false}}); err == nil {
		t.Fatal("expected UpdateChecklist to fail when saveLocked fails")
	}

	plan, err := svc.Plan(context.Background(), "ws-1", "App", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Checklist) != 1 || plan.Checklist[0].ID != "orig" || !plan.Checklist[0].Done {
		t.Fatalf("expected rollback to original checklist after failed save, got %+v", plan.Checklist)
	}
}
