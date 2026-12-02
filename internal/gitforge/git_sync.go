package gitforge

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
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

	repoStatus := gitops.Status(ctx, dir)
	res.IsGitRepo = repoStatus.IsGitRepo
	res.Branch = repoStatus.Branch
	res.Clean = repoStatus.Clean
	res.DirtyCount = len(repoStatus.ChangedFiles)
	if !repoStatus.IsGitRepo {
		res.Error = "Ordner ist kein Git-Repository"
		return res, nil
	}
	if repoStatus.Error != "" {
		res.Error = repoStatus.Error
	}

	// Local branches
	if out, bErr := runServiceGit(ctx, dir, syncGitLocalTimeout, "", "branch", "--format=%(refname:short)"); bErr == nil {
		res.LocalBranches = syncSplitNonEmptyLines(out)
	}

	// Local tags (newest semver/version refname first)
	if out, tErr := runServiceGit(ctx, dir, syncGitLocalTimeout, "", "tag", "--sort=-v:refname"); tErr == nil {
		res.LocalTags = syncSplitNonEmptyLines(out)
		if len(res.LocalTags) > 0 {
			res.LatestTag = res.LocalTags[0]
		}
	}

	// Upstream tracking branch and ahead/behind counts
	if upOut, uErr := runServiceGit(ctx, dir, syncGitLocalTimeout, "", "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); uErr == nil {
		if upstream := strings.TrimSpace(upOut); upstream != "" {
			res.Upstream = upstream
			if cntOut, cErr := runServiceGit(ctx, dir, syncGitLocalTimeout, "", "rev-list", "--left-right", "--count", "HEAD...@{u}"); cErr == nil {
				fields := strings.Fields(cntOut)
				if len(fields) == 2 {
					res.Ahead, _ = strconv.Atoi(fields[0])
					res.Behind, _ = strconv.Atoi(fields[1])
				}
			}
		}
	}

	// Remote name & URL
	if remoteName, remoteURL, rErr := detectGitRemoteURL(ctx, dir); rErr == nil {
		res.RemoteName = remoteName
		res.RemoteURL = syncSanitizeDisplayRemoteURL(remoteURL)
	}

	// Forge instance & detection resolution
	instID := strings.TrimSpace(instanceID)
	if instID != "" {
		_, detected, resolveErr := s.ResolveClient(ctx, dir, instID, "")
		if resolveErr != nil {
			res.Error = resolveErr.Error()
			return res, resolveErr
		}
		res.Detected = detected.Detected
		res.Provider = detected.Provider
		res.InstanceID = detected.InstanceID
		res.InstanceName = detected.InstanceName
		res.BaseURL = detected.BaseURL
		res.FullPath = detected.FullPath
		res.WebURL = detected.WebURL
		res.HasToken = detected.HasAuth
		if detected.RemoteURL != "" && res.RemoteURL == "" {
			res.RemoteURL = detected.RemoteURL
		}
		if s != nil && s.store != nil {
			if raw, ok := s.store.GetRaw(instID); ok {
				res.HasToken = strings.TrimSpace(raw.Token) != ""
			}
		}
	} else {
		detected := s.DetectRepo(ctx, dir)
		res.Detected = detected.Detected
		res.Provider = detected.Provider
		res.InstanceID = detected.InstanceID
		res.InstanceName = detected.InstanceName
		res.BaseURL = detected.BaseURL
		res.FullPath = detected.FullPath
		res.WebURL = detected.WebURL
		res.HasToken = detected.HasAuth
		if detected.RemoteURL != "" {
			res.RemoteURL = detected.RemoteURL
		}
		if detected.InstanceID != "" && s != nil && s.store != nil {
			if raw, ok := s.store.GetRaw(detected.InstanceID); ok {
				res.HasToken = strings.TrimSpace(raw.Token) != ""
			}
		}
	}

	res.AuthMode = syncDetermineAuthMode(res.RemoteURL, res.HasToken)
	return res, nil
}

// Fetch runs a non-interactive, token-authenticated `git fetch` against the resolved remote.
// Credentials are injected strictly in-memory and never persisted to .git/config.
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

	buildFetchArgs := func(useTransient bool) (args []string, authUsed string) {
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

		args = append(args, syncBuildAuthArgs(target.inst, activeURL)...)
		args = append(args, "fetch")
		if req.Prune {
			args = append(args, "--prune")
		}
		if req.Tags {
			args = append(args, "--tags")
		}
		args = append(args, remoteArg)
		if useTransient && target.remoteName != "" {
			args = append(args, fmt.Sprintf("+refs/heads/*:refs/remotes/%s/*", target.remoteName))
		}
		return args, authUsed
	}

	useTransient := req.UseTokenHTTPS && syncIsSSHURL(target.remoteURL) && target.hasToken && target.transientHTTPSURL != ""
	args, authUsed := buildFetchArgs(useTransient)

	out, runErr := syncRunGit(ctx, dir, syncGitNetworkTimeout, target.inst.Token, args...)
	if runErr != nil && !useTransient && !req.UseTokenHTTPS && syncIsSSHURL(target.remoteURL) && target.hasToken && target.transientHTTPSURL != "" && syncIsSSHAuthError(runErr.Error()) {
		retryArgs, retryAuth := buildFetchArgs(true)
		retryOut, retryErr := syncRunGit(ctx, dir, syncGitNetworkTimeout, target.inst.Token, retryArgs...)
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

	currentBranch := syncCurrentBranch(ctx, dir)
	pullBranch := branch
	if pullBranch == "" {
		pullBranch = syncResolvePullBranch(ctx, dir, target.remoteName, currentBranch)
	}
	if pullBranch != "" {
		res.Branch = pullBranch
	} else {
		res.Branch = currentBranch
	}

	buildPullArgs := func(useTransient bool) (args []string, authUsed string, err error) {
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

		args = append(args, syncBuildAuthArgs(target.inst, activeURL)...)
		args = append(args, "pull")
		if req.Rebase {
			args = append(args, "--rebase")
		}
		if req.Autostash {
			args = append(args, "--autostash")
		}
		args = append(args, remoteArg)

		if useTransient {
			refBranch := pullBranch
			if refBranch == "" || refBranch == "HEAD" {
				return nil, authUsed, errors.New("aktueller Branch konnte für HTTPS-Pull nicht ermittelt werden")
			}
			args = append(args, refBranch)
		} else if pullBranch != "" && pullBranch != "HEAD" {
			args = append(args, pullBranch)
		}
		return args, authUsed, nil
	}

	useTransient := req.UseTokenHTTPS && syncIsSSHURL(target.remoteURL) && target.hasToken && target.transientHTTPSURL != ""
	args, authUsed, buildErr := buildPullArgs(useTransient)
	if buildErr != nil {
		res.AuthUsed = authUsed
		res.Error = buildErr.Error()
		return res, buildErr
	}

	out, runErr := syncRunGit(ctx, dir, syncGitNetworkTimeout, target.inst.Token, args...)
	if runErr != nil && !useTransient && !req.UseTokenHTTPS && syncIsSSHURL(target.remoteURL) && target.hasToken && target.transientHTTPSURL != "" && syncIsSSHAuthError(runErr.Error()) {
		if retryArgs, retryAuth, retryBuildErr := buildPullArgs(true); retryBuildErr == nil {
			retryOut, retryErr := syncRunGit(ctx, dir, syncGitNetworkTimeout, target.inst.Token, retryArgs...)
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

	buildPushArgs := func(useTransient bool) (args []string, activeURL, remoteArg, authUsed string) {
		if useTransient {
			activeURL = target.transientHTTPSURL
			remoteArg = target.transientHTTPSURL
			authUsed = "pat-https-override"
		} else {
			activeURL = target.remoteURL
			remoteArg = target.remoteName
			authUsed = syncAuthUsedForDirect(target.remoteURL, target.hasToken)
		}

		args = append(args, syncBuildAuthArgs(target.inst, activeURL)...)
		args = append(args, "push")
		if req.SetUpstream && !useTransient {
			args = append(args, "-u")
		}
		if req.ForceWithLease {
			args = append(args, "--force-with-lease")
		}
		args = append(args, remoteArg, branch)
		return args, activeURL, remoteArg, authUsed
	}

	useTransient := req.UseTokenHTTPS && syncIsSSHURL(target.remoteURL) && target.hasToken && target.transientHTTPSURL != ""
	args, activeURL, remoteArg, authUsed := buildPushArgs(useTransient)

	pushOut, runErr := syncRunGit(ctx, dir, syncGitNetworkTimeout, target.inst.Token, args...)
	if runErr != nil && !useTransient && !req.UseTokenHTTPS && syncIsSSHURL(target.remoteURL) && target.hasToken && target.transientHTTPSURL != "" && syncIsSSHAuthError(runErr.Error()) {
		useTransient = true
		args, activeURL, remoteArg, authUsed = buildPushArgs(true)
		pushOut, runErr = syncRunGit(ctx, dir, syncGitNetworkTimeout, target.inst.Token, args...)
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
		tagArgs := append(syncBuildAuthArgs(target.inst, activeURL), "push", remoteArg, "--tags")
		tagOut, tagErr := syncRunGit(ctx, dir, syncGitNetworkTimeout, target.inst.Token, tagArgs...)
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

	var (
		out    string
		runErr error
	)
	if req.Create {
		args := []string{"checkout", "-b", branch}
		if startPoint != "" {
			args = append(args, startPoint)
		}
		out, runErr = syncRunGit(ctx, dir, syncGitLocalTimeout, "", args...)
	} else {
		out, runErr = syncRunGit(ctx, dir, syncGitLocalTimeout, "", "checkout", branch)
		if runErr != nil {
			// If branch only exists on remote (e.g. origin/<branch>), check out tracking branch.
			if trackingRef := syncFindRemoteTrackingBranch(ctx, dir, branch); trackingRef != "" {
				trackOut, trackErr := syncRunGit(ctx, dir, syncGitLocalTimeout, "", "checkout", "-t", trackingRef)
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
		info.inst = raw
		info.hasInst = true
		info.hasToken = strings.TrimSpace(raw.Token) != ""
	} else if s != nil && s.store != nil {
		if parseErr == nil {
			if raw, ok := s.store.FindByHost(parsed.Host); ok {
				info.inst = raw
				info.hasInst = true
				info.hasToken = strings.TrimSpace(raw.Token) != ""
			}
		} else {
			detected := s.DetectRepo(ctx, dir)
			if detected.FullPath != "" && info.fullPath == "" {
				info.fullPath = detected.FullPath
			}
			if detected.InstanceID != "" {
				if raw, ok := s.store.GetRaw(detected.InstanceID); ok {
					info.inst = raw
					info.hasInst = true
					info.hasToken = strings.TrimSpace(raw.Token) != ""
				}
			}
		}
	}

	if info.hasInst && info.fullPath != "" {
		info.transientHTTPSURL = syncBuildTransientHTTPSURL(info.inst, info.fullPath)
	}

	return info, nil
}

// syncBuildAuthArgs constructs in-memory `-c` git arguments for HTTP(S) authentication.
// It disables interactive/system credential helpers when injecting a PAT and optionally
// disables TLS verification for self-signed instances.
func syncBuildAuthArgs(inst InstanceConfig, targetURL string) []string {
	if !syncIsHTTPURL(targetURL) {
		return nil
	}

	var args []string
	if tok := strings.TrimSpace(inst.Token); tok != "" {
		user := "oauth2"
		if inst.Provider == ProviderGitHub {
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

// syncBuildTransientHTTPSURL derives a transient HTTPS clone/sync URL (<baseURL>/<fullPath>.git)
// for a configured forge instance without modifying .git/config.
func syncBuildTransientHTTPSURL(inst InstanceConfig, fullPath string) string {
	baseURL := strings.TrimRight(strings.TrimSpace(NormalizeBaseURL(inst.Provider, inst.BaseURL)), "/")
	if !syncIsHTTPURL(baseURL) {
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

func syncIsHTTPURL(rawURL string) bool {
	lower := strings.ToLower(strings.TrimSpace(rawURL))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func syncIsSSHURL(rawURL string) bool {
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

func syncDetermineAuthMode(remoteURL string, hasToken bool) string {
	switch {
	case syncIsHTTPURL(remoteURL) && hasToken:
		return "pat-https"
	case syncIsSSHURL(remoteURL) && hasToken:
		return "pat-https-fallback"
	case syncIsSSHURL(remoteURL):
		return "ssh"
	default:
		return "anonymous"
	}
}

func syncAuthUsedForDirect(remoteURL string, hasToken bool) string {
	switch {
	case syncIsHTTPURL(remoteURL) && hasToken:
		return "pat-https"
	case syncIsSSHURL(remoteURL):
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
		return parsed.RawURL
	}
	return trimmed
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
	st := gitops.Status(ctx, dir)
	if !st.IsGitRepo {
		return "", errors.New("Ordner ist kein Git-Repository")
	}
	if st.Clean {
		return "", nil
	}

	if _, err := syncRunGit(ctx, dir, syncGitLocalTimeout, "", "add", "-A"); err != nil {
		return "", fmt.Errorf("git add fehlgeschlagen: %w", err)
	}

	// Unstage any ephemeral state/done_*.md marker files before committing.
	if stagedOut, err := runServiceGit(ctx, dir, syncGitLocalTimeout, "", "diff", "--cached", "--name-only"); err == nil {
		var doneFiles []string
		for _, line := range syncSplitNonEmptyLines(stagedOut) {
			norm := filepath.ToSlash(line)
			if matched, mErr := path.Match("state/done_*.md", norm); mErr == nil && matched {
				doneFiles = append(doneFiles, line)
			}
		}
		if len(doneFiles) > 0 {
			resetArgs := append([]string{"reset", "-q", "HEAD", "--"}, doneFiles...)
			if _, rErr := syncRunGit(ctx, dir, syncGitLocalTimeout, "", resetArgs...); rErr != nil {
				// Fallback for unborn branches without HEAD yet.
				rmArgs := append([]string{"rm", "--cached", "-q", "--"}, doneFiles...)
				_, _ = syncRunGit(ctx, dir, syncGitLocalTimeout, "", rmArgs...)
			}
		}
	}

	commitOut, err := syncRunGit(ctx, dir, syncGitLocalTimeout, "", "commit", "-m", commitMessage)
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

func syncFindRemoteTrackingBranch(ctx context.Context, dir, branch string) string {
	candidates := []string{"origin"}
	if remoteName, _, err := detectGitRemoteURL(ctx, dir); err == nil && remoteName != "" && remoteName != "origin" {
		candidates = append(candidates, remoteName)
	}
	for _, remote := range candidates {
		ref := fmt.Sprintf("refs/remotes/%s/%s", remote, branch)
		if _, err := runServiceGit(ctx, dir, syncGitLocalTimeout, "", "show-ref", "--verify", "--quiet", ref); err == nil {
			return remote + "/" + branch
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

func syncCombineOutput(stdout, stderr string) string {
	sOut := strings.TrimSpace(stdout)
	sErr := strings.TrimSpace(stderr)
	switch {
	case sOut != "" && sErr != "":
		return sOut + "\n" + sErr
	case sOut != "":
		return sOut
	default:
		return sErr
	}
}

func syncRunGit(ctx context.Context, dir string, timeout time.Duration, secretToRedact string, args ...string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "git", args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader("")
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=never",
		"LC_ALL=C",
	)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	combined := sanitizeGitSecret(syncCombineOutput(stdout.String(), stderr.String()), secretToRedact)
	if err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return combined, fmt.Errorf("Zeitüberschreitung nach %s", timeout)
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return combined, errors.New(sanitizeGitSecret(msg, secretToRedact))
	}
	return combined, nil
}
