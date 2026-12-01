package gitops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	ghOpsTimeout      = 15 * time.Second
	maxFailedLogBytes = 16 * 1024
)

// GitHubIssue represents a GitHub issue retrieved via the `gh` CLI.
type GitHubIssue struct {
	Number    int      `json:"number"`
	Title     string   `json:"title"`
	State     string   `json:"state"`
	URL       string   `json:"url"`
	Author    string   `json:"author"`
	Labels    []string `json:"labels"`
	UpdatedAt string   `json:"updatedAt"`
}

// GitHubRun represents a GitHub Actions workflow run retrieved via the `gh` CLI.
type GitHubRun struct {
	DatabaseID   int64  `json:"databaseId"`
	DisplayTitle string `json:"displayTitle"`
	WorkflowName string `json:"workflowName"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	HeadBranch   string `json:"headBranch"`
	URL          string `json:"url"`
	CreatedAt    string `json:"createdAt"`
}

// ListGitHubIssues lists open GitHub issues for the repository at repoPath using `gh issue list`.
func ListGitHubIssues(ctx context.Context, repoPath string, limit int) ([]GitHubIssue, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	out, err := runGHNonInteractive(
		ctx,
		repoPath,
		"issue", "list",
		"--state", "open",
		"--limit", strconv.Itoa(limit),
		"--json", "number,title,state,url,author,labels,updatedAt",
	)
	if err != nil {
		return []GitHubIssue{}, err
	}

	var raw []struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		State  string `json:"state"`
		URL    string `json:"url"`
		Author struct {
			Login string `json:"login"`
		} `json:"author"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
		UpdatedAt string `json:"updatedAt"`
	}
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return []GitHubIssue{}, fmt.Errorf("GitHub Issues konnten nicht geparst werden: %w", err)
	}

	issues := make([]GitHubIssue, 0, len(raw))
	for _, it := range raw {
		labels := make([]string, 0, len(it.Labels))
		for _, lbl := range it.Labels {
			if name := strings.TrimSpace(lbl.Name); name != "" {
				labels = append(labels, name)
			}
		}
		issues = append(issues, GitHubIssue{
			Number:    it.Number,
			Title:     it.Title,
			State:     it.State,
			URL:       it.URL,
			Author:    it.Author.Login,
			Labels:    labels,
			UpdatedAt: it.UpdatedAt,
		})
	}
	return issues, nil
}

// ListGitHubRuns lists recent GitHub Actions runs for the repository at repoPath using `gh run list`.
func ListGitHubRuns(ctx context.Context, repoPath string, limit int) ([]GitHubRun, error) {
	if limit <= 0 {
		limit = 15
	}
	if limit > 100 {
		limit = 100
	}

	out, err := runGHNonInteractive(
		ctx,
		repoPath,
		"run", "list",
		"--limit", strconv.Itoa(limit),
		"--json", "databaseId,displayTitle,workflowName,status,conclusion,headBranch,url,createdAt",
	)
	if err != nil {
		return []GitHubRun{}, err
	}

	var runs []GitHubRun
	if err := json.Unmarshal([]byte(out), &runs); err != nil {
		return []GitHubRun{}, fmt.Errorf("GitHub Actions Runs konnten nicht geparst werden: %w", err)
	}
	if runs == nil {
		return []GitHubRun{}, nil
	}
	return runs, nil
}

// FailedRunLog fetches failed step logs for a GitHub Actions workflow run and safely caps output to ~16KB.
func FailedRunLog(ctx context.Context, repoPath, runID string) (string, error) {
	id := strings.TrimSpace(runID)
	if id == "" {
		return "", errors.New("Run-ID darf nicht leer sein")
	}
	if strings.HasPrefix(id, "-") {
		return "", fmt.Errorf("ungültige Run-ID: %q", id)
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return "", fmt.Errorf("ungültige Run-ID (nur Ziffern erlaubt): %q", id)
		}
	}

	out, err := runGHNonInteractive(ctx, repoPath, "run", "view", id, "--log-failed")
	if err != nil {
		return "", err
	}
	return capLogTailUTF8(strings.TrimSpace(out), maxFailedLogBytes), nil
}

func capLogTailUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	start := len(s) - maxBytes
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return "... [CI-Log auf die letzten 16 KB gekürzt]\n" + s[start:]
}

func runGHNonInteractive(ctx context.Context, repoPath string, args ...string) (string, error) {
	if _, err := exec.LookPath("gh"); err != nil {
		return "", errors.New("GitHub CLI (`gh`) ist nicht im PATH installiert — bitte `gh` installieren und mit `gh auth login` anmelden")
	}

	dir := strings.TrimSpace(repoPath)
	if dir == "" {
		return "", errors.New("Repository-Pfad fehlt")
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", fmt.Errorf("Repository-Pfad existiert nicht: %s", dir)
	}

	// Verify the directory is a Git repository with at least one configured remote.
	remotesOut, remoteErr := runGit(ctx, dir, "remote")
	if remoteErr != nil {
		return "", errors.New("Ordner ist kein Git-Repository oder hat kein GitHub-Remote konfiguriert")
	}
	if strings.TrimSpace(remotesOut) == "" {
		return "", errors.New("Repository hat kein GitHub-Remote (origin) konfiguriert")
	}

	runCtx, cancel := context.WithTimeout(ctx, ghOpsTimeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "gh", args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader("")
	cmd.Env = append(os.Environ(),
		"GH_PROMPT_DISABLED=1",
		"GIT_TERMINAL_PROMPT=0",
		"NO_COLOR=1",
	)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("gh %s: Zeitüberschreitung nach %s", strings.Join(args[:min(2, len(args))], " "), ghOpsTimeout)
		}
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = strings.TrimSpace(stdout.String())
		}
		if errMsg == "" {
			errMsg = err.Error()
		}
		lower := strings.ToLower(errMsg)
		switch {
		case strings.Contains(lower, "none of the git remotes") || strings.Contains(lower, "not a git repository"):
			return "", errors.New("Repository hat kein gültiges GitHub-Remote konfiguriert")
		case strings.Contains(lower, "not logged into any github hosts") || strings.Contains(lower, "gh auth login") || strings.Contains(lower, "authentication"):
			return "", errors.New("GitHub CLI (`gh`) ist nicht authentifiziert — bitte `gh auth login` ausführen")
		default:
			return "", fmt.Errorf("gh Fehler: %s", errMsg)
		}
	}
	return stdout.String(), nil
}
