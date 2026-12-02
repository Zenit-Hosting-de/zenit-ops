package gitforge

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

const (
	advCloneGitTimeout   = 120 * time.Second
	advCloneLocalTimeout = 15 * time.Second
)

// CloneAdvanced clones a remote Git repository with full option support (branch, shallow depth,
// recursive submodules, target directory creation with leading '~' expansion, custom folder name)
// and in-memory token authentication (including explicit UseTokenHTTPS override and automatic
// SSH-to-PAT-HTTPS fallback). Credentials are never persisted to .git/config.
func (s *Service) CloneAdvanced(ctx context.Context, req gitops.AdvancedCloneRequest) (CloneResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	rawURL := strings.TrimSpace(req.CloneURL)
	if err := validateCloneURL(rawURL); err != nil {
		return CloneResult{}, err
	}

	branch := strings.TrimSpace(req.Branch)
	if branch != "" {
		if err := advCloneValidateBranch(branch); err != nil {
			return CloneResult{}, err
		}
	}

	if req.Depth < 0 {
		return CloneResult{}, fmt.Errorf("ungültige Clone-Tiefe (%d): darf nicht negativ sein", req.Depth)
	}

	cleanParent, err := advCloneExpandTargetDir(req.TargetDir)
	if err != nil {
		return CloneResult{}, err
	}

	folder := strings.TrimSpace(req.FolderName)
	if folder == "" {
		folder = deriveFolderNameFromURL(rawURL)
	}
	if err := validateCloneFolderName(folder); err != nil {
		return CloneResult{}, err
	}

	targetPath := filepath.Join(cleanParent, folder)
	if filepath.Clean(filepath.Dir(targetPath)) != cleanParent {
		return CloneResult{}, errors.New("Ungültiger Zielordnername (Pfad-Traversal nicht erlaubt)")
	}

	parsed, parseErr := ParseRemoteURL(rawURL)
	fullPath := ""
	if parseErr == nil {
		fullPath = parsed.FullPath
	}

	var (
		inst    InstanceConfig
		hasInst bool
	)
	if id := strings.TrimSpace(req.InstanceID); id != "" {
		if s == nil || s.store == nil {
			return CloneResult{}, errors.New("Git-Forge-Service ist nicht initialisiert")
		}
		inst, hasInst = s.store.GetRaw(id)
		if !hasInst {
			return CloneResult{}, fmt.Errorf("Git-Forge-Instanz nicht gefunden: %s", id)
		}
	} else if s != nil && s.store != nil && parseErr == nil {
		inst, hasInst = s.store.FindByHost(parsed.Host)
	}

	if err := advCloneEnsureParentDir(cleanParent); err != nil {
		return CloneResult{}, err
	}

	if _, statErr := os.Stat(targetPath); statErr == nil {
		return CloneResult{}, fmt.Errorf("Zielordner existiert bereits: %s", targetPath)
	} else if !os.IsNotExist(statErr) {
		return CloneResult{}, fmt.Errorf("Zielordner konnte nicht geprüft werden: %w", statErr)
	}

	hasToken := hasInst && strings.TrimSpace(inst.Token) != ""
	transientHTTPSURL := ""
	if hasInst && fullPath != "" {
		transientHTTPSURL = advCloneBuildTransientHTTPSURL(inst, fullPath)
	}

	buildCloneArgs := func(cloneURL string) []string {
		var args []string
		if hasInst {
			args = append(args, advCloneBuildHTTPAuthArgs(inst, cloneURL)...)
		}
		args = append(args, "clone")
		if branch != "" {
			args = append(args, "--branch", branch)
		}
		if req.Depth > 0 {
			args = append(args, "--depth", strconv.Itoa(req.Depth))
		}
		if req.Recursive {
			args = append(args, "--recurse-submodules")
		}
		args = append(args, "--", cloneURL, targetPath)
		return args
	}

	isSSH := advCloneIsSSHURL(rawURL)
	canUseTransientHTTPS := isSSH && hasToken && transientHTTPSURL != ""
	useTransient := req.UseTokenHTTPS && canUseTransientHTTPS

	activeURL := rawURL
	if useTransient {
		activeURL = transientHTTPSURL
	}

	_, runErr := syncRunGit(ctx, cleanParent, advCloneGitTimeout, inst.Token, buildCloneArgs(activeURL)...)
	if runErr != nil && !useTransient && !req.UseTokenHTTPS && canUseTransientHTTPS && advCloneIsSSHAuthError(runErr.Error()) {
		// Clean up any partial directory left behind by the failed SSH attempt before retrying.
		_ = os.RemoveAll(targetPath)
		activeURL = transientHTTPSURL
		_, runErr = syncRunGit(ctx, cleanParent, advCloneGitTimeout, inst.Token, buildCloneArgs(activeURL)...)
	}

	if runErr != nil {
		redacted := sanitizeGitSecret(runErr.Error(), inst.Token)
		return CloneResult{}, fmt.Errorf("git clone fehlgeschlagen: %s", redacted)
	}

	checkedOutBranch := advCloneDetectBranch(ctx, targetPath)

	return CloneResult{
		RepoPath: targetPath,
		FullPath: fullPath,
		CloneURL: activeURL,
		Branch:   checkedOutBranch,
		Message:  fmt.Sprintf("Repository erfolgreich nach %s geklont", targetPath),
	}, nil
}

// DeleteRemoteBranch deletes a branch on the resolved Git remote using in-memory PAT
// authentication with optional UseTokenHTTPS override and automatic SSH-to-PAT-HTTPS fallback.
func (s *Service) DeleteRemoteBranch(ctx context.Context, repoPath, instanceID, remote, branch string, useTokenHTTPS bool) (GitSyncResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	branchName := strings.TrimSpace(branch)
	if err := advCloneValidateBranch(branchName); err != nil {
		return GitSyncResult{
			Operation: "delete_remote_branch",
			Error:     err.Error(),
		}, err
	}

	if r := strings.TrimSpace(remote); r != "" {
		if err := syncValidateRemoteName(r); err != nil {
			return GitSyncResult{
				Operation: "delete_remote_branch",
				Branch:    branchName,
				Error:     err.Error(),
			}, err
		}
	}

	return s.advCloneDeleteRemoteRef(ctx, "delete_remote_branch", repoPath, instanceID, remote, branchName, branchName, useTokenHTTPS)
}

// DeleteRemoteTag deletes a tag on the resolved Git remote (`git push <target> --delete refs/tags/<tagName>`)
// using in-memory PAT authentication with optional UseTokenHTTPS override and automatic SSH-to-PAT-HTTPS fallback.
func (s *Service) DeleteRemoteTag(ctx context.Context, repoPath, instanceID, remote, tagName string, useTokenHTTPS bool) (GitSyncResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	tag := strings.TrimSpace(tagName)
	if err := advCloneValidateTagName(tag); err != nil {
		return GitSyncResult{
			Operation: "delete_remote_tag",
			Error:     err.Error(),
		}, err
	}

	if r := strings.TrimSpace(remote); r != "" {
		if err := syncValidateRemoteName(r); err != nil {
			return GitSyncResult{
				Operation: "delete_remote_tag",
				Error:     err.Error(),
			}, err
		}
	}

	return s.advCloneDeleteRemoteRef(ctx, "delete_remote_tag", repoPath, instanceID, remote, "refs/tags/"+tag, "", useTokenHTTPS)
}

func (s *Service) advCloneDeleteRemoteRef(ctx context.Context, operation, repoPath, instanceID, remote, refSpec, branchField string, useTokenHTTPS bool) (GitSyncResult, error) {
	res := GitSyncResult{
		Operation: operation,
		Branch:    branchField,
	}

	dir, err := syncValidateRepoDir(repoPath)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}

	target, err := s.syncResolveTarget(ctx, dir, instanceID, remote)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}
	res.Remote = target.remoteName
	res.InstanceID = target.inst.ID

	buildDeleteArgs := func(useTransient bool) (args []string, authUsed string) {
		var activeURL, remoteArg string
		if useTransient {
			activeURL = target.transientHTTPSURL
			remoteArg = target.transientHTTPSURL
			authUsed = "pat-https-override"
		} else {
			activeURL = target.remoteURL
			remoteArg = target.remoteName
			authUsed = syncAuthUsedForDirect(target.remoteURL, target.hasToken)
		}

		args = append(args, advCloneBuildHTTPAuthArgs(target.inst, activeURL)...)
		args = append(args, "push", remoteArg, "--delete", refSpec)
		return args, authUsed
	}

	canUseTransient := advCloneIsSSHURL(target.remoteURL) && target.hasToken && target.transientHTTPSURL != ""
	useTransient := useTokenHTTPS && canUseTransient
	args, authUsed := buildDeleteArgs(useTransient)

	out, runErr := syncRunGit(ctx, dir, advCloneGitTimeout, target.inst.Token, args...)
	if runErr != nil && !useTransient && !useTokenHTTPS && canUseTransient && advCloneIsSSHAuthError(runErr.Error()) {
		retryArgs, retryAuth := buildDeleteArgs(true)
		retryOut, retryErr := syncRunGit(ctx, dir, advCloneGitTimeout, target.inst.Token, retryArgs...)
		out = retryOut
		runErr = retryErr
		authUsed = retryAuth
	}

	res.AuthUsed = authUsed
	res.CommitSHA = syncHeadShortSHA(ctx, dir)
	res.Output = sanitizeGitSecret(strings.TrimSpace(out), target.inst.Token)
	if runErr != nil {
		res.Error = sanitizeGitSecret(runErr.Error(), target.inst.Token)
		return res, errors.New(res.Error)
	}

	res.OK = true
	return res, nil
}

func advCloneExpandTargetDir(rawDir string) (string, error) {
	trimmed := strings.TrimSpace(rawDir)
	if trimmed == "" {
		return "", errors.New("Zielverzeichnis darf nicht leer sein")
	}
	if strings.ContainsRune(trimmed, 0) {
		return "", errors.New("Zielverzeichnis enthält ungültige Steuerzeichen")
	}

	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, "~\\") {
		home, err := os.UserHomeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			return "", fmt.Errorf("Home-Verzeichnis konnte nicht ermittelt werden: %w", err)
		}
		if trimmed == "~" {
			trimmed = home
		} else {
			trimmed = filepath.Join(home, trimmed[2:])
		}
	}

	absPath, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("Zielverzeichnis konnte nicht aufgelöst werden: %w", err)
	}
	return filepath.Clean(absPath), nil
}

func advCloneEnsureParentDir(cleanParent string) error {
	st, err := os.Stat(cleanParent)
	if err == nil {
		if !st.IsDir() {
			return fmt.Errorf("Zielverzeichnis ist kein Ordner: %s", cleanParent)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return fmt.Errorf("Zielverzeichnis konnte nicht geprüft werden: %w", err)
	}
	if mkErr := os.MkdirAll(cleanParent, 0o755); mkErr != nil {
		return fmt.Errorf("Zielverzeichnis konnte nicht erstellt werden: %w", mkErr)
	}
	return nil
}

func advCloneValidateBranch(branch string) error {
	trimmed := strings.TrimSpace(branch)
	if trimmed == "" {
		return errors.New("Branch-Name darf nicht leer sein")
	}
	if strings.HasPrefix(trimmed, "-") {
		return fmt.Errorf("ungültiger Branch-Name %q: darf nicht mit '-' beginnen", trimmed)
	}
	if trimmed == "@" || strings.HasPrefix(trimmed, "/") || strings.HasSuffix(trimmed, "/") ||
		strings.HasPrefix(trimmed, ".") || strings.HasSuffix(trimmed, ".") || strings.HasSuffix(trimmed, ".lock") {
		return fmt.Errorf("ungültiger Branch-Name: %q", trimmed)
	}
	if strings.Contains(trimmed, "..") || strings.Contains(trimmed, "@{") || strings.Contains(trimmed, "//") {
		return fmt.Errorf("ungültiger Branch-Name: %q", trimmed)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return fmt.Errorf("ungültiger Branch-Name %q: enthält Leer- oder Steuerzeichen", trimmed)
		}
		switch r {
		case '~', '^', ':', '\\', '?', '*', '[':
			return fmt.Errorf("ungültiger Branch-Name %q: enthält unzulässiges Zeichen %q", trimmed, r)
		}
	}
	return nil
}

func advCloneValidateTagName(tagName string) error {
	trimmed := strings.TrimSpace(tagName)
	if trimmed == "" {
		return errors.New("Tag-Name darf nicht leer sein")
	}
	if strings.HasPrefix(trimmed, "-") {
		return fmt.Errorf("ungültiger Tag-Name %q: darf nicht mit '-' beginnen", trimmed)
	}
	if trimmed == "@" || strings.HasPrefix(trimmed, "/") || strings.HasSuffix(trimmed, "/") ||
		strings.HasPrefix(trimmed, ".") || strings.HasSuffix(trimmed, ".") || strings.HasSuffix(trimmed, ".lock") {
		return fmt.Errorf("ungültiger Tag-Name: %q", trimmed)
	}
	if strings.Contains(trimmed, "..") || strings.Contains(trimmed, "@{") || strings.Contains(trimmed, "//") {
		return fmt.Errorf("ungültiger Tag-Name: %q", trimmed)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return fmt.Errorf("ungültiger Tag-Name %q: enthält Leer- oder Steuerzeichen", trimmed)
		}
		switch r {
		case '~', '^', ':', '\\', '?', '*', '[':
			return fmt.Errorf("ungültiger Tag-Name %q: enthält unzulässiges Zeichen %q", trimmed, r)
		}
	}
	return nil
}

func advCloneBuildHTTPAuthArgs(inst InstanceConfig, targetURL string) []string {
	if !advCloneIsHTTPURL(targetURL) {
		return nil
	}

	var args []string
	if tok := strings.TrimSpace(inst.Token); tok != "" {
		user := "oauth2"
		if strings.EqualFold(strings.TrimSpace(string(inst.Provider)), string(ProviderGitHub)) {
			user = "x-access-token"
		}
		encoded := base64.StdEncoding.EncodeToString([]byte(user + ":" + tok))
		args = append(args,
			"-c", "credential.helper=",
			"-c", "http.extraHeader=Authorization: Basic "+encoded,
		)
	}
	if inst.InsecureSkipVerify {
		args = append(args, "-c", "http.sslVerify=false")
	}
	return args
}

func advCloneBuildTransientHTTPSURL(inst InstanceConfig, fullPath string) string {
	baseURL := strings.TrimRight(strings.TrimSpace(NormalizeBaseURL(inst.Provider, inst.BaseURL)), "/")
	if !advCloneIsHTTPURL(baseURL) {
		return ""
	}
	fp := strings.Trim(strings.TrimSpace(fullPath), "/")
	if strings.HasSuffix(strings.ToLower(fp), ".git") {
		fp = strings.TrimRight(fp[:len(fp)-4], "/")
	}
	if fp == "" {
		return ""
	}
	return baseURL + "/" + fp + ".git"
}

func advCloneIsHTTPURL(rawURL string) bool {
	lower := strings.ToLower(strings.TrimSpace(rawURL))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func advCloneIsSSHURL(rawURL string) bool {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return false
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "ssh://") || strings.HasPrefix(trimmed, "git@") {
		return true
	}
	if !strings.Contains(trimmed, "://") {
		if parsed, err := ParseRemoteURL(trimmed); err == nil && parsed.Scheme == "ssh" {
			return true
		}
	}
	return false
}

func advCloneIsSSHAuthError(errMsg string) bool {
	return syncIsSSHAuthError(errMsg)
}

func advCloneDetectBranch(ctx context.Context, repoPath string) string {
	if out, err := runServiceGit(ctx, repoPath, advCloneLocalTimeout, "", "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		if b := strings.TrimSpace(out); b != "" {
			return b
		}
	}
	if out, err := runServiceGit(ctx, repoPath, advCloneLocalTimeout, "", "symbolic-ref", "--short", "HEAD"); err == nil {
		return strings.TrimSpace(out)
	}
	return ""
}
