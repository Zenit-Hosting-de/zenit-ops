package gitforge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

const (
	relPipeDefaultMaxCommits         = 150
	relPipeMaxCommitsCap             = 500
	relPipeMaxExistingChangelogBytes = 16 * 1024
	relPipeGitTagTimeout             = 20 * time.Second
	relPipeGitPushTimeout            = 120 * time.Second
)

var (
	relPipeSemverRe       = regexp.MustCompile(`^(v)?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)
	relPipeConventionalRe = regexp.MustCompile(`^([a-zA-Z0-9_-]+)(?:\(([^)]*)\))?(!)?:\s*(.+)$`)
)

type relPipeSemver struct {
	Prefix     string
	Major      int
	Minor      int
	Patch      int
	Prerelease string
}

type relPipeClassifiedCommit struct {
	Commit      gitops.CommitInfo
	Scope       string
	Description string
}

type relPipeCommitGroups struct {
	Breaking []relPipeClassifiedCommit
	Features []relPipeClassifiedCommit
	Fixes    []relPipeClassifiedCommit
	Security []relPipeClassifiedCommit
	Refactor []relPipeClassifiedCommit
	Docs     []relPipeClassifiedCommit
	Other    []relPipeClassifiedCommit
}

type relPipePushTarget struct {
	RemoteName string
	RemoteURL  string
	HTTPSURL   string
	Instance   InstanceConfig
	HasToken   bool
	IsHTTP     bool
	IsSSH      bool
}

// BuildReleaseChangelog inspects local Git tags and commit history, computes SemVer bump
// suggestions, builds a Conventional-Commits Markdown changelog with forge compare links,
// and loads an excerpt of any existing CHANGELOG.md file.
func (s *Service) BuildReleaseChangelog(ctx context.Context, repoPath string, req ChangelogRequest) (ChangelogResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	dir, err := relPipeValidateRepoDir(repoPath)
	if err != nil {
		return ChangelogResult{}, err
	}

	if req.FetchTags && s != nil {
		_, _ = s.Fetch(ctx, dir, GitFetchRequest{
			InstanceID:    req.InstanceID,
			Tags:          true,
			UseTokenHTTPS: req.UseTokenHTTPS,
		})
	}

	tags, err := gitops.ListTags(ctx, dir)
	if err != nil {
		return ChangelogResult{}, fmt.Errorf("Tags konnten nicht geladen werden: %w", err)
	}
	if tags == nil {
		tags = []string{}
	}

	fromTag := strings.TrimSpace(req.FromTag)
	if fromTag != "" {
		if err := relPipeValidateRef("FromTag", fromTag); err != nil {
			return ChangelogResult{}, err
		}
	} else if len(tags) > 0 {
		fromTag = tags[0]
	}

	maxCommits := relPipeClampMaxCommits(req.MaxCommits)
	commits, err := gitops.CommitsSince(ctx, dir, fromTag, maxCommits)
	if err != nil {
		return ChangelogResult{}, fmt.Errorf("Commits konnten nicht geladen werden: %w", err)
	}
	if commits == nil {
		commits = []gitops.CommitInfo{}
	}

	groups := relPipeClassifyCommits(commits)
	bumpOpts := relPipeComputeBumpOptions(fromTag, groups, len(commits))
	nextTag := relPipeResolveNextTag(req.NextTag, req.Bump, bumpOpts)

	detected := s.DetectRepo(ctx, dir)
	if strings.TrimSpace(req.InstanceID) != "" {
		if _, resolved, rErr := s.ResolveClient(ctx, dir, req.InstanceID, ""); rErr == nil {
			detected = resolved
		}
	}

	repoName := strings.TrimSpace(req.RepoName)
	if repoName == "" {
		repoName = strings.TrimSpace(detected.Repo)
	}
	if repoName == "" {
		repoName = filepath.Base(filepath.Clean(dir))
	}

	compareURL := relPipeBuildCompareURL(detected, fromTag, nextTag)
	markdown := relPipeRenderMarkdown(nextTag, fromTag, groups, compareURL)

	hasChangelogFile, changelogFilePath, existingChangelog := relPipeReadExistingChangelog(dir)

	return ChangelogResult{
		RepoPath:          dir,
		RepoName:          repoName,
		LatestTag:         fromTag,
		NextTag:           nextTag,
		Tags:              tags,
		BumpOptions:       bumpOpts,
		Commits:           commits,
		CompareURL:        compareURL,
		Markdown:          markdown,
		HasChangelogFile:  hasChangelogFile,
		ChangelogFilePath: changelogFilePath,
		ExistingChangelog: existingChangelog,
		BreakingCount:     len(groups.Breaking),
		FeatureCount:      len(groups.Features),
		FixCount:          len(groups.Fixes),
		Detected:          detected,
	}, nil
}

// CreateAndPushTag validates and creates a local Git tag (annotated by default when Annotated
// or Message is set) and optionally pushes it to the remote using in-memory PAT HTTP headers
// without ever persisting credentials into .git/config.
func (s *Service) CreateAndPushTag(ctx context.Context, repoPath string, req CreateTagRequest) (TagResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	tagName := strings.TrimSpace(req.TagName)
	targetRef := strings.TrimSpace(req.TargetRef)
	res := TagResult{
		OK:        false,
		TagName:   tagName,
		TargetRef: targetRef,
	}

	dir, err := relPipeValidateRepoDir(repoPath)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}

	if err := relPipeValidateTagName(tagName); err != nil {
		res.Error = err.Error()
		return res, err
	}
	if targetRef != "" {
		if err := relPipeValidateRef("TargetRef", targetRef); err != nil {
			res.Error = err.Error()
			return res, err
		}
	}

	_, verifyErr := relPipeRunGit(ctx, dir, serviceGitDetectTimeout, "", "rev-parse", "-q", "--verify", "refs/tags/"+tagName)
	tagExists := verifyErr == nil

	if tagExists && !req.Push {
		err = fmt.Errorf("Tag '%s' existiert bereits lokal", tagName)
		res.Error = err.Error()
		return res, err
	}

	msg := strings.TrimSpace(req.Message)
	if !tagExists {
		annotated := req.Annotated || msg != ""
		res.Annotated = annotated

		var tagArgs []string
		if annotated {
			if msg == "" {
				msg = "Release " + tagName
			}
			tagArgs = []string{"tag", "-a", tagName, "-m", msg}
		} else {
			tagArgs = []string{"tag", tagName}
		}
		if targetRef != "" {
			tagArgs = append(tagArgs, targetRef)
		}

		out, tagErr := relPipeRunGit(ctx, dir, relPipeGitTagTimeout, "", tagArgs...)
		if tagErr != nil {
			err = fmt.Errorf("Tag '%s' konnte nicht erstellt werden: %w", tagName, tagErr)
			res.Output = strings.TrimSpace(out)
			res.Error = err.Error()
			return res, err
		}
		res.Output = strings.TrimSpace(out)
	} else {
		if objType, tErr := relPipeRunGit(ctx, dir, serviceGitDetectTimeout, "", "cat-file", "-t", "refs/tags/"+tagName); tErr == nil {
			res.Annotated = strings.TrimSpace(objType) == "tag"
		}
	}

	shaOut, shaErr := relPipeRunGit(ctx, dir, serviceGitDetectTimeout, "", "rev-list", "-n", "1", "refs/tags/"+tagName)
	if shaErr != nil {
		err = fmt.Errorf("Commit-SHA für Tag '%s' konnte nicht ermittelt werden: %w", tagName, shaErr)
		res.Error = err.Error()
		return res, err
	}
	res.CommitSHA = strings.TrimSpace(shaOut)

	if req.Push {
		pushOut, authUsed, pushErr := s.relPipePushTag(ctx, dir, tagName, req.InstanceID, req.UseTokenHTTPS)
		res.AuthUsed = authUsed
		if strings.TrimSpace(pushOut) != "" {
			if res.Output != "" {
				res.Output += "\n"
			}
			res.Output += strings.TrimSpace(pushOut)
		}
		if pushErr != nil {
			res.Error = pushErr.Error()
			return res, pushErr
		}
		res.Pushed = true
	}

	res.OK = true
	return res, nil
}

// PublishRelease orchestrates the end-to-end release pipeline sequentially:
// changelog file update -> commit -> branch push -> annotated tag -> tag push -> Forge release.
// If any enabled step fails, partial step progress is returned alongside the error.
func (s *Service) PublishRelease(ctx context.Context, repoPath string, req PublishReleaseRequest) (PublishReleaseResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	tagName := strings.TrimSpace(req.TagName)
	releaseName := strings.TrimSpace(req.Name)
	if releaseName == "" && tagName != "" {
		releaseName = "Release " + tagName
	}

	res := PublishReleaseResult{
		OK:          false,
		TagName:     tagName,
		ReleaseName: releaseName,
		Steps:       make([]ReleaseStepStatus, 0, 6),
	}

	dir, err := relPipeValidateRepoDir(repoPath)
	if err != nil {
		res.Error = err.Error()
		return res, err
	}

	if err := relPipeValidateTagName(tagName); err != nil {
		res.Error = err.Error()
		return res, err
	}

	targetRef := strings.TrimSpace(req.TargetRef)
	if targetRef != "" {
		if err := relPipeValidateRef("TargetRef", targetRef); err != nil {
			res.Error = err.Error()
			return res, err
		}
	}

	if branchOut, bErr := relPipeRunGit(ctx, dir, serviceGitDetectTimeout, "", "rev-parse", "--abbrev-ref", "HEAD"); bErr == nil {
		b := strings.TrimSpace(branchOut)
		if b != "" && b != "HEAD" {
			res.Branch = b
		}
	}

	body := strings.TrimSpace(req.Body)
	if body == "" {
		cl, clErr := s.BuildReleaseChangelog(ctx, dir, ChangelogRequest{
			InstanceID:    req.InstanceID,
			NextTag:       tagName,
			UseTokenHTTPS: req.UseTokenHTTPS,
		})
		if clErr != nil {
			res.Error = clErr.Error()
			return res, clErr
		}
		body = strings.TrimSpace(cl.Markdown)
	}

	failStep := func(step string, stepErr error) (PublishReleaseResult, error) {
		res.Steps = append(res.Steps, ReleaseStepStatus{
			Step:    step,
			Status:  "failed",
			Message: stepErr.Error(),
		})
		res.OK = false
		res.Error = stepErr.Error()
		return res, stepErr
	}

	// Step 1: changelog
	if req.WriteChangelogFile {
		written, duplicate, wErr := relPipeWriteChangelogFile(dir, tagName, body)
		if wErr != nil {
			return failStep("changelog", wErr)
		}
		if duplicate {
			res.Steps = append(res.Steps, ReleaseStepStatus{
				Step:    "changelog",
				Status:  "skipped",
				Message: fmt.Sprintf("CHANGELOG.md enthält bereits einen Eintrag für %s", tagName),
			})
		} else if written {
			res.ChangelogWritten = true
			res.Steps = append(res.Steps, ReleaseStepStatus{
				Step:    "changelog",
				Status:  "ok",
				Message: fmt.Sprintf("CHANGELOG.md für %s aktualisiert", tagName),
			})
		}
	} else {
		res.Steps = append(res.Steps, ReleaseStepStatus{
			Step:    "changelog",
			Status:  "skipped",
			Message: "CHANGELOG.md-Aktualisierung deaktiviert",
		})
	}

	// Step 2: commit
	if req.CommitChangelog && res.ChangelogWritten {
		if _, addErr := relPipeRunGit(ctx, dir, serviceGitDetectTimeout, "", "add", "--", "CHANGELOG.md"); addErr != nil {
			return failStep("commit", fmt.Errorf("CHANGELOG.md konnte nicht gestaged werden: %w", addErr))
		}

		// Check if CHANGELOG.md actually has staged changes before committing.
		if _, diffErr := relPipeRunGit(ctx, dir, serviceGitDetectTimeout, "", "diff", "--cached", "--quiet", "--", "CHANGELOG.md"); diffErr == nil {
			res.Steps = append(res.Steps, ReleaseStepStatus{
				Step:    "commit",
				Status:  "skipped",
				Message: "Keine gestageten Änderungen in CHANGELOG.md",
			})
		} else {
			commitMsg := strings.TrimSpace(req.CommitMessage)
			if commitMsg == "" {
				commitMsg = "chore(release): prepare " + tagName
			}
			if _, cErr := relPipeRunGit(ctx, dir, relPipeGitTagTimeout, "", "commit", "-m", commitMsg, "--", "CHANGELOG.md"); cErr != nil {
				return failStep("commit", fmt.Errorf("CHANGELOG.md-Commit fehlgeschlagen: %w", cErr))
			}
			if shaOut, sErr := relPipeRunGit(ctx, dir, serviceGitDetectTimeout, "", "rev-parse", "HEAD"); sErr == nil {
				res.CommitSHA = strings.TrimSpace(shaOut)
			}
			res.Steps = append(res.Steps, ReleaseStepStatus{
				Step:    "commit",
				Status:  "ok",
				Message: fmt.Sprintf("CHANGELOG.md committed (%s)", relPipeShortSHA(res.CommitSHA)),
			})
		}
	} else {
		skipMsg := "Changelog-Commit deaktiviert"
		if req.CommitChangelog && !res.ChangelogWritten {
			skipMsg = "Keine CHANGELOG.md-Änderung zu committen"
		}
		res.Steps = append(res.Steps, ReleaseStepStatus{
			Step:    "commit",
			Status:  "skipped",
			Message: skipMsg,
		})
	}

	// Step 3: push_branch
	if req.PushBranch {
		pushRes, pErr := s.Push(ctx, dir, GitPushRequest{
			InstanceID:    req.InstanceID,
			SetUpstream:   true,
			UseTokenHTTPS: req.UseTokenHTTPS,
		})
		if pErr != nil {
			return failStep("push_branch", pErr)
		}
		res.PushedBranch = true
		if strings.TrimSpace(pushRes.Branch) != "" {
			res.Branch = strings.TrimSpace(pushRes.Branch)
		}
		if strings.TrimSpace(pushRes.AuthUsed) != "" {
			res.AuthUsed = strings.TrimSpace(pushRes.AuthUsed)
		}
		if res.CommitSHA == "" && strings.TrimSpace(pushRes.CommitSHA) != "" {
			res.CommitSHA = strings.TrimSpace(pushRes.CommitSHA)
		}
		res.Steps = append(res.Steps, ReleaseStepStatus{
			Step:    "push_branch",
			Status:  "ok",
			Message: fmt.Sprintf("Branch '%s' erfolgreich gepusht", relPipeNonEmpty(res.Branch, "HEAD")),
		})
	} else {
		res.Steps = append(res.Steps, ReleaseStepStatus{
			Step:    "push_branch",
			Status:  "skipped",
			Message: "Branch-Push deaktiviert",
		})
	}

	// Step 4: create_tag
	if req.CreateTag {
		tagExistsAtTarget := false
		existingSHA := ""
		if _, vErr := relPipeRunGit(ctx, dir, serviceGitDetectTimeout, "", "rev-parse", "-q", "--verify", "refs/tags/"+tagName); vErr == nil {
			expectedRef := relPipeNonEmpty(targetRef, "HEAD")
			tSHA, tErr := relPipeRunGit(ctx, dir, serviceGitDetectTimeout, "", "rev-list", "-n", "1", "refs/tags/"+tagName)
			eSHA, eErr := relPipeRunGit(ctx, dir, serviceGitDetectTimeout, "", "rev-parse", expectedRef+"^{commit}")
			if tErr == nil && eErr == nil && strings.TrimSpace(tSHA) != "" && strings.TrimSpace(tSHA) == strings.TrimSpace(eSHA) {
				tagExistsAtTarget = true
				existingSHA = strings.TrimSpace(tSHA)
			}
		}

		if tagExistsAtTarget {
			if existingSHA != "" {
				res.CommitSHA = existingSHA
			}
			res.Steps = append(res.Steps, ReleaseStepStatus{
				Step:    "create_tag",
				Status:  "ok",
				Message: fmt.Sprintf("Tag '%s' existiert bereits auf Ziel-Commit (%s)", tagName, relPipeShortSHA(existingSHA)),
			})
		} else {
			tagMsg := strings.TrimSpace(req.TagMessage)
			if tagMsg == "" {
				tagMsg = releaseName
			}
			tagRes, tErr := s.CreateAndPushTag(ctx, dir, CreateTagRequest{
				InstanceID:    req.InstanceID,
				TagName:       tagName,
				TargetRef:     targetRef,
				Message:       tagMsg,
				Annotated:     true,
				Push:          false,
				UseTokenHTTPS: req.UseTokenHTTPS,
			})
			if tErr != nil {
				return failStep("create_tag", tErr)
			}
			res.CreatedTag = true
			if tagRes.CommitSHA != "" {
				res.CommitSHA = tagRes.CommitSHA
			}
			res.Steps = append(res.Steps, ReleaseStepStatus{
				Step:    "create_tag",
				Status:  "ok",
				Message: fmt.Sprintf("Annotierter Tag '%s' erstellt (%s)", tagName, relPipeShortSHA(tagRes.CommitSHA)),
			})
		}
	} else {
		res.Steps = append(res.Steps, ReleaseStepStatus{
			Step:    "create_tag",
			Status:  "skipped",
			Message: "Tag-Erstellung deaktiviert",
		})
	}

	// Step 5: push_tag
	if req.PushTag {
		tagRes, pErr := s.CreateAndPushTag(ctx, dir, CreateTagRequest{
			InstanceID:    req.InstanceID,
			TagName:       tagName,
			TargetRef:     targetRef,
			Annotated:     true,
			Push:          true,
			UseTokenHTTPS: req.UseTokenHTTPS,
		})
		if pErr != nil {
			return failStep("push_tag", pErr)
		}
		res.PushedTag = true
		if tagRes.AuthUsed != "" {
			res.AuthUsed = tagRes.AuthUsed
		}
		if res.CommitSHA == "" && tagRes.CommitSHA != "" {
			res.CommitSHA = tagRes.CommitSHA
		}
		res.Steps = append(res.Steps, ReleaseStepStatus{
			Step:    "push_tag",
			Status:  "ok",
			Message: fmt.Sprintf("Tag '%s' erfolgreich gepusht", tagName),
		})
	} else {
		res.Steps = append(res.Steps, ReleaseStepStatus{
			Step:    "push_tag",
			Status:  "skipped",
			Message: "Tag-Push deaktiviert",
		})
	}

	// Step 6: forge_release
	if req.PublishForgeRelease {
		client, detected, rErr := s.ResolveClient(ctx, dir, req.InstanceID, req.Repo)
		if rErr != nil {
			return failStep("forge_release", rErr)
		}
		if strings.TrimSpace(detected.FullPath) == "" {
			return failStep("forge_release", errors.New("Repository-Pfad auf dem Git-Forge konnte nicht bestimmt werden"))
		}

		rel, cErr := client.CreateRelease(ctx, detected.FullPath, CreateReleaseRequest{
			TagName:    tagName,
			TargetRef:  targetRef,
			Name:       releaseName,
			Body:       body,
			Draft:      req.Draft,
			Prerelease: req.Prerelease,
		})
		if cErr != nil {
			return failStep("forge_release", cErr)
		}
		relCopy := rel
		res.Release = &relCopy
		res.WebURL = rel.URL
		res.Steps = append(res.Steps, ReleaseStepStatus{
			Step:    "forge_release",
			Status:  "ok",
			Message: fmt.Sprintf("Release '%s' auf %s veröffentlicht", tagName, relPipeProviderLabel(detected.Provider)),
		})
	} else {
		res.Steps = append(res.Steps, ReleaseStepStatus{
			Step:    "forge_release",
			Status:  "skipped",
			Message: "Forge-Release-Veröffentlichung deaktiviert",
		})
	}

	res.OK = true
	return res, nil
}

// --- Unexported release pipeline helpers (all prefixed with relPipe) ---

func relPipeValidateRepoDir(repoPath string) (string, error) {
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

func relPipeValidateTagName(tagName string) error {
	if tagName == "" {
		return errors.New("Tag-Name darf nicht leer sein")
	}
	if strings.HasPrefix(tagName, "-") {
		return fmt.Errorf("Ungültiger Tag-Name %q: darf nicht mit '-' beginnen", tagName)
	}
	if strings.HasPrefix(tagName, "/") || strings.HasSuffix(tagName, "/") ||
		strings.HasPrefix(tagName, ".") || strings.HasSuffix(tagName, ".") ||
		strings.HasSuffix(tagName, ".lock") {
		return fmt.Errorf("Ungültiger Tag-Name %q", tagName)
	}
	if strings.Contains(tagName, "..") || strings.Contains(tagName, "@{") || strings.Contains(tagName, "//") {
		return fmt.Errorf("Ungültiger Tag-Name %q: unzulässige Sequenz enthalten", tagName)
	}
	for _, r := range tagName {
		if r < 0x20 || r == 0x7f || unicode.IsSpace(r) {
			return fmt.Errorf("Ungültiger Tag-Name %q: enthält Leer- oder Steuerzeichen", tagName)
		}
		switch r {
		case '~', '^', ':', '\\', '?', '*', '[':
			return fmt.Errorf("Ungültiger Tag-Name %q: enthält unzulässiges Zeichen %q", tagName, r)
		}
	}
	return nil
}

func relPipeValidateRef(field, ref string) error {
	if strings.HasPrefix(ref, "-") {
		return fmt.Errorf("Ungültige Referenz für %s %q: darf nicht mit '-' beginnen", field, ref)
	}
	for _, r := range ref {
		if r < 0x20 || r == 0x7f || unicode.IsSpace(r) {
			return fmt.Errorf("Ungültige Referenz für %s %q: enthält Leer- oder Steuerzeichen", field, ref)
		}
	}
	return nil
}

func relPipeClampMaxCommits(limit int) int {
	if limit <= 0 {
		return relPipeDefaultMaxCommits
	}
	if limit > relPipeMaxCommitsCap {
		return relPipeMaxCommitsCap
	}
	return limit
}

func relPipeParseSemver(tag string) (relPipeSemver, bool) {
	m := relPipeSemverRe.FindStringSubmatch(strings.TrimSpace(tag))
	if m == nil {
		return relPipeSemver{}, false
	}
	major, err1 := strconv.Atoi(m[2])
	minor, err2 := strconv.Atoi(m[3])
	patch, err3 := strconv.Atoi(m[4])
	if err1 != nil || err2 != nil || err3 != nil {
		return relPipeSemver{}, false
	}
	return relPipeSemver{
		Prefix:     m[1],
		Major:      major,
		Minor:      minor,
		Patch:      patch,
		Prerelease: m[5],
	}, true
}

func relPipeFormatSemver(prefix string, major, minor, patch int, prerelease string) string {
	base := fmt.Sprintf("%s%d.%d.%d", prefix, major, minor, patch)
	if prerelease != "" {
		return base + "-" + prerelease
	}
	return base
}

func relPipeNextPrerelease(sv relPipeSemver, minorTag string) string {
	if sv.Prerelease == "" {
		return minorTag + "-rc.1"
	}
	parts := strings.Split(sv.Prerelease, ".")
	last := parts[len(parts)-1]
	if n, err := strconv.Atoi(last); err == nil {
		parts[len(parts)-1] = strconv.Itoa(n + 1)
		return relPipeFormatSemver(sv.Prefix, sv.Major, sv.Minor, sv.Patch, strings.Join(parts, "."))
	}
	return relPipeFormatSemver(sv.Prefix, sv.Major, sv.Minor, sv.Patch, sv.Prerelease+".1")
}

func relPipeClassifyCommits(commits []gitops.CommitInfo) relPipeCommitGroups {
	var g relPipeCommitGroups
	for _, c := range commits {
		subj := strings.TrimSpace(c.Subject)
		lowerSubj := strings.ToLower(subj)

		convType := ""
		scope := ""
		hasBang := false
		desc := subj

		if m := relPipeConventionalRe.FindStringSubmatch(subj); m != nil {
			convType = strings.ToLower(strings.TrimSpace(m[1]))
			scope = strings.TrimSpace(m[2])
			hasBang = m[3] == "!"
			desc = strings.TrimSpace(m[4])
		}

		item := relPipeClassifiedCommit{
			Commit:      c,
			Scope:       scope,
			Description: desc,
		}

		isBreaking := hasBang ||
			convType == "breaking" ||
			strings.Contains(lowerSubj, "breaking change") ||
			strings.Contains(lowerSubj, "breaking:")

		lowerScope := strings.ToLower(scope)
		isSecurity := convType == "sec" ||
			convType == "security" ||
			convType == "cve" ||
			lowerScope == "sec" ||
			lowerScope == "security" ||
			strings.Contains(lowerSubj, "cve-") ||
			strings.Contains(lowerSubj, "security:")

		switch {
		case isBreaking:
			g.Breaking = append(g.Breaking, item)
		case isSecurity:
			g.Security = append(g.Security, item)
		case convType == "feat" || convType == "feature":
			g.Features = append(g.Features, item)
		case convType == "fix" || convType == "bugfix" || convType == "hotfix":
			g.Fixes = append(g.Fixes, item)
		case convType == "refactor" || convType == "perf" || convType == "performance":
			g.Refactor = append(g.Refactor, item)
		case convType == "docs" || convType == "doc":
			g.Docs = append(g.Docs, item)
		default:
			g.Other = append(g.Other, item)
		}
	}
	return g
}

func relPipeComputeBumpOptions(fromTag string, groups relPipeCommitGroups, totalCommits int) VersionBumpOptions {
	if strings.TrimSpace(fromTag) == "" {
		return VersionBumpOptions{
			LatestTag:   "",
			Recommended: "v0.1.0",
			Patch:       "v0.1.0",
			Minor:       "v0.1.0",
			Major:       "v1.0.0",
			Prerelease:  "v0.1.0-rc.1",
			Reason:      "Kein bestehender Tag vorhanden — Erst-Release v0.1.0 empfohlen",
		}
	}

	sv, ok := relPipeParseSemver(fromTag)
	if !ok {
		return VersionBumpOptions{
			LatestTag:   fromTag,
			Recommended: "v0.1.0",
			Patch:       "v0.1.0",
			Minor:       "v0.1.0",
			Major:       "v1.0.0",
			Prerelease:  "v0.1.0-rc.1",
			Reason:      fmt.Sprintf("Tag '%s' entspricht nicht SemVer — Standard-Vorschlag v0.1.0", fromTag),
		}
	}

	var patchTag, minorTag, majorTag string
	if sv.Prerelease != "" {
		patchTag = relPipeFormatSemver(sv.Prefix, sv.Major, sv.Minor, sv.Patch, "")
		minorTag = relPipeFormatSemver(sv.Prefix, sv.Major, sv.Minor+1, 0, "")
		majorTag = relPipeFormatSemver(sv.Prefix, sv.Major+1, 0, 0, "")
	} else {
		patchTag = relPipeFormatSemver(sv.Prefix, sv.Major, sv.Minor, sv.Patch+1, "")
		minorTag = relPipeFormatSemver(sv.Prefix, sv.Major, sv.Minor+1, 0, "")
		majorTag = relPipeFormatSemver(sv.Prefix, sv.Major+1, 0, 0, "")
	}
	prereleaseTag := relPipeNextPrerelease(sv, minorTag)

	recommended := patchTag
	reason := fmt.Sprintf("Keine neuen Commits seit %s — Patch-Vorschlag %s", fromTag, patchTag)

	switch {
	case len(groups.Breaking) > 0:
		recommended = majorTag
		reason = fmt.Sprintf("%d Breaking Change(s) seit %s erkannt — Major-Release empfohlen", len(groups.Breaking), fromTag)
	case len(groups.Features) > 0:
		recommended = minorTag
		reason = fmt.Sprintf("%d Feature(s) seit %s erkannt — Minor-Release empfohlen", len(groups.Features), fromTag)
	case len(groups.Security) > 0 || len(groups.Fixes) > 0:
		recommended = patchTag
		reason = fmt.Sprintf("%d Fehlerbehebung(en) bzw. Sicherheits-Fix(es) seit %s erkannt — Patch-Release empfohlen", len(groups.Fixes)+len(groups.Security), fromTag)
	case totalCommits > 0:
		recommended = patchTag
		reason = fmt.Sprintf("%d Änderung(en) seit %s erkannt — Patch-Release empfohlen", totalCommits, fromTag)
	}

	return VersionBumpOptions{
		LatestTag:   fromTag,
		Recommended: recommended,
		Patch:       patchTag,
		Minor:       minorTag,
		Major:       majorTag,
		Prerelease:  prereleaseTag,
		Reason:      reason,
	}
}

func relPipeResolveNextTag(explicitNextTag, bump string, opts VersionBumpOptions) string {
	if t := strings.TrimSpace(explicitNextTag); t != "" {
		return t
	}
	switch strings.ToLower(strings.TrimSpace(bump)) {
	case "patch":
		return opts.Patch
	case "minor":
		return opts.Minor
	case "major":
		return opts.Major
	case "prerelease", "pre", "rc":
		return opts.Prerelease
	default:
		return opts.Recommended
	}
}

func relPipeBuildCompareURL(detected DetectedForgeRepo, fromTag, nextTag string) string {
	base := strings.TrimRight(strings.TrimSpace(detected.BaseURL), "/")
	fp := strings.Trim(strings.TrimSpace(detected.FullPath), "/")
	if base == "" || fp == "" || fromTag == "" || nextTag == "" {
		return ""
	}
	fromEsc := url.PathEscape(fromTag)
	nextEsc := url.PathEscape(nextTag)
	switch detected.Provider {
	case ProviderGitLab:
		return fmt.Sprintf("%s/%s/-/compare/%s...%s", base, fp, fromEsc, nextEsc)
	case ProviderGitHub:
		return fmt.Sprintf("%s/%s/compare/%s...%s", base, fp, fromEsc, nextEsc)
	default:
		return ""
	}
}

func relPipeRenderMarkdown(nextTag, fromTag string, groups relPipeCommitGroups, compareURL string) string {
	var sb strings.Builder
	dateStr := time.Now().UTC().Format("2006-01-02")
	fmt.Fprintf(&sb, "## %s (%s)\n", nextTag, dateStr)

	sections := []struct {
		Title string
		Items []relPipeClassifiedCommit
	}{
		{"Breaking Changes", groups.Breaking},
		{"Neue Features", groups.Features},
		{"Fehlerbehebungen", groups.Fixes},
		{"Sicherheit", groups.Security},
		{"Refactoring & Performance", groups.Refactor},
		{"Dokumentation", groups.Docs},
		{"Sonstige Änderungen", groups.Other},
	}

	hasAny := false
	for _, sec := range sections {
		if len(sec.Items) == 0 {
			continue
		}
		hasAny = true
		fmt.Fprintf(&sb, "\n### %s\n\n", sec.Title)
		for _, item := range sec.Items {
			sb.WriteString(relPipeFormatCommitBullet(item))
			sb.WriteByte('\n')
		}
	}

	if !hasAny {
		if fromTag != "" {
			fmt.Fprintf(&sb, "\n_Keine neuen Commits seit %s._\n", fromTag)
		} else {
			sb.WriteString("\n_Keine Commits gefunden._\n")
		}
	}

	if compareURL != "" && fromTag != "" {
		fmt.Fprintf(&sb, "\n**Vollständiger Vergleich:** [%s...%s](%s)\n", fromTag, nextTag, compareURL)
	}

	return strings.TrimSpace(sb.String())
}

func relPipeFormatCommitBullet(item relPipeClassifiedCommit) string {
	desc := strings.TrimSpace(item.Description)
	if desc == "" {
		desc = strings.TrimSpace(item.Commit.Subject)
	}
	var sb strings.Builder
	sb.WriteString("- ")
	if item.Scope != "" {
		fmt.Fprintf(&sb, "**%s:** ", item.Scope)
	}
	sb.WriteString(desc)
	if short := strings.TrimSpace(item.Commit.Short); short != "" {
		fmt.Fprintf(&sb, " (`%s`)", short)
	}
	return sb.String()
}

func relPipeReadExistingChangelog(repoPath string) (exists bool, filePath string, excerpt string) {
	p := filepath.Join(repoPath, "CHANGELOG.md")
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return false, "", ""
	}
	f, err := os.Open(p)
	if err != nil {
		return true, p, ""
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, relPipeMaxExistingChangelogBytes+1))
	if err != nil {
		return true, p, ""
	}
	if len(data) <= relPipeMaxExistingChangelogBytes {
		return true, p, string(data)
	}
	return true, p, relPipeUTF8Prefix(data, relPipeMaxExistingChangelogBytes)
}

func relPipeUTF8Prefix(data []byte, maxBytes int) string {
	if maxBytes <= 0 || len(data) == 0 {
		return ""
	}
	if len(data) <= maxBytes {
		return strings.ToValidUTF8(string(data), "")
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(data[cut]) {
		cut--
	}
	return strings.ToValidUTF8(string(data[:cut]), "")
}

func (s *Service) relPipeResolvePushTarget(ctx context.Context, repoPath, instanceID string) (relPipePushTarget, error) {
	remoteName, remoteURL, err := detectGitRemoteURL(ctx, repoPath)
	if err != nil {
		return relPipePushTarget{}, err
	}

	target := relPipePushTarget{
		RemoteName: remoteName,
		RemoteURL:  remoteURL,
	}

	lower := strings.ToLower(strings.TrimSpace(remoteURL))
	target.IsHTTP = strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
	target.IsSSH = strings.HasPrefix(lower, "ssh://") || strings.HasPrefix(remoteURL, "git@")

	instID := strings.TrimSpace(instanceID)
	if instID != "" {
		if s == nil || s.store == nil {
			return relPipePushTarget{}, errors.New("Git-Forge-Service ist nicht initialisiert")
		}
		raw, ok := s.store.GetRaw(instID)
		if !ok {
			return relPipePushTarget{}, fmt.Errorf("Git-Forge-Instanz nicht gefunden: %s", instID)
		}
		target.Instance = raw
	} else if s != nil && s.store != nil {
		if parsed, parseErr := ParseRemoteURL(remoteURL); parseErr == nil {
			if raw, ok := s.store.FindByHost(parsed.Host); ok {
				target.Instance = raw
			}
		}
	}

	target.HasToken = strings.TrimSpace(target.Instance.Token) != ""

	if target.IsSSH && target.HasToken {
		if parsed, parseErr := ParseRemoteURL(remoteURL); parseErr == nil && parsed.FullPath != "" {
			base := NormalizeBaseURL(target.Instance.Provider, target.Instance.BaseURL)
			if base == "" {
				base = parsed.BaseURL
			}
			if base != "" {
				target.HTTPSURL = strings.TrimRight(base, "/") + "/" + strings.TrimLeft(parsed.FullPath, "/") + ".git"
			}
		}
	}

	return target, nil
}

func (s *Service) relPipePushTag(ctx context.Context, repoPath, tagName, instanceID string, useTokenHTTPS bool) (output string, authUsed string, err error) {
	target, err := s.relPipeResolvePushTarget(ctx, repoPath, instanceID)
	if err != nil {
		return "", "", err
	}

	refSpec := "refs/tags/" + tagName

	if target.IsHTTP {
		args := buildGitHTTPAuthArgs(target.Instance, target.RemoteURL)
		args = append(args, "push", target.RemoteName, refSpec)
		authUsed = "anonymous"
		if target.HasToken {
			authUsed = "pat-https"
		}
		out, pushErr := relPipeRunGit(ctx, repoPath, relPipeGitPushTimeout, target.Instance.Token, args...)
		if pushErr != nil {
			return out, authUsed, fmt.Errorf("Tag-Push fehlgeschlagen: %w", pushErr)
		}
		return out, authUsed, nil
	}

	if target.IsSSH && useTokenHTTPS && target.HTTPSURL != "" {
		args := buildGitHTTPAuthArgs(target.Instance, target.HTTPSURL)
		args = append(args, "push", target.HTTPSURL, refSpec)
		out, pushErr := relPipeRunGit(ctx, repoPath, relPipeGitPushTimeout, target.Instance.Token, args...)
		if pushErr != nil {
			return out, "pat-https-override", fmt.Errorf("Tag-Push über PAT-HTTPS fehlgeschlagen: %w", pushErr)
		}
		return out, "pat-https-override", nil
	}

	if target.IsSSH {
		out, sshErr := relPipeRunGit(ctx, repoPath, relPipeGitPushTimeout, target.Instance.Token, "push", target.RemoteName, refSpec)
		if sshErr == nil {
			return out, "ssh", nil
		}
		if target.HasToken && target.HTTPSURL != "" {
			args := buildGitHTTPAuthArgs(target.Instance, target.HTTPSURL)
			args = append(args, "push", target.HTTPSURL, refSpec)
			fbOut, fbErr := relPipeRunGit(ctx, repoPath, relPipeGitPushTimeout, target.Instance.Token, args...)
			if fbErr == nil {
				return fbOut, "pat-https-override", nil
			}
			return fbOut, "pat-https-override", fmt.Errorf("Tag-Push fehlgeschlagen (SSH und PAT-HTTPS-Fallback): %w", fbErr)
		}
		return out, "ssh", fmt.Errorf("Tag-Push über SSH fehlgeschlagen: %w", sshErr)
	}

	// Local bare path or non-HTTP/SSH remote (e.g. file://)
	out, pushErr := relPipeRunGit(ctx, repoPath, relPipeGitPushTimeout, target.Instance.Token, "push", target.RemoteName, refSpec)
	if pushErr != nil {
		return out, "anonymous", fmt.Errorf("Tag-Push fehlgeschlagen: %w", pushErr)
	}
	return out, "anonymous", nil
}

func relPipeRunGit(ctx context.Context, dir string, timeout time.Duration, secretToRedact string, args ...string) (string, error) {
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
	if strings.TrimSpace(os.Getenv("GIT_SSH_COMMAND")) == "" {
		cmd.Env = append(cmd.Env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	combined := strings.TrimSpace(stdout.String())
	if stderrStr := strings.TrimSpace(stderr.String()); stderrStr != "" {
		if combined != "" {
			combined += "\n"
		}
		combined += stderrStr
	}
	combined = sanitizeGitSecret(combined, secretToRedact)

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

	if stdoutStr := sanitizeGitSecret(stdout.String(), secretToRedact); strings.TrimSpace(stdoutStr) != "" {
		return stdoutStr, nil
	}
	return combined, nil
}

func relPipeWriteChangelogFile(repoPath, tagName, body string) (written bool, duplicate bool, err error) {
	changelogPath := filepath.Join(repoPath, "CHANGELOG.md")
	section := relPipeFormatChangelogSection(tagName, body)

	existingBytes, readErr := os.ReadFile(changelogPath)
	if readErr != nil {
		if !os.IsNotExist(readErr) {
			return false, false, fmt.Errorf("CHANGELOG.md konnte nicht gelesen werden: %w", readErr)
		}
		content := "# Changelog\n\n" + section + "\n"
		if err := os.WriteFile(changelogPath, []byte(content), 0o644); err != nil {
			return false, false, fmt.Errorf("CHANGELOG.md konnte nicht erstellt werden: %w", err)
		}
		return true, false, nil
	}

	existing := strings.ReplaceAll(string(existingBytes), "\r\n", "\n")
	if relPipeChangelogContainsTag(existing, tagName) {
		return false, true, nil
	}

	trimmed := strings.TrimSpace(existing)
	var updated string
	if trimmed == "" {
		updated = "# Changelog\n\n" + section + "\n"
	} else {
		lines := strings.Split(existing, "\n")
		firstH2 := -1
		hasH1 := false
		for i, line := range lines {
			t := strings.TrimSpace(line)
			if !hasH1 && strings.HasPrefix(t, "# ") {
				hasH1 = true
			}
			if strings.HasPrefix(t, "## ") {
				firstH2 = i
				break
			}
		}

		switch {
		case firstH2 >= 0:
			prefix := strings.TrimRight(strings.Join(lines[:firstH2], "\n"), "\n \t")
			suffix := strings.TrimLeft(strings.Join(lines[firstH2:], "\n"), "\n")
			if prefix == "" {
				updated = "# Changelog\n\n" + section + "\n\n" + strings.TrimRight(suffix, "\n") + "\n"
			} else {
				updated = prefix + "\n\n" + section + "\n\n" + strings.TrimRight(suffix, "\n") + "\n"
			}
		case hasH1:
			updated = strings.TrimRight(existing, "\n \t") + "\n\n" + section + "\n"
		default:
			updated = "# Changelog\n\n" + section + "\n\n" + trimmed + "\n"
		}
	}

	if err := os.WriteFile(changelogPath, []byte(updated), 0o644); err != nil {
		return false, false, fmt.Errorf("CHANGELOG.md konnte nicht geschrieben werden: %w", err)
	}
	return true, false, nil
}

func relPipeFormatChangelogSection(tagName, body string) string {
	trimmed := strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	dateStr := time.Now().UTC().Format("2006-01-02")
	if trimmed == "" {
		return fmt.Sprintf("## %s (%s)", tagName, dateStr)
	}
	firstLine := trimmed
	if idx := strings.IndexByte(trimmed, '\n'); idx >= 0 {
		firstLine = trimmed[:idx]
	}
	if strings.HasPrefix(strings.TrimSpace(firstLine), "## ") && relPipeHeadingHasTag(firstLine, tagName) {
		return trimmed
	}
	return fmt.Sprintf("## %s (%s)\n\n%s", tagName, dateStr, trimmed)
}

func relPipeChangelogContainsTag(content, tagName string) bool {
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "## ") && relPipeHeadingHasTag(line, tagName) {
			return true
		}
	}
	return false
}

func relPipeHeadingHasTag(headingLine, tagName string) bool {
	tag := strings.TrimSpace(tagName)
	if tag == "" {
		return false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(headingLine), "##"))
	searchFrom := 0
	for {
		idx := strings.Index(rest[searchFrom:], tag)
		if idx < 0 {
			return false
		}
		start := searchFrom + idx
		end := start + len(tag)

		leftOK := start == 0 || relPipeIsTagBoundary(rest[start-1])
		rightOK := end == len(rest) || relPipeIsTagBoundary(rest[end])
		if leftOK && rightOK {
			return true
		}
		searchFrom = end
	}
}

func relPipeIsTagBoundary(b byte) bool {
	switch b {
	case ' ', '\t', '[', ']', '(', ')', ':', ',', ';':
		return true
	default:
		return false
	}
}

func relPipeShortSHA(sha string) string {
	s := strings.TrimSpace(sha)
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

func relPipeNonEmpty(val, fallback string) string {
	if s := strings.TrimSpace(val); s != "" {
		return s
	}
	return fallback
}

func relPipeProviderLabel(p ProviderType) string {
	switch p {
	case ProviderGitHub:
		return "GitHub"
	case ProviderGitLab:
		return "GitLab"
	default:
		return "Git-Forge"
	}
}
