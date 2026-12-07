package gitforge

import (
	"context"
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
// and URL-scoped env-injected token authentication (including explicit UseTokenHTTPS override and
// automatic SSH-to-PAT-HTTPS fallback). Credentials are never exposed in CLI argv or .git/config.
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
		if err := verifyInstanceHostMatch(inst, rawURL); err != nil {
			return CloneResult{}, err
		}
	} else if s != nil && s.store != nil && parseErr == nil {
		inst, hasInst = s.store.FindByHost(parsed.Host)
	}

	inst, hasInst = resolveEffectiveInstance(inst, hasInst, parsed, parseErr == nil)
	if hasInst && parseErr == nil {
		adjusted := ApplyInstanceBasePath(parsed, NormalizeBaseURL(inst.Provider, inst.BaseURL))
		fullPath = adjusted.FullPath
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
		transientHTTPSURL = buildTransientHTTPSURL(inst, fullPath)
	}

	buildCloneCmd := func(cloneURL string) (args []string, authCfg []gitops.GitConfigKV, err error) {
		if hasInst {
			authCfg, err = buildGitHTTPAuthConfig(inst, cloneURL)
			if err != nil {
				return nil, nil, err
			}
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
		return args, authCfg, nil
	}

	isSSH := isSSHURL(rawURL)
	canUseTransientHTTPS := isSSH && hasToken && transientHTTPSURL != ""
	useTransient := req.UseTokenHTTPS && canUseTransientHTTPS

	activeURL := rawURL
	if useTransient {
		activeURL = transientHTTPSURL
	}

	cloneArgs, authCfg, buildErr := buildCloneCmd(activeURL)
	if buildErr != nil {
		return CloneResult{}, buildErr
	}

	_, runErr := syncRunGitConfig(ctx, cleanParent, advCloneGitTimeout, inst.Token, authCfg, false, cloneArgs...)
	if runErr != nil && !useTransient && !req.UseTokenHTTPS && canUseTransientHTTPS && advCloneIsSSHAuthError(runErr.Error()) {
		// Clean up any partial directory left behind by the failed SSH attempt before retrying.
		_ = os.RemoveAll(targetPath)
		activeURL = transientHTTPSURL
		if retryArgs, retryCfg, retryBuildErr := buildCloneCmd(activeURL); retryBuildErr == nil {
			_, runErr = syncRunGitConfig(ctx, cleanParent, advCloneGitTimeout, inst.Token, retryCfg, false, retryArgs...)
		} else {
			runErr = retryBuildErr
		}
	}

	if runErr != nil {
		redacted := sanitizeGitSecret(runErr.Error(), inst.Token)
		return CloneResult{}, fmt.Errorf("git clone fehlgeschlagen: %s", redacted)
	}

	checkedOutBranch := advCloneDetectBranch(ctx, targetPath)

	return CloneResult{
		RepoPath: targetPath,
		FullPath: fullPath,
		CloneURL: gitops.SanitizeURL(activeURL),
		Branch:   checkedOutBranch,
		Message:  fmt.Sprintf("Repository erfolgreich nach %s geklont", targetPath),
	}, nil
}

// DeleteRemoteBranch deletes a branch on the resolved Git remote using URL-scoped env-injected PAT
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
// using URL-scoped env-injected PAT authentication with optional UseTokenHTTPS override and automatic SSH-to-PAT-HTTPS fallback.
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

	buildDeleteCmd := func(useTransient bool) (args []string, authCfg []gitops.GitConfigKV, authUsed string, err error) {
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

		if strings.HasPrefix(strings.TrimSpace(remoteArg), "-") {
			return nil, nil, authUsed, fmt.Errorf("ungültiges Remote-Ziel %q: darf nicht mit '-' beginnen", remoteArg)
		}

		if target.hasInst {
			authCfg, err = buildGitHTTPAuthConfig(target.inst, activeURL)
			if err != nil {
				return nil, nil, authUsed, err
			}
		}

		args = []string{"push", "--delete", "--", remoteArg, refSpec}
		return args, authCfg, authUsed, nil
	}

	canUseTransient := isSSHURL(target.remoteURL) && target.hasToken && target.transientHTTPSURL != ""
	useTransient := useTokenHTTPS && canUseTransient
	args, authCfg, authUsed, buildErr := buildDeleteCmd(useTransient)
	if buildErr != nil {
		res.AuthUsed = authUsed
		res.Error = buildErr.Error()
		return res, buildErr
	}

	ctx, unlock := gitops.LockRepo(ctx, dir)
	defer unlock()

	out, runErr := syncRunGitConfig(ctx, dir, advCloneGitTimeout, target.inst.Token, authCfg, true, args...)
	if runErr != nil && !useTransient && !useTokenHTTPS && canUseTransient && advCloneIsSSHAuthError(runErr.Error()) {
		if retryArgs, retryCfg, retryAuth, retryBuildErr := buildDeleteCmd(true); retryBuildErr == nil {
			retryOut, retryErr := syncRunGitConfig(ctx, dir, advCloneGitTimeout, target.inst.Token, retryCfg, true, retryArgs...)
			out = retryOut
			runErr = retryErr
			authUsed = retryAuth
		}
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
