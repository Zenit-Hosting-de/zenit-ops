package gitforge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

const (
	syncGitLocalTimeout   = 15 * time.Second
	syncGitNetworkTimeout = 120 * time.Second
)

type syncTargetInfo struct {
	remoteName        string
	remoteURL         string
	inst              InstanceConfig
	hasInst           bool
	hasToken          bool
	fullPath          string
	transientHTTPSURL string
}

// SyncStatus inspects the local Git repository state (branch, upstream, ahead/behind,
// dirty count, local branches, local tags) together with its detected GitHub/GitLab
// instance and authentication readiness.
func (s *Service) SyncStatus(ctx context.Context, repoPath, instanceID string) (GitSyncStatus, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	dir := strings.TrimSpace(repoPath)
	res := GitSyncStatus{
		RepoPath:      dir,
		LocalBranches: []string{},
		LocalTags:     []string{},
	}

	if dir == "" {
		res.Error = "Repository-Pfad fehlt"
		return res, errors.New(res.Error)
	}
	stDir, err := os.Stat(dir)
	if err != nil || !stDir.IsDir() {
		res.Error = fmt.Sprintf("Verzeichnis existiert nicht: %s", dir)
		return res, errors.New(res.Error)
	}

	// Single porcelain v2 -z call gives branch, upstream, ahead/behind, clean, dirty count.
	wtStatus := gitops.WorkingStatus(ctx, dir)
	res.IsGitRepo = wtStatus.IsGitRepo
	res.Branch = wtStatus.Branch
	res.Upstream = wtStatus.Upstream
	res.Ahead = wtStatus.Ahead
	res.Behind = wtStatus.Behind
	res.Clean = wtStatus.Clean
	res.DirtyCount = len(wtStatus.Files)
	if !wtStatus.IsGitRepo {
		res.Error = "Ordner ist kein Git-Repository"
		return res, nil
	}

	// Fetch local branches and version-sorted local tags in a single git invocation.
	if refOut, refErr := runServiceGit(ctx, dir, syncGitLocalTimeout, "", "for-each-ref", "--sort=-v:refname", "--format=%(refname)", "refs/heads", "refs/tags"); refErr == nil {
		for _, line := range syncSplitNonEmptyLines(refOut) {
			switch {
			case strings.HasPrefix(line, "refs/heads/"):
				res.LocalBranches = append(res.LocalBranches, strings.TrimPrefix(line, "refs/heads/"))
			case strings.HasPrefix(line, "refs/tags/"):
				res.LocalTags = append(res.LocalTags, strings.TrimPrefix(line, "refs/tags/"))
			}
		}
		if len(res.LocalTags) > 0 {
			res.LatestTag = res.LocalTags[0]
		}
	}

	// Single remote detection reused for forge instance resolution (eliminates 3x redundant git remote get-url).
	var rawRemoteURL string
	if remoteName, remoteURL, rErr := detectGitRemoteURL(ctx, dir); rErr == nil {
		res.RemoteName = remoteName
		rawRemoteURL = remoteURL
		res.RemoteURL = syncSanitizeDisplayRemoteURL(remoteURL)
	}

	// Forge instance & detection resolution
	instID := strings.TrimSpace(instanceID)
	if instID != "" {
		if s == nil || s.store == nil {
			res.Error = "Git-Forge-Service ist nicht initialisiert"
			return res, errors.New(res.Error)
		}
		raw, ok := s.store.GetRaw(instID)
		if !ok {
			res.Error = fmt.Sprintf("Git-Forge-Instanz nicht gefunden: %s", instID)
			return res, errors.New(res.Error)
		}

		var detected DetectedForgeRepo
		if rawRemoteURL != "" {
			detected = s.detectRepoFromRemoteURL(dir, rawRemoteURL)
			if parsed, pErr := ParseRemoteURL(rawRemoteURL); pErr == nil {
				adjusted := ApplyInstanceBasePath(parsed, NormalizeBaseURL(raw.Provider, raw.BaseURL))
				detected.FullPath = adjusted.FullPath
			}
		}
		baseURL := NormalizeBaseURL(raw.Provider, raw.BaseURL)
		res.Provider = raw.Provider
		res.InstanceID = raw.ID
		res.InstanceName = raw.Name
		res.BaseURL = baseURL
		res.FullPath = detected.FullPath
		res.Detected = detected.FullPath != ""
		if res.Detected {
			res.WebURL = buildForgeWebURL(baseURL, detected.FullPath)
		}
		tok, _ := resolveEffectiveAuthToken(raw)
		res.HasToken = tok != ""
		if detected.RemoteURL != "" && res.RemoteURL == "" {
			res.RemoteURL = gitops.SanitizeURL(detected.RemoteURL)
		}
	} else if rawRemoteURL != "" {
		detected := s.detectRepoFromRemoteURL(dir, rawRemoteURL)
		res.Detected = detected.Detected
		res.Provider = detected.Provider
		res.InstanceID = detected.InstanceID
		res.InstanceName = detected.InstanceName
		res.BaseURL = detected.BaseURL
		res.FullPath = detected.FullPath
		res.WebURL = detected.WebURL
		res.HasToken = detected.HasAuth
		if detected.RemoteURL != "" {
			res.RemoteURL = gitops.SanitizeURL(detected.RemoteURL)
		}
		if detected.InstanceID != "" && s != nil && s.store != nil {
			if raw, ok := s.store.GetRaw(detected.InstanceID); ok {
				tok, _ := resolveEffectiveAuthToken(raw)
				res.HasToken = tok != ""
			}
		}
	}

	res.AuthMode = syncDetermineAuthMode(res.RemoteURL, res.HasToken)
	return res, nil
}

// Fetch runs a non-interactive, token-authenticated `git fetch` against the resolved remote.
// Credentials are injected strictly via URL-scoped environment config and never persisted to .git/config.
func (s *Service) Fetch(ctx context.Context, repoPath string, req GitFetchRequest) (GitSyncResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	res := GitSyncResult{
		Operation: "fetch",
	}

	dir, err := syncValidateRepoDir(repoPath)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}

	target, err := s.syncResolveTarget(ctx, dir, req.InstanceID, req.Remote)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}
	res.Remote = target.remoteName
	res.InstanceID = target.inst.ID
	res.Branch = syncCurrentBranch(ctx, dir)

	buildFetchCmd := func(useTransient bool) (args []string, authCfg []gitops.GitConfigKV, authUsed string, err error) {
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

		args = append(args, "fetch")
		if req.Prune {
			args = append(args, "--prune")
		}
		if req.Tags {
			args = append(args, "--tags")
		}
		args = append(args, "--", remoteArg)
		if useTransient && target.remoteName != "" {
			args = append(args, fmt.Sprintf("+refs/heads/*:refs/remotes/%s/*", target.remoteName))
		}
		return args, authCfg, authUsed, nil
	}

	useTransient := req.UseTokenHTTPS && isSSHURL(target.remoteURL) && target.hasToken && target.transientHTTPSURL != ""
	args, authCfg, authUsed, buildErr := buildFetchCmd(useTransient)
	if buildErr != nil {
		res.AuthUsed = authUsed
		res.Error = buildErr.Error()
		return res, buildErr
	}

	ctx, unlock := gitops.LockRepo(ctx, dir)
	defer unlock()

	out, runErr := syncRunGitConfig(ctx, dir, syncGitNetworkTimeout, target.inst.Token, authCfg, true, args...)
	if runErr != nil && !useTransient && !req.UseTokenHTTPS && isSSHURL(target.remoteURL) && target.hasToken && target.transientHTTPSURL != "" && syncIsSSHAuthError(runErr.Error()) {
		if retryArgs, retryCfg, retryAuth, retryBuildErr := buildFetchCmd(true); retryBuildErr == nil {
			retryOut, retryErr := syncRunGitConfig(ctx, dir, syncGitNetworkTimeout, target.inst.Token, retryCfg, true, retryArgs...)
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

// Pull runs a non-interactive, token-authenticated `git pull` with optional rebase,
// autostash, transient PAT-HTTPS override, and automatic SSH-to-PAT-HTTPS fallback.
func (s *Service) Pull(ctx context.Context, repoPath string, req GitPullRequest) (GitSyncResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	res := GitSyncResult{
		Operation: "pull",
	}

	dir, err := syncValidateRepoDir(repoPath)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}

	branch := strings.TrimSpace(req.Branch)
	if branch != "" {
		if err := syncValidateBranchName(branch); err != nil {
			res.Error = err.Error()
			return res, err
		}
	}

	target, err := s.syncResolveTarget(ctx, dir, req.InstanceID, req.Remote)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}
	res.Remote = target.remoteName
	res.InstanceID = target.inst.ID

	ctx, unlock := gitops.LockRepo(ctx, dir)
	defer unlock()

	currentBranch := syncCurrentBranch(ctx, dir)
	pullBranch := branch
	if pullBranch == "" {
		pullBranch = syncResolvePullBranch(ctx, dir, target.remoteName, currentBranch)
	}
	if pullBranch != "" && pullBranch != "HEAD" {
		if err := syncValidateBranchName(pullBranch); err != nil {
			res.Branch = currentBranch
			res.Error = err.Error()
			return res, err
		}
	}
	if pullBranch != "" {
		res.Branch = pullBranch
	} else {
		res.Branch = currentBranch
	}

	buildPullCmd := func(useTransient bool) (args []string, authCfg []gitops.GitConfigKV, authUsed string, err error) {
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

		args = append(args, "pull")
		if req.Rebase {
			args = append(args, "--rebase")
		}
		if req.Autostash {
			args = append(args, "--autostash")
		}
		args = append(args, "--", remoteArg)

		if useTransient {
			refBranch := pullBranch
			if refBranch == "" || refBranch == "HEAD" {
				return nil, nil, authUsed, errors.New("aktueller Branch konnte für HTTPS-Pull nicht ermittelt werden")
			}
			args = append(args, refBranch)
		} else if pullBranch != "" && pullBranch != "HEAD" {
			args = append(args, pullBranch)
		}
		return args, authCfg, authUsed, nil
	}

	useTransient := req.UseTokenHTTPS && isSSHURL(target.remoteURL) && target.hasToken && target.transientHTTPSURL != ""
	args, authCfg, authUsed, buildErr := buildPullCmd(useTransient)
	if buildErr != nil {
		res.AuthUsed = authUsed
		res.Error = buildErr.Error()
		return res, buildErr
	}

	out, runErr := syncRunGitConfig(ctx, dir, syncGitNetworkTimeout, target.inst.Token, authCfg, true, args...)
	if runErr != nil && !useTransient && !req.UseTokenHTTPS && isSSHURL(target.remoteURL) && target.hasToken && target.transientHTTPSURL != "" && syncIsSSHAuthError(runErr.Error()) {
		if retryArgs, retryCfg, retryAuth, retryBuildErr := buildPullCmd(true); retryBuildErr == nil {
			retryOut, retryErr := syncRunGitConfig(ctx, dir, syncGitNetworkTimeout, target.inst.Token, retryCfg, true, retryArgs...)
			out = retryOut
			runErr = retryErr
			authUsed = retryAuth
		}
	}

	res.AuthUsed = authUsed
	res.CommitSHA = syncHeadShortSHA(ctx, dir)
	if cur := syncCurrentBranch(ctx, dir); cur != "" && res.Branch == "" {
		res.Branch = cur
	}
	res.Output = sanitizeGitSecret(strings.TrimSpace(out), target.inst.Token)
	if runErr != nil {
		res.Error = sanitizeGitSecret(runErr.Error(), target.inst.Token)
		return res, errors.New(res.Error)
	}

	res.OK = true
	return res, nil
}

// Push runs a non-interactive, token-authenticated `git push`, optionally staging and
// committing dirty worktree changes (excluding state/done_*.md) before pushing, and
// optionally pushing tags.
func (s *Service) Push(ctx context.Context, repoPath string, req GitPushRequest) (GitSyncResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	res := GitSyncResult{
		Operation: "push",
	}

	dir, err := syncValidateRepoDir(repoPath)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}

	branch := strings.TrimSpace(req.Branch)
	if branch != "" {
		if err := syncValidateBranchName(branch); err != nil {
			res.Error = err.Error()
			return res, err
		}
	}

	target, err := s.syncResolveTarget(ctx, dir, req.InstanceID, req.Remote)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}
	res.Remote = target.remoteName
	res.InstanceID = target.inst.ID

	ctx, unlock := gitops.LockRepo(ctx, dir)
	defer unlock()

	var outputs []string

	// Optional auto-commit of dirty worktree before pushing (never commits state/done_*.md).
	if commitMsg := strings.TrimSpace(req.CommitMessage); commitMsg != "" {
		commitOut, commitErr := syncStageAndCommitDirty(ctx, dir, commitMsg)
		if commitErr != nil {
			res.Branch = branch
			if res.Branch == "" {
				res.Branch = syncCurrentBranch(ctx, dir)
			}
			res.CommitSHA = syncHeadShortSHA(ctx, dir)
			res.Error = sanitizeGitSecret(commitErr.Error(), target.inst.Token)
			return res, errors.New(res.Error)
		}
		if commitOut != "" {
			outputs = append(outputs, commitOut)
		}
	}

	if branch == "" {
		branch = syncCurrentBranch(ctx, dir)
	}
	if branch == "" || branch == "HEAD" {
		err := errors.New("aktueller Branch konnte nicht ermittelt werden (detached HEAD)")
		res.Error = err.Error()
		return res, err
	}
	if err := syncValidateBranchName(branch); err != nil {
		res.Error = err.Error()
		return res, err
	}
	res.Branch = branch

	buildPushCmd := func(useTransient bool) (args []string, authCfg []gitops.GitConfigKV, activeURL, remoteArg, authUsed string, err error) {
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
			return nil, nil, activeURL, remoteArg, authUsed, fmt.Errorf("ungültiges Remote-Ziel %q: darf nicht mit '-' beginnen", remoteArg)
		}

		if target.hasInst {
			authCfg, err = buildGitHTTPAuthConfig(target.inst, activeURL)
			if err != nil {
				return nil, nil, activeURL, remoteArg, authUsed, err
			}
		}

		args = append(args, "push")
		if req.SetUpstream && !useTransient {
			args = append(args, "-u")
		}
		if req.ForceWithLease {
			args = append(args, "--force-with-lease")
		}
		args = append(args, "--", remoteArg, branch)
		return args, authCfg, activeURL, remoteArg, authUsed, nil
	}

	useTransient := req.UseTokenHTTPS && isSSHURL(target.remoteURL) && target.hasToken && target.transientHTTPSURL != ""
	args, authCfg, _, remoteArg, authUsed, buildErr := buildPushCmd(useTransient)
	if buildErr != nil {
		res.AuthUsed = authUsed
		res.Error = buildErr.Error()
		return res, buildErr
	}

	pushOut, runErr := syncRunGitConfig(ctx, dir, syncGitNetworkTimeout, target.inst.Token, authCfg, true, args...)
	if runErr != nil && !useTransient && !req.UseTokenHTTPS && isSSHURL(target.remoteURL) && target.hasToken && target.transientHTTPSURL != "" && syncIsSSHAuthError(runErr.Error()) {
		if retryArgs, retryCfg, _, retryRemoteArg, retryAuth, retryBuildErr := buildPushCmd(true); retryBuildErr == nil {
			useTransient = true
			authCfg = retryCfg
			remoteArg = retryRemoteArg
			authUsed = retryAuth
			pushOut, runErr = syncRunGitConfig(ctx, dir, syncGitNetworkTimeout, target.inst.Token, retryCfg, true, retryArgs...)
		}
	}

	if trimmed := strings.TrimSpace(pushOut); trimmed != "" {
		outputs = append(outputs, trimmed)
	}

	res.AuthUsed = authUsed
	res.CommitSHA = syncHeadShortSHA(ctx, dir)
	if runErr != nil {
		res.Output = sanitizeGitSecret(strings.Join(outputs, "\n"), target.inst.Token)
		res.Error = sanitizeGitSecret(runErr.Error(), target.inst.Token)
		return res, errors.New(res.Error)
	}

	if req.PushTags {
		tagOut, tagErr := syncRunGitConfig(ctx, dir, syncGitNetworkTimeout, target.inst.Token, authCfg, true, "push", "--tags", "--", remoteArg)
		if trimmed := strings.TrimSpace(tagOut); trimmed != "" {
			outputs = append(outputs, trimmed)
		}
		if tagErr != nil {
			res.Output = sanitizeGitSecret(strings.Join(outputs, "\n"), target.inst.Token)
			res.Error = sanitizeGitSecret(tagErr.Error(), target.inst.Token)
			return res, errors.New(res.Error)
		}
	}

	res.OK = true
	res.Output = sanitizeGitSecret(strings.Join(outputs, "\n"), target.inst.Token)
	return res, nil
}

// SwitchBranch switches to an existing local/remote tracking branch or creates a new branch.
func (s *Service) SwitchBranch(ctx context.Context, repoPath string, req SwitchBranchRequest) (GitSyncResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	res := GitSyncResult{
		Operation: "switch_branch",
	}

	dir, err := syncValidateRepoDir(repoPath)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}

	branch := strings.TrimSpace(req.Branch)
	if err := syncValidateBranchName(branch); err != nil {
		res.Error = err.Error()
		return res, err
	}
	startPoint := strings.TrimSpace(req.StartPoint)
	if startPoint != "" {
		if err := syncValidateStartPoint(startPoint); err != nil {
			res.Error = err.Error()
			return res, err
		}
	}

	ctx, unlock := gitops.LockRepo(ctx, dir)
	defer unlock()

	var (
		out    string
		runErr error
	)
	// A trailing "--" makes git treat the argument as a revision only, never as a file to restore.
	if req.Create {
		args := []string{"checkout", "-b", branch}
		if startPoint != "" {
			args = append(args, startPoint)
		}
		out, runErr = syncRunGitConfig(ctx, dir, syncGitLocalTimeout, "", nil, true, append(args, "--")...)
	} else {
		out, runErr = syncRunGitConfig(ctx, dir, syncGitLocalTimeout, "", nil, true, "checkout", branch, "--")
		// Only a missing local branch warrants the tracking fallback; otherwise keep git's real error.
		if runErr != nil && !syncLocalBranchExists(ctx, dir, branch) {
			// If branch only exists on remote (e.g. origin/<branch>), check out tracking branch.
			if trackingRef := syncFindRemoteTrackingBranch(ctx, dir, branch); trackingRef != "" {
				trackOut, trackErr := syncRunGitConfig(ctx, dir, syncGitLocalTimeout, "", nil, true, "checkout", "-t", trackingRef, "--")
				out = trackOut
				runErr = trackErr
			}
		}
	}

	res.Output = strings.TrimSpace(out)
	res.CommitSHA = syncHeadShortSHA(ctx, dir)
	if runErr != nil {
		res.Branch = syncCurrentBranch(ctx, dir)
		res.Error = runErr.Error()
		return res, runErr
	}

	res.OK = true
	res.Branch = syncCurrentBranch(ctx, dir)
	if res.Branch == "" {
		res.Branch = branch
	}
	return res, nil
}

func (s *Service) syncResolveTarget(ctx context.Context, dir, instanceID, remoteOverride string) (syncTargetInfo, error) {
	var info syncTargetInfo

	reqRemote := strings.TrimSpace(remoteOverride)
	if reqRemote != "" {
		if err := syncValidateRemoteName(reqRemote); err != nil {
			return info, err
		}
		out, err := runServiceGit(ctx, dir, syncGitLocalTimeout, "", "remote", "get-url", reqRemote)
		if err != nil {
			return info, fmt.Errorf("Git-Remote '%s' konnte nicht gelesen werden: %w", reqRemote, err)
		}
		info.remoteName = reqRemote
		info.remoteURL = strings.TrimSpace(out)
		if info.remoteURL == "" {
			return info, fmt.Errorf("Git-Remote '%s' hat keine URL", reqRemote)
		}
	} else {
		name, rawURL, err := detectGitRemoteURL(ctx, dir)
		if err != nil {
			return info, err
		}
		if err := syncValidateRemoteName(name); err != nil {
			return info, err
		}
		info.remoteName = name
		info.remoteURL = rawURL
	}

	parsed, parseErr := ParseRemoteURL(info.remoteURL)
	if parseErr == nil {
		info.fullPath = parsed.FullPath
	}

	instID := strings.TrimSpace(instanceID)
	if instID != "" {
		if s == nil || s.store == nil {
			return info, errors.New("Git-Forge-Service ist nicht initialisiert")
		}
		raw, ok := s.store.GetRaw(instID)
		if !ok {
			return info, fmt.Errorf("Git-Forge-Instanz nicht gefunden: %s", instID)
		}
		if err := verifyInstanceHostMatch(raw, info.remoteURL); err != nil {
			return info, err
		}
		info.inst = raw
		info.hasInst = true
	} else if s != nil && s.store != nil {
		if parseErr == nil {
			if raw, ok := s.store.FindByHost(parsed.Host); ok {
				info.inst = raw
				info.hasInst = true
			}
		} else {
			detected := s.detectRepoFromRemoteURL(dir, info.remoteURL)
			if detected.FullPath != "" && info.fullPath == "" {
				info.fullPath = detected.FullPath
			}
			if detected.InstanceID != "" {
				if raw, ok := s.store.GetRaw(detected.InstanceID); ok {
					info.inst = raw
					info.hasInst = true
				}
			}
		}
	}

	info.inst, info.hasInst = resolveEffectiveInstance(info.inst, info.hasInst, parsed, parseErr == nil)
	info.hasToken = info.hasInst && strings.TrimSpace(info.inst.Token) != ""
	if info.hasInst && parseErr == nil {
		adjusted := ApplyInstanceBasePath(parsed, NormalizeBaseURL(info.inst.Provider, info.inst.BaseURL))
		info.fullPath = adjusted.FullPath
	}

	if info.hasInst && info.fullPath != "" {
		info.transientHTTPSURL = buildTransientHTTPSURL(info.inst, info.fullPath)
	}

	return info, nil
}

func syncDetermineAuthMode(remoteURL string, hasToken bool) string {
	switch {
	case isHTTPURL(remoteURL) && hasToken:
		return "pat-https"
	case isSSHURL(remoteURL) && hasToken:
		return "pat-https-fallback"
	case isSSHURL(remoteURL):
		return "ssh"
	default:
		return "anonymous"
	}
}

func syncAuthUsedForDirect(remoteURL string, hasToken bool) string {
	switch {
	case isHTTPURL(remoteURL) && hasToken:
		return "pat-https"
	case isSSHURL(remoteURL):
		return "ssh"
	default:
		return "anonymous"
	}
}

func syncIsSSHAuthError(errMsg string) bool {
	lower := strings.ToLower(errMsg)
	for _, needle := range []string{
		"permission denied",
		"publickey",
		"host key verification failed",
		"could not read from remote repository",
		"authentication failed",
		"no such identity",
		"too many authentication failures",
		"ssh_askpass",
		"bad permissions",
		"cannot run ssh",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func syncSanitizeDisplayRemoteURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if parsed, err := ParseRemoteURL(trimmed); err == nil && parsed.RawURL != "" {
		return gitops.SanitizeURL(parsed.RawURL)
	}
	return gitops.SanitizeURL(trimmed)
}

func syncValidateRepoDir(repoPath string) (string, error) {
	dir := strings.TrimSpace(repoPath)
	if dir == "" {
		return "", errors.New("Repository-Pfad fehlt")
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return "", fmt.Errorf("Verzeichnis existiert nicht: %s", dir)
	}
	return dir, nil
}

func syncValidateRemoteName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return errors.New("Remote-Name darf nicht leer sein")
	}
	if strings.HasPrefix(trimmed, "-") {
		return fmt.Errorf("ungültiger Remote-Name %q: darf nicht mit '-' beginnen", trimmed)
	}
	if strings.Contains(trimmed, "..") || strings.ContainsAny(trimmed, "/\\ \t\r\n\x00") {
		return fmt.Errorf("ungültiger Remote-Name: %q", trimmed)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return fmt.Errorf("ungültiger Remote-Name %q: enthält Steuerzeichen", trimmed)
		}
	}
	return nil
}

func syncValidateBranchName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return errors.New("Branch-Name darf nicht leer sein")
	}
	if strings.HasPrefix(trimmed, "-") {
		return fmt.Errorf("ungültiger Branch-Name %q: darf nicht mit '-' beginnen", trimmed)
	}
	if trimmed == "@" || strings.HasPrefix(trimmed, "/") || strings.HasSuffix(trimmed, "/") || strings.HasSuffix(trimmed, ".") || strings.HasSuffix(trimmed, ".lock") {
		return fmt.Errorf("ungültiger Branch-Name: %q", trimmed)
	}
	if strings.Contains(trimmed, "..") || strings.Contains(trimmed, "@{") || strings.Contains(trimmed, "//") {
		return fmt.Errorf("ungültiger Branch-Name: %q", trimmed)
	}
	if strings.ContainsAny(trimmed, " \t\r\n\x00\\~^:?*[") {
		return fmt.Errorf("ungültiger Branch-Name: %q", trimmed)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return fmt.Errorf("ungültiger Branch-Name %q: enthält ungültige Zeichen", trimmed)
		}
	}
	return nil
}

func syncValidateStartPoint(ref string) error {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return nil
	}
	if strings.HasPrefix(trimmed, "-") {
		return fmt.Errorf("ungültiger Startpunkt %q: darf nicht mit '-' beginnen", trimmed)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return fmt.Errorf("ungültiger Startpunkt %q: enthält ungültige Zeichen", trimmed)
		}
	}
	return nil
}

func syncStageAndCommitDirty(ctx context.Context, dir, commitMessage string) (string, error) {
	st := gitops.WorkingStatus(ctx, dir)
	if !st.IsGitRepo {
		return "", errors.New("Ordner ist kein Git-Repository")
	}
	if st.Clean {
		return "", nil
	}

	if _, err := syncRunGitConfig(ctx, dir, syncGitLocalTimeout, "", nil, true, "add", "-A"); err != nil {
		return "", fmt.Errorf("git add fehlgeschlagen: %w", err)
	}

	// Unstage any ephemeral state/done_*.md marker files before committing.
	if stagedOut, err := runServiceGit(ctx, dir, syncGitLocalTimeout, "", "diff", "--cached", "--name-only", "-z"); err == nil && stagedOut != "" {
		var doneFiles []string
		for _, entry := range strings.Split(stagedOut, "\x00") {
			if entry == "" {
				continue
			}
			norm := filepath.ToSlash(entry)
			if matched, mErr := path.Match("state/done_*.md", norm); mErr == nil && matched {
				doneFiles = append(doneFiles, entry)
			}
		}
		if len(doneFiles) > 0 {
			resetArgs := append([]string{"reset", "-q", "HEAD", "--"}, doneFiles...)
			if _, rErr := syncRunGitConfig(ctx, dir, syncGitLocalTimeout, "", nil, true, resetArgs...); rErr != nil {
				// Fallback for unborn branches without HEAD yet.
				rmArgs := append([]string{"rm", "--cached", "-q", "--"}, doneFiles...)
				_, _ = syncRunGitConfig(ctx, dir, syncGitLocalTimeout, "", nil, true, rmArgs...)
			}
		}
	}

	commitOut, err := syncRunGitConfig(ctx, dir, syncGitLocalTimeout, "", nil, true, "commit", "-m", commitMessage)
	if err != nil {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "nothing to commit") || strings.Contains(lower, "nothing added to commit") {
			return "", nil
		}
		return "", fmt.Errorf("git commit fehlgeschlagen: %w", err)
	}
	return strings.TrimSpace(commitOut), nil
}

func syncCurrentBranch(ctx context.Context, dir string) string {
	if out, err := runServiceGit(ctx, dir, syncGitLocalTimeout, "", "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		if b := strings.TrimSpace(out); b != "" {
			return b
		}
	}
	if out, err := runServiceGit(ctx, dir, syncGitLocalTimeout, "", "symbolic-ref", "--short", "HEAD"); err == nil {
		return strings.TrimSpace(out)
	}
	return ""
}

func syncHeadShortSHA(ctx context.Context, dir string) string {
	if out, err := runServiceGit(ctx, dir, syncGitLocalTimeout, "", "rev-parse", "--short", "HEAD"); err == nil {
		return strings.TrimSpace(out)
	}
	return ""
}

func syncResolvePullBranch(ctx context.Context, dir, remoteName, currentBranch string) string {
	if upOut, err := runServiceGit(ctx, dir, syncGitLocalTimeout, "", "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); err == nil {
		upstream := strings.TrimSpace(upOut)
		prefix := remoteName + "/"
		if strings.HasPrefix(upstream, prefix) {
			if b := strings.TrimPrefix(upstream, prefix); b != "" {
				return b
			}
		}
	}
	if currentBranch != "" && currentBranch != "HEAD" {
		return currentBranch
	}
	return ""
}

func syncLocalBranchExists(ctx context.Context, dir, branch string) bool {
	_, err := syncRunGitConfig(ctx, dir, syncGitLocalTimeout, "", nil, false, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

func syncFindRemoteTrackingBranch(ctx context.Context, dir, branch string) string {
	candidates := []string{"origin"}
	if remoteName, _, err := detectGitRemoteURL(ctx, dir); err == nil && remoteName != "" && remoteName != "origin" {
		candidates = append(candidates, remoteName)
	}
	for _, remote := range candidates {
		ref := fmt.Sprintf("refs/remotes/%s/%s", remote, branch)
		if _, err := runServiceGit(ctx, dir, syncGitLocalTimeout, "", "show-ref", "--verify", "--quiet", ref); err == nil {
			return ref
		}
	}
	return ""
}

func syncSplitNonEmptyLines(raw string) []string {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func syncRunGitConfig(ctx context.Context, dir string, timeout time.Duration, secretToRedact string, cfg []gitops.GitConfigKV, mutating bool, args ...string) (string, error) {
	var secrets []string
	if tok := strings.TrimSpace(secretToRedact); tok != "" {
		secrets = []string{tok}
	}
	res, err := gitops.RunGit(ctx, gitops.RunOptions{
		Dir:           dir,
		Timeout:       timeout,
		Config:        cfg,
		Mutating:      mutating,
		RedactSecrets: secrets,
	}, args...)
	combined := sanitizeGitSecret(res.Combined(), secretToRedact)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return combined, fmt.Errorf("Zeitüberschreitung nach %s", timeout)
		}
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(res.Stdout)
		}
		if msg == "" {
			msg = err.Error()
		}
		return combined, errors.New(sanitizeGitSecret(msg, secretToRedact))
	}
	return combined, nil
}
