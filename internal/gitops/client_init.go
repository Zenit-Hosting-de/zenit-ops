package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

// InitRepository initializes a new local Git repository with optional README, .gitignore,
// remote origin, and initial commit.
func InitRepository(ctx context.Context, req InitRepoRequest) (InitRepoResult, error) {
	parentDir, err := chgExpandHomeDir(req.ParentDir)
	if err != nil {
		return InitRepoResult{OK: false, Error: err.Error()}, err
	}
	if err := chgRejectProtectedPath(parentDir); err != nil {
		return InitRepoResult{OK: false, Error: err.Error()}, err
	}

	folderName := strings.TrimSpace(req.FolderName)
	if err := chgValidateFolderName(folderName); err != nil {
		return InitRepoResult{OK: false, Error: err.Error()}, err
	}

	branch := strings.TrimSpace(req.DefaultBranch)
	if branch == "" {
		branch = "main"
	}
	if err := chgValidateBranchName(branch); err != nil {
		return InitRepoResult{OK: false, Error: err.Error()}, err
	}

	gitignoreContent, hasGitignore, err := chgGitignoreTemplate(req.GitignoreKind)
	if err != nil {
		return InitRepoResult{OK: false, Error: err.Error()}, err
	}

	remoteURL := strings.TrimSpace(req.RemoteURL)
	if strings.HasPrefix(remoteURL, "-") {
		err := errors.New("invalid remote URL: cannot start with '-'")
		return InitRepoResult{OK: false, Error: err.Error()}, err
	}

	targetPath := filepath.Join(parentDir, folderName)
	if err := chgRejectProtectedPath(targetPath); err != nil {
		return InitRepoResult{OK: false, RepoPath: targetPath, Error: err.Error()}, err
	}
	if _, statErr := os.Stat(targetPath); statErr == nil {
		err := fmt.Errorf("target directory already exists: %s", targetPath)
		return InitRepoResult{OK: false, RepoPath: targetPath, Error: err.Error()}, err
	} else if !os.IsNotExist(statErr) {
		return InitRepoResult{OK: false, RepoPath: targetPath, Error: statErr.Error()}, statErr
	}

	if err := os.MkdirAll(targetPath, 0o755); err != nil {
		return InitRepoResult{OK: false, RepoPath: targetPath, Error: err.Error()}, err
	}

	ctx, unlock := LockRepo(ctx, targetPath)
	defer unlock()

	// Try modern `git init -b <branch>`, falling back to `git init` + `symbolic-ref`.
	if _, err := runGitMutating(ctx, targetPath, "init", "-b", branch); err != nil {
		if _, err2 := runGitMutating(ctx, targetPath, "init"); err2 != nil {
			return InitRepoResult{OK: false, RepoPath: targetPath, Error: err2.Error()}, err2
		}
		if _, err3 := runGitMutating(ctx, targetPath, "symbolic-ref", "HEAD", "refs/heads/"+branch); err3 != nil {
			return InitRepoResult{OK: false, RepoPath: targetPath, Error: err3.Error()}, err3
		}
	}

	if req.CreateReadme {
		readmeContent := fmt.Sprintf("# %s\n", folderName)
		if err := fsutil.WriteFileAtomic(filepath.Join(targetPath, "README.md"), []byte(readmeContent), 0o644); err != nil {
			return InitRepoResult{OK: false, RepoPath: targetPath, Branch: branch, Error: err.Error()}, err
		}
	}

	if hasGitignore {
		if err := fsutil.WriteFileAtomic(filepath.Join(targetPath, ".gitignore"), []byte(gitignoreContent), 0o644); err != nil {
			return InitRepoResult{OK: false, RepoPath: targetPath, Branch: branch, Error: err.Error()}, err
		}
	}

	if remoteURL != "" {
		if _, err := runGitMutating(ctx, targetPath, "remote", "add", "origin", remoteURL); err != nil {
			return InitRepoResult{OK: false, RepoPath: targetPath, Branch: branch, Error: err.Error()}, err
		}
	}

	if req.InitialCommit {
		if err := chgEnsureCommitIdentity(ctx, targetPath); err != nil {
			return InitRepoResult{OK: false, RepoPath: targetPath, Branch: branch, Error: err.Error()}, err
		}
		if _, err := runGitMutating(ctx, targetPath, "add", "-A"); err != nil {
			return InitRepoResult{OK: false, RepoPath: targetPath, Branch: branch, Error: err.Error()}, err
		}
		stagedOut, _ := runGit(ctx, targetPath, "diff", "--cached", "--name-only")
		commitArgs := []string{"commit", "-m", "Initial commit"}
		if strings.TrimSpace(stagedOut) == "" {
			commitArgs = []string{"commit", "--allow-empty", "-m", "Initial commit"}
		}
		if _, err := runGitMutating(ctx, targetPath, commitArgs...); err != nil {
			return InitRepoResult{OK: false, RepoPath: targetPath, Branch: branch, Error: err.Error()}, err
		}
	}

	return InitRepoResult{
		OK:       true,
		RepoPath: targetPath,
		Branch:   branch,
		Message:  fmt.Sprintf("Initialized git repository in %s on branch %s", targetPath, branch),
	}, nil
}

// --- Unexported helpers (all strictly prefixed with `chg`) ---

func chgRejectProtectedPath(p string) error {
	abs, err := filepath.Abs(p)
	if err != nil {
		return fmt.Errorf("resolve path %s: %w", p, err)
	}
	if config.IsProtectedPath(abs) {
		return fmt.Errorf("%w: %s", config.ErrProtectedPath, p)
	}
	if resolved := canonicalizePath(abs); config.IsProtectedPath(resolved) {
		return fmt.Errorf("%w: %s", config.ErrProtectedPath, p)
	}
	return nil
}

func chgExpandHomeDir(dir string) (string, error) {
	d := strings.TrimSpace(dir)
	if d == "" {
		return "", errors.New("parent directory is required")
	}
	if d == "~" || strings.HasPrefix(d, "~/") || strings.HasPrefix(d, "~\\") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		if d == "~" {
			d = home
		} else {
			d = filepath.Join(home, d[2:])
		}
	}
	return filepath.Clean(d), nil
}

func chgValidateFolderName(name string) error {
	if name == "" {
		return errors.New("folder name is required")
	}
	if name == "." || name == ".." {
		return fmt.Errorf("invalid folder name %q", name)
	}
	if strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid folder name %q: cannot start with '-'", name)
	}
	if strings.ContainsRune(name, 0) {
		return errors.New("invalid folder name: contains NUL byte")
	}
	if strings.Contains(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "..") {
		return fmt.Errorf("invalid folder name %q: must be a single directory name without path separators or '..'", name)
	}
	return nil
}

func chgValidateBranchName(branch string) error {
	if branch == "" {
		return errors.New("branch name is required")
	}
	if strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "/") || strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".") {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	if strings.ContainsAny(branch, " \t\r\n~^:?*[\\") || strings.Contains(branch, "..") || strings.Contains(branch, "@{") {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	return nil
}

func chgGitignoreTemplate(kind string) (string, bool, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "":
		return "", false, nil
	case "node":
		return `# Dependencies
node_modules/
.pnp
.pnp.js

# Build & cache
dist/
build/
.next/
.nuxt/
.cache/
coverage/

# Logs & env
npm-debug.log*
yarn-debug.log*
pnpm-debug.log*
.env
.env.local
.env.*.local

# OS & editor
.DS_Store
Thumbs.db
`, true, nil
	case "go":
		return `# Binaries & build artifacts
*.exe
*.exe~
*.dll
*.so
*.dylib
*.test
*.out
bin/
dist/

# Coverage & workspace
coverage.txt
coverage.html
go.work
go.work.sum

# Env & OS
.env
.DS_Store
Thumbs.db
`, true, nil
	case "python":
		return `# Byte-compiled & caches
__pycache__/
*.py[cod]
*$py.class
.pytest_cache/
.mypy_cache/
.ruff_cache/

# Virtual environments
.venv/
venv/
env/

# Packaging & coverage
build/
dist/
*.egg-info/
.coverage
htmlcov/

# Env & OS
.env
.DS_Store
Thumbs.db
`, true, nil
	case "generic":
		return `# OS & editor files
.DS_Store
Thumbs.db
*.swp
*.swo
*~
.idea/
.vscode/

# Logs & local environment
*.log
.env
.env.local
tmp/
dist/
build/
`, true, nil
	default:
		return "", false, fmt.Errorf("unsupported gitignore template %q", kind)
	}
}

func chgEnsureCommitIdentity(ctx context.Context, repoPath string) error {
	nameOut, err := runGit(ctx, repoPath, "config", "user.name")
	if err != nil || strings.TrimSpace(nameOut) == "" {
		if _, err := runGit(ctx, repoPath, "config", "user.name", "Zenit Ops"); err != nil {
			return err
		}
	}
	emailOut, err := runGit(ctx, repoPath, "config", "user.email")
	if err != nil || strings.TrimSpace(emailOut) == "" {
		if _, err := runGit(ctx, repoPath, "config", "user.email", "zenit-ops@localhost"); err != nil {
			return err
		}
	}
	return nil
}
