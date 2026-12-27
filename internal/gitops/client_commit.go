package gitops

import (
	"context"
	"errors"
	"strings"
)

// Commit creates or amends a git commit with the given request parameters.
func Commit(ctx context.Context, repoPath string, req CommitRequest) (CommitResult, error) {
	if strings.TrimSpace(repoPath) == "" {
		err := errors.New("repository path is required")
		return CommitResult{OK: false, Error: err.Error()}, err
	}

	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		err := errors.New("commit message is required")
		return CommitResult{OK: false, Error: err.Error()}, err
	}

	ctx, unlock := LockRepo(ctx, repoPath)
	defer unlock()

	if req.StageAll {
		if out, err := runGitMutating(ctx, repoPath, "add", "-A"); err != nil {
			return CommitResult{OK: false, Output: out, Error: err.Error()}, err
		}
	}

	args := []string{"commit"}
	if req.Amend {
		args = append(args, "--amend")
	}
	args = append(args, "-m", msg)
	if body := strings.TrimSpace(req.Body); body != "" {
		args = append(args, "-m", body)
	}

	out, err := runGitMutating(ctx, repoPath, args...)
	if err != nil {
		return CommitResult{
			OK:     false,
			Output: strings.TrimSpace(out),
			Error:  err.Error(),
		}, err
	}

	res := CommitResult{
		OK:      true,
		Subject: msg,
		Output:  strings.TrimSpace(out),
	}
	if logOut, err := runGit(ctx, repoPath, "log", "-1", "--pretty=format:%H%x1f%h%x1f%s"); err == nil {
		parts := strings.Split(strings.TrimSpace(logOut), "\x1f")
		if len(parts) == 3 {
			res.SHA = parts[0]
			res.Short = parts[1]
			res.Subject = parts[2]
		}
	}
	return res, nil
}
