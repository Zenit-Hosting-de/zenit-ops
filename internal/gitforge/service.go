package gitforge

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

const (
	serviceGitDetectTimeout = 4 * time.Second
	serviceGitCloneTimeout  = 120 * time.Second
	serviceGitPushTimeout   = 120 * time.Second
)

// Service coordinates configured GitHub and GitLab instances, repository detection,
// cloning, and worktree pull/merge request workflows.
type Service struct {
	store *Store
}

// NewService initializes a forge Service backed by a persistent Store in dataDir.
func NewService(dataDir string) (*Service, error) {
	store, err := NewStore(dataDir)
	if err != nil {
		return nil, err
	}
	return &Service{store: store}, nil
}

// Store returns the underlying persistent forge instance store.
func (s *Service) Store() *Store {
	if s == nil {
		return nil
	}
	return s.store
}

// NewClient constructs a GitHubClient or GitLabClient according to inst.Provider.
func NewClient(inst InstanceConfig) (Client, error) {
	provider := ProviderType(strings.ToLower(strings.TrimSpace(string(inst.Provider))))
	cfg := inst
	cfg.Provider = provider

	switch provider {
	case ProviderGitHub:
		return NewGitHubClient(cfg), nil
	case ProviderGitLab:
		return NewGitLabClient(cfg), nil
	default:
		return nil, fmt.Errorf("unbekannter Git-Forge-Provider: %q", inst.Provider)
	}
}

// NewClient constructs a GitHubClient or GitLabClient according to inst.Provider.
func (s *Service) NewClient(inst InstanceConfig) (Client, error) {
	return NewClient(inst)
}

// ClientForInstance loads a configured instance (including its raw PAT) by ID and returns
// a ready Client together with a masked InstanceConfig safe for external responses.
func (s *Service) ClientForInstance(instanceID string) (Client, InstanceConfig, error) {
	if s == nil || s.store == nil {
		return nil, InstanceConfig{}, errors.New("Git-Forge-Service ist nicht initialisiert")
	}
	id := strings.TrimSpace(instanceID)
	if id == "" {
		return nil, InstanceConfig{}, errors.New("Instanz-ID darf nicht leer sein")
	}

	raw, ok := s.store.GetRaw(id)
	if !ok {
		return nil, InstanceConfig{}, fmt.Errorf("Git-Forge-Instanz nicht gefunden: %s", id)
	}

	client, err := NewClient(raw)
	if err != nil {
		return nil, InstanceConfig{}, err
	}
	return client, maskInstance(raw), nil
}

// TestInstance runs a live connectivity & authentication test against a stored instance
// and caches the resolved username back into the Store on success.
func (s *Service) TestInstance(ctx context.Context, instanceID string) (ConnectionTestResult, error) {
	id := strings.TrimSpace(instanceID)
	client, _, err := s.ClientForInstance(id)
	if err != nil {
		return ConnectionTestResult{
			OK:         false,
			InstanceID: id,
			Error:      err.Error(),
		}, err
	}

	res := client.TestConnection(ctx)
	if strings.TrimSpace(res.InstanceID) == "" {
		res.InstanceID = id
	}
	if res.OK && strings.TrimSpace(res.Username) != "" {
		s.store.SetUsername(id, strings.TrimSpace(res.Username))
	}
	return res, nil
}

// DetectRepo inspects the Git remotes of repoPath and matches the repository to a configured
// forge instance (or an implicit github.com / gitlab.com instance if unconfigured).
func (s *Service) DetectRepo(ctx context.Context, repoPath string) DetectedForgeRepo {
	dir := strings.TrimSpace(repoPath)
	res := DetectedForgeRepo{
		RepoPath: dir,
	}
	if dir == "" {
		res.Error = "Repository-Pfad fehlt"
		return res
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		res.Error = fmt.Sprintf("Verzeichnis existiert nicht: %s", dir)
		return res
	}

	_, rawURL, err := detectGitRemoteURL(ctx, dir)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	return s.detectRepoFromRemoteURL(dir, rawURL)
}

func (s *Service) detectRepoFromRemoteURL(dir, rawURL string) DetectedForgeRepo {
	res := DetectedForgeRepo{
		RepoPath:  dir,
		RemoteURL: gitops.SanitizeURL(rawURL),
	}

	parsed, err := ParseRemoteURL(rawURL)
	if err != nil {
		res.Error = fmt.Sprintf("Git-Remote-URL konnte nicht geparst werden: %v", err)
		return res
	}
	res.RemoteURL = gitops.SanitizeURL(parsed.RawURL)
	res.Owner = parsed.Owner
	res.Repo = parsed.Repo
	res.FullPath = parsed.FullPath

	if s != nil && s.store != nil {
		if matched, ok := s.store.FindByHost(parsed.Host); ok {
			baseURL := NormalizeBaseURL(matched.Provider, matched.BaseURL)
			if baseURL == "" {
				baseURL = parsed.BaseURL
			}
			adjusted := ApplyInstanceBasePath(parsed, baseURL)
			res.Owner = adjusted.Owner
			res.Repo = adjusted.Repo
			res.FullPath = adjusted.FullPath
			res.Detected = true
			res.Provider = matched.Provider
			res.InstanceID = matched.ID
			res.InstanceName = matched.Name
			res.BaseURL = baseURL
			hasTok := matched.HasToken || strings.TrimSpace(matched.Token) != ""
			if !hasTok {
				if tok, _ := resolveEffectiveAuthToken(matched); tok != "" {
					hasTok = true
				}
			}
			res.HasAuth = hasTok
			res.WebURL = buildForgeWebURL(baseURL, adjusted.FullPath)
			return res
		}
	}

	if parsed.ProviderGuess == ProviderGitHub || parsed.ProviderGuess == ProviderGitLab {
		implicit := buildImplicitInstance(parsed.ProviderGuess, parsed.BaseURL)
		res.Detected = true
		res.Provider = implicit.Provider
		res.InstanceID = ""
		res.InstanceName = implicit.Name
		res.BaseURL = implicit.BaseURL
		tok, _ := resolveEffectiveAuthToken(implicit)
		res.HasAuth = tok != ""
		res.WebURL = buildForgeWebURL(implicit.BaseURL, parsed.FullPath)
		return res
	}

	res.Detected = false
	res.BaseURL = parsed.BaseURL
	res.WebURL = buildForgeWebURL(parsed.BaseURL, parsed.FullPath)
	res.Error = fmt.Sprintf(
		"Unbekannter Git-Host '%s' — bitte unter /git-forge als GitLab- oder GitHub-Enterprise-Instanz anlegen",
		parsed.Host,
	)
	return res
}

// DetectWorkspace detects forge repositories for a single-repo workspace or all layers
// of a multi-repo solution workspace.
func (s *Service) DetectWorkspace(ctx context.Context, ws config.Workspace) []DetectedForgeRepo {
	if len(ws.Layers) == 0 {
		d := s.DetectRepo(ctx, ws.Path)
		d.LayerID = "root"
		d.LayerName = strings.TrimSpace(ws.Name)
		if d.LayerName == "" {
			d.LayerName = "root"
		}
		return []DetectedForgeRepo{d}
	}

	out := make([]DetectedForgeRepo, 0, len(ws.Layers))
	for _, layer := range ws.Layers {
		resolvedPath := config.ResolveLayerPath(ws.Path, layer.Path, layer.Role)
		d := s.DetectRepo(ctx, resolvedPath)
		d.LayerID = layer.ID
		d.LayerName = layer.Name
		out = append(out, d)
	}
	return out
}

// ResolveClient resolves a forge Client and DetectedForgeRepo either from an explicit
// instanceID (with optional fullPathOverride / repoPath detection) or automatically from repoPath.
func (s *Service) ResolveClient(ctx context.Context, repoPath, instanceID, fullPathOverride string) (Client, DetectedForgeRepo, error) {
	instID := strings.TrimSpace(instanceID)
	dir := strings.TrimSpace(repoPath)
	fpOverride := strings.Trim(strings.TrimSpace(fullPathOverride), "/")

	if instID != "" {
		if s == nil || s.store == nil {
			return nil, DetectedForgeRepo{}, errors.New("Git-Forge-Service ist nicht initialisiert")
		}
		raw, ok := s.store.GetRaw(instID)
		if !ok {
			return nil, DetectedForgeRepo{}, fmt.Errorf("Git-Forge-Instanz nicht gefunden: %s", instID)
		}
		client, err := NewClient(raw)
		if err != nil {
			return nil, DetectedForgeRepo{}, err
		}

		var detected DetectedForgeRepo
		if dir != "" {
			detected = s.DetectRepo(ctx, dir)
		}

		baseURL := NormalizeBaseURL(raw.Provider, raw.BaseURL)
		detected.RepoPath = dir
		detected.Provider = raw.Provider
		detected.InstanceID = raw.ID
		detected.InstanceName = raw.Name
		detected.BaseURL = baseURL
		detected.HasAuth = raw.HasToken || strings.TrimSpace(raw.Token) != ""
		detected.Error = ""

		if fpOverride != "" {
			detected.FullPath = fpOverride
			detected.Owner, detected.Repo = splitForgeFullPath(fpOverride)
		}
		if detected.FullPath != "" {
			detected.Detected = true
			detected.WebURL = buildForgeWebURL(baseURL, detected.FullPath)
		} else {
			detected.Detected = false
		}
		return client, detected, nil
	}

	if dir == "" {
		return nil, DetectedForgeRepo{}, errors.New("Instanz-ID oder Repository-Pfad erforderlich")
	}

	detected := s.DetectRepo(ctx, dir)
	if fpOverride != "" {
		detected.FullPath = fpOverride
		detected.Owner, detected.Repo = splitForgeFullPath(fpOverride)
		if detected.BaseURL != "" {
			detected.WebURL = buildForgeWebURL(detected.BaseURL, detected.FullPath)
		}
	}

	if !detected.Detected {
		if detected.Error != "" {
			return nil, detected, errors.New(detected.Error)
		}
		return nil, detected, errors.New("Kein Git-Forge-Repository erkannt")
	}

	var inst InstanceConfig
	if detected.InstanceID != "" {
		if s == nil || s.store == nil {
			return nil, detected, errors.New("Git-Forge-Service ist nicht initialisiert")
		}
		raw, ok := s.store.GetRaw(detected.InstanceID)
		if !ok {
			return nil, detected, fmt.Errorf("Git-Forge-Instanz nicht gefunden: %s", detected.InstanceID)
		}
		inst = raw
	} else {
		inst = buildImplicitInstance(detected.Provider, detected.BaseURL)
	}

	client, err := NewClient(inst)
	if err != nil {
		return nil, detected, err
	}
	return client, detected, nil
}

// CloneRepo clones a remote Git repository non-interactively into targetParentDir/folderName.
// When cloning over HTTP(S) with a configured instance PAT, authentication is injected
// strictly via URL-scoped GIT_CONFIG_* process environment variables and never exposed
// in CLI argv or written to .git/config.
func (s *Service) CloneRepo(ctx context.Context, instanceID, cloneURL, targetParentDir, folderName string) (CloneResult, error) {
	rawURL := strings.TrimSpace(cloneURL)
	if err := validateCloneURL(rawURL); err != nil {
		return CloneResult{}, err
	}

	parent := strings.TrimSpace(targetParentDir)
	if parent == "" {
		return CloneResult{}, errors.New("Zielverzeichnis darf nicht leer sein")
	}
	parentInfo, err := os.Stat(parent)
	if err != nil || !parentInfo.IsDir() {
		return CloneResult{}, fmt.Errorf("Zielverzeichnis existiert nicht: %s", parent)
	}
	cleanParent := filepath.Clean(parent)

	folder := strings.TrimSpace(folderName)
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
	if _, err := os.Stat(targetPath); err == nil {
		return CloneResult{}, fmt.Errorf("Zielordner existiert bereits: %s", targetPath)
	}

	var (
		inst      InstanceConfig
		hasInst   bool
		parsedURL ParsedRemote
		hasParsed bool
	)
	if parsed, parseErr := ParseRemoteURL(rawURL); parseErr == nil {
		parsedURL = parsed
		hasParsed = true
	}
	if id := strings.TrimSpace(instanceID); id != "" {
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
	} else if s != nil && s.store != nil && hasParsed {
		inst, hasInst = s.store.FindByHost(parsedURL.Host)
	}

	inst, hasInst = resolveEffectiveInstance(inst, hasInst, parsedURL, hasParsed)

	var authCfg []gitops.GitConfigKV
	if hasInst {
		var authErr error
		authCfg, authErr = buildGitHTTPAuthConfig(inst, rawURL)
		if authErr != nil {
			return CloneResult{}, authErr
		}
	}

	if _, err := runServiceGitConfig(ctx, cleanParent, serviceGitCloneTimeout, inst.Token, authCfg, false, "clone", "--", rawURL, targetPath); err != nil {
		return CloneResult{}, fmt.Errorf("git clone fehlgeschlagen: %w", err)
	}

	fullPath := ""
	if hasParsed {
		if hasInst {
			parsedURL = ApplyInstanceBasePath(parsedURL, NormalizeBaseURL(inst.Provider, inst.BaseURL))
		}
		fullPath = parsedURL.FullPath
	}

	branch, _ := runServiceGit(ctx, targetPath, serviceGitDetectTimeout, "", "rev-parse", "--abbrev-ref", "HEAD")
	branch = strings.TrimSpace(branch)

	return CloneResult{
		RepoPath: targetPath,
		FullPath: fullPath,
		CloneURL: gitops.SanitizeURL(rawURL),
		Branch:   branch,
		Message:  fmt.Sprintf("Repository erfolgreich nach %s geklont", targetPath),
	}, nil
}

// CreatePRForWorktree resolves the forge client for repoPath, pushes headBranch to origin
// (injecting URL-scoped HTTP auth headers via environment when applicable), and creates a Pull Request or Merge Request.
func (s *Service) CreatePRForWorktree(ctx context.Context, repoPath, baseBranch, headBranch, title, body string, draft bool) (PullRequest, error) {
	dir := strings.TrimSpace(repoPath)
	if dir == "" {
		return PullRequest{}, errors.New("Repository-Pfad fehlt")
	}

	prTitle := strings.TrimSpace(title)
	if prTitle == "" {
		return PullRequest{}, errors.New("Titel für Pull/Merge Request darf nicht leer sein")
	}

	head := strings.TrimSpace(headBranch)
	if head == "" {
		detectedHead, err := runServiceGit(ctx, dir, serviceGitDetectTimeout, "", "rev-parse", "--abbrev-ref", "HEAD")
		if err != nil {
			return PullRequest{}, fmt.Errorf("aktueller Branch konnte nicht ermittelt werden: %w", err)
		}
		head = strings.TrimSpace(detectedHead)
	}
	if err := syncValidateBranchName(head); err != nil || head == "HEAD" {
		return PullRequest{}, fmt.Errorf("ungültiger Head-Branch: %q", head)
	}

	base := strings.TrimSpace(baseBranch)
	if strings.HasPrefix(base, "-") {
		return PullRequest{}, fmt.Errorf("ungültiger Base-Branch: %q", base)
	}

	client, detected, err := s.ResolveClient(ctx, dir, "", "")
	if err != nil {
		return PullRequest{}, err
	}
	if strings.TrimSpace(detected.FullPath) == "" {
		return PullRequest{}, errors.New("Repository-Pfad auf dem Git-Forge konnte nicht bestimmt werden")
	}

	remoteName, remoteURL, err := detectGitRemoteURL(ctx, dir)
	if err != nil {
		return PullRequest{}, err
	}
	if err := syncValidateRemoteName(remoteName); err != nil {
		return PullRequest{}, err
	}

	var rawInst InstanceConfig
	if detected.InstanceID != "" && s != nil && s.store != nil {
		rawInst, _ = s.store.GetRaw(detected.InstanceID)
	} else {
		rawInst = buildImplicitInstance(detected.Provider, detected.BaseURL)
	}
	if strings.TrimSpace(rawInst.Token) == "" {
		if tok, _ := resolveEffectiveAuthToken(rawInst); tok != "" {
			rawInst.Token = tok
			rawInst.HasToken = true
		}
	}

	authCfg, authErr := buildGitHTTPAuthConfig(rawInst, remoteURL)
	if authErr != nil {
		return PullRequest{}, authErr
	}

	if _, err := runServiceGitConfig(ctx, dir, serviceGitPushTimeout, rawInst.Token, authCfg, true, "push", "-u", remoteName, head); err != nil {
		return PullRequest{}, fmt.Errorf("git push fehlgeschlagen: %w", err)
	}

	// Avoid creating duplicate MRs/PRs when an open PR/MR already exists for head -> base.
	if openPRs, listErr := client.ListPullRequests(ctx, detected.FullPath, "open", 50); listErr == nil {
		for _, existing := range openPRs {
			if existing.SourceBranch == head && (base == "" || existing.TargetBranch == base) {
				return existing, nil
			}
		}
	}

	return client.CreatePullRequest(ctx, detected.FullPath, CreatePRRequest{
		Title:        prTitle,
		Body:         body,
		SourceBranch: head,
		TargetBranch: base,
		Draft:        draft,
	})
}

// GetPullRequestState fetches the current state ("open", "merged", "closed") of a PR/MR by number.
func (s *Service) GetPullRequestState(ctx context.Context, repoPath string, number int) (string, error) {
	dir := strings.TrimSpace(repoPath)
	if dir == "" || number <= 0 {
		return "", errors.New("ungültiger Repository-Pfad oder PR/MR-Nummer")
	}
	client, detected, err := s.ResolveClient(ctx, dir, "", "")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(detected.FullPath) == "" {
		return "", errors.New("Repository-Pfad auf dem Git-Forge konnte nicht bestimmt werden")
	}
	pr, err := client.GetPullRequest(ctx, detected.FullPath, number)
	if err != nil {
		return "", err
	}
	return strings.ToLower(strings.TrimSpace(pr.State)), nil
}

// GetLatestBranchPipeline returns the most recent CI pipeline for the given branch in repoPath.
func (s *Service) GetLatestBranchPipeline(ctx context.Context, repoPath, branch string) (*CIPipeline, error) {
	dir := strings.TrimSpace(repoPath)
	ref := strings.TrimSpace(branch)
	if dir == "" || ref == "" {
		return nil, errors.New("ungültiger Repository-Pfad oder Branch")
	}
	client, detected, err := s.ResolveClient(ctx, dir, "", "")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(detected.FullPath) == "" {
		return nil, errors.New("Repository-Pfad auf dem Git-Forge konnte nicht bestimmt werden")
	}
	pipes, err := client.ListPipelines(ctx, detected.FullPath, 10)
	if err != nil {
		return nil, err
	}
	for i := range pipes {
		if strings.EqualFold(strings.TrimSpace(pipes[i].Ref), ref) {
			cp := pipes[i]
			return &cp, nil
		}
	}
	return nil, nil
}

// autoMergeEnabler is implemented by clients whose forge has a dedicated auto-merge operation.
type autoMergeEnabler interface {
	EnableAutoMerge(ctx context.Context, fullPath string, number int, req MergePRRequest) error
}

// EnableAutoMergeForPR merges an existing PR/MR for repoPath as soon as its CI is green (GitLab
// merge_when_pipeline_succeeds / GitHub auto-merge), retrying briefly when GitLab is still computing
// mergeability. It never merges while CI is still running or has failed.
func (s *Service) EnableAutoMergeForPR(ctx context.Context, repoPath string, number int, deleteBranch bool) error {
	dir := strings.TrimSpace(repoPath)
	if dir == "" {
		return errors.New("Repository-Pfad fehlt")
	}
	if number <= 0 {
		return errors.New("PR/MR-Nummer muss positiv sein")
	}
	client, detected, err := s.ResolveClient(ctx, dir, "", "")
	if err != nil {
		return err
	}
	if strings.TrimSpace(detected.FullPath) == "" {
		return errors.New("Repository-Pfad auf dem Git-Forge konnte nicht bestimmt werden")
	}

	req := MergePRRequest{
		Method:                    "merge",
		DeleteBranch:              deleteBranch,
		MergeWhenPipelineSucceeds: detected.Provider == ProviderGitLab,
	}

	if enabler, ok := client.(autoMergeEnabler); ok {
		return enabler.EnableAutoMerge(ctx, detected.FullPath, number, req)
	}

	backoffs := []time.Duration{0, 1200 * time.Millisecond, 2500 * time.Millisecond, 4000 * time.Millisecond}
	var lastErr error
	for _, delay := range backoffs {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}
		err := client.MergePullRequest(ctx, detected.FullPath, number, req)
		if err == nil {
			return nil
		}
		lastErr = err
		lower := strings.ToLower(err.Error())
		// Retry transient GitLab mergeability checks (405/406/422 "branch cannot be merged" / "checking")
		retryable := detected.Provider == ProviderGitLab &&
			(strings.Contains(lower, "405") ||
				strings.Contains(lower, "406") ||
				strings.Contains(lower, "422") ||
				strings.Contains(lower, "cannot be merged") ||
				strings.Contains(lower, "checking"))
		if !retryable {
			return err
		}
	}
	return lastErr
}

func detectGitRemoteURL(ctx context.Context, repoPath string) (remoteName, remoteURL string, err error) {
	if out, getErr := runServiceGit(ctx, repoPath, serviceGitDetectTimeout, "", "remote", "get-url", "origin"); getErr == nil {
		if u := strings.TrimSpace(out); u != "" {
			return "origin", u, nil
		}
	}

	remotesOut, listErr := runServiceGit(ctx, repoPath, serviceGitDetectTimeout, "", "remote")
	if listErr != nil {
		return "", "", errors.New("Ordner ist kein Git-Repository oder hat kein Remote konfiguriert")
	}

	firstRemote := ""
	for _, line := range strings.Split(remotesOut, "\n") {
		if name := strings.TrimSpace(line); name != "" {
			firstRemote = name
			break
		}
	}
	if firstRemote == "" {
		return "", "", errors.New("Repository hat kein Git-Remote konfiguriert")
	}

	out, getErr := runServiceGit(ctx, repoPath, serviceGitDetectTimeout, "", "remote", "get-url", firstRemote)
	if getErr != nil {
		return "", "", fmt.Errorf("Git-Remote-URL für '%s' konnte nicht gelesen werden: %w", firstRemote, getErr)
	}
	u := strings.TrimSpace(out)
	if u == "" {
		return "", "", fmt.Errorf("Git-Remote '%s' hat keine URL", firstRemote)
	}
	return firstRemote, u, nil
}

func runServiceGit(ctx context.Context, dir string, timeout time.Duration, secretToRedact string, args ...string) (string, error) {
	return runServiceGitConfig(ctx, dir, timeout, secretToRedact, nil, false, args...)
}

func runServiceGitConfig(ctx context.Context, dir string, timeout time.Duration, secretToRedact string, cfg []gitops.GitConfigKV, mutating bool, args ...string) (string, error) {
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
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", fmt.Errorf("Zeitüberschreitung nach %s", timeout)
		}
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(res.Stdout)
		}
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(sanitizeGitSecret(msg, secretToRedact))
	}
	return res.Stdout, nil
}

func sanitizeGitSecret(msg, secret string) string {
	tok := strings.TrimSpace(secret)
	if tok == "" {
		return msg
	}
	out := strings.ReplaceAll(msg, tok, "***")
	for _, user := range []string{"x-access-token", "oauth2"} {
		encoded := base64.StdEncoding.EncodeToString([]byte(user + ":" + tok))
		out = strings.ReplaceAll(out, encoded, "***")
	}
	return out
}

func validateCloneURL(rawURL string) error {
	if rawURL == "" {
		return errors.New("Clone-URL darf nicht leer sein")
	}
	if strings.ContainsAny(rawURL, "\r\n\x00") {
		return errors.New("Clone-URL enthält ungültige Steuerzeichen")
	}
	lower := strings.ToLower(rawURL)
	if strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "ssh://") ||
		strings.HasPrefix(rawURL, "git@") {
		return nil
	}
	return errors.New("Ungültige Clone-URL: erlaubt sind nur http://, https://, ssh:// oder git@")
}

func validateCloneFolderName(folder string) error {
	if folder == "" {
		return errors.New("Zielordnername darf nicht leer sein")
	}
	if folder == "." || folder == ".." ||
		strings.Contains(folder, "..") ||
		strings.Contains(folder, "/") ||
		strings.Contains(folder, "\\") ||
		strings.ContainsRune(folder, 0) {
		return errors.New("Ungültiger Zielordnername: Pfad-Traversal ('..', '/', '\\') ist nicht erlaubt")
	}
	if strings.HasPrefix(folder, "-") {
		return errors.New("Ungültiger Zielordnername: darf nicht mit '-' beginnen")
	}
	return nil
}

func deriveFolderNameFromURL(rawURL string) string {
	if parsed, err := ParseRemoteURL(rawURL); err == nil && strings.TrimSpace(parsed.Repo) != "" {
		return strings.TrimSpace(parsed.Repo)
	}
	if u, err := url.Parse(rawURL); err == nil {
		base := path.Base(strings.TrimRight(u.Path, "/"))
		base = strings.TrimSuffix(base, ".git")
		if base != "" && base != "." && base != "/" {
			return base
		}
	}
	return ""
}

func buildImplicitInstance(provider ProviderType, rawBaseURL string) InstanceConfig {
	baseURL := NormalizeBaseURL(provider, rawBaseURL)
	name := "GitLab"
	if provider == ProviderGitHub {
		name = "GitHub"
		if baseURL == "" {
			baseURL = "https://github.com"
		}
	} else if baseURL == "" {
		baseURL = "https://gitlab.com"
	}

	inst := InstanceConfig{
		Name:     name,
		Provider: provider,
		BaseURL:  baseURL,
	}
	inst.APIBaseURL = ResolveAPIBaseURL(inst)
	return inst
}

func buildForgeWebURL(baseURL, fullPath string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	fp := strings.TrimLeft(strings.TrimSpace(fullPath), "/")
	if base == "" || fp == "" {
		return ""
	}
	return base + "/" + fp
}

func splitForgeFullPath(fullPath string) (owner, repo string) {
	clean := strings.Trim(strings.TrimSpace(fullPath), "/")
	idx := strings.LastIndex(clean, "/")
	if idx <= 0 || idx >= len(clean)-1 {
		return "", clean
	}
	return clean[:idx], clean[idx+1:]
}
