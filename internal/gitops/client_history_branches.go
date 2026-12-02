package gitops

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	hbDefaultTimeout     = 20 * time.Second
	hbSubmoduleTimeout   = 120 * time.Second
	hbMaxCommitDiffBytes = 128 * 1024
	hbMaxStashDiffBytes  = 64 * 1024
	hbCommitLogFormat    = "%x1e%H%x1f%h%x1f%P%x1f%an%x1f%ae%x1f%aI%x1f%ar%x1f%D%x1f%s%x1f%b"
)

var (
	hbHexRegex        = regexp.MustCompile(`^[0-9a-fA-F]{4,64}$`)
	hbStashRefRegex   = regexp.MustCompile(`^stash@\{[0-9]+\}$`)
	hbRemoteNameRegex = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	hbSCPRemoteRegex  = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9._-]+:[^\s]+$`)
)

func hbRunGit(ctx context.Context, repoPath string, timeout time.Duration, extraEnv []string, args ...string) (string, error) {
	if timeout <= 0 {
		timeout = hbDefaultTimeout
	}
	res, err := RunGit(ctx, RunOptions{
		Dir:     repoPath,
		Timeout: timeout,
		Env:     extraEnv,
	}, args...)
	if err != nil {
		return res.Combined(), err
	}
	return res.Stdout, nil
}

func hbRunGitMutating(ctx context.Context, repoPath string, timeout time.Duration, extraEnv []string, args ...string) (string, error) {
	if timeout <= 0 {
		timeout = hbDefaultTimeout
	}
	res, err := RunGit(ctx, RunOptions{
		Dir:      repoPath,
		Timeout:  timeout,
		Env:      extraEnv,
		Mutating: true,
	}, args...)
	if err != nil {
		return res.Combined(), err
	}
	return res.Stdout, nil
}

func hbValidateRepoPath(repoPath string) (string, error) {
	p := strings.TrimSpace(repoPath)
	if p == "" {
		return "", errors.New("repository path must not be empty")
	}
	if strings.ContainsRune(p, 0) {
		return "", errors.New("repository path contains invalid null byte")
	}
	return p, nil
}

func hbHasControlOrSpace(s string, allowSpace bool) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
		if !allowSpace && (r == ' ' || r == '\t') {
			return true
		}
	}
	return false
}

func hbValidateSHA(sha string) (string, error) {
	s := strings.TrimSpace(sha)
	if !hbHexRegex.MatchString(s) {
		return "", fmt.Errorf("invalid commit sha: %q", sha)
	}
	return s, nil
}

func hbValidateBranchName(name, label string) (string, error) {
	s := strings.TrimSpace(name)
	if s == "" {
		return "", fmt.Errorf("%s must not be empty", label)
	}
	if len(s) > 256 {
		return "", fmt.Errorf("%s exceeds maximum length", label)
	}
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, ".") || strings.HasPrefix(s, "/") {
		return "", fmt.Errorf("invalid %s: %q", label, name)
	}
	if strings.HasSuffix(s, ".") || strings.HasSuffix(s, "/") || strings.HasSuffix(s, ".lock") {
		return "", fmt.Errorf("invalid %s: %q", label, name)
	}
	if s == "@" || strings.Contains(s, "..") || strings.Contains(s, "//") || strings.Contains(s, "@{") || strings.Contains(s, "/.") {
		return "", fmt.Errorf("invalid %s: %q", label, name)
	}
	if hbHasControlOrSpace(s, false) || strings.ContainsAny(s, "~^:?*[\\") {
		return "", fmt.Errorf("invalid %s: %q", label, name)
	}
	return s, nil
}

func hbValidateRevision(target string) (string, error) {
	s := strings.TrimSpace(target)
	if s == "" {
		return "", errors.New("reset target must not be empty")
	}
	if len(s) > 256 {
		return "", errors.New("reset target exceeds maximum length")
	}
	if strings.HasPrefix(s, "-") {
		return "", fmt.Errorf("invalid reset target: %q", target)
	}
	if strings.Contains(s, "..") || strings.Contains(s, "@{") || hbHasControlOrSpace(s, false) || strings.ContainsAny(s, "?*[\\;") {
		return "", fmt.Errorf("invalid reset target: %q", target)
	}
	return s, nil
}

func hbValidateCommitRef(ref string) (string, error) {
	s := strings.TrimSpace(ref)
	if s == "" {
		return "", errors.New("commit ref must not be empty")
	}
	if len(s) > 256 {
		return "", errors.New("commit ref exceeds maximum length")
	}
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, ".") || strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~") || strings.HasPrefix(s, "^") {
		return "", fmt.Errorf("invalid commit ref: %q", ref)
	}
	if strings.HasSuffix(s, ".") || strings.HasSuffix(s, "/") || strings.HasSuffix(s, ".lock") {
		return "", fmt.Errorf("invalid commit ref: %q", ref)
	}
	if strings.Contains(s, "..") || strings.Contains(s, "//") || strings.Contains(s, "/.") || strings.Contains(s, "@{") {
		return "", fmt.Errorf("invalid commit ref: %q", ref)
	}
	if hbHasControlOrSpace(s, false) || strings.ContainsAny(s, ":?*[\\;|&$`()<>\"'!{}") {
		return "", fmt.Errorf("invalid commit ref: %q", ref)
	}
	return s, nil
}

// hbValidateLogRevSpec validates a branch name, single revision, or safe revision range
// (e.g. "main", "HEAD~10..HEAD", "main...feature") for CommitLog while blocking flags and metacharacters.
func hbValidateLogRevSpec(spec string) (string, error) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return "", nil
	}
	if len(s) > 256 {
		return "", errors.New("branch/range exceeds maximum length")
	}
	if strings.HasPrefix(s, "-") {
		return "", fmt.Errorf("invalid branch/range: %q", spec)
	}
	if hbHasControlOrSpace(s, false) || strings.ContainsAny(s, ":?*[\\;|&$`()<>\"'!{}") || strings.Contains(s, "@{") {
		return "", fmt.Errorf("invalid branch/range: %q", spec)
	}

	sep := ""
	if strings.Contains(s, "...") {
		sep = "..."
	} else if strings.Contains(s, "..") {
		sep = ".."
	}

	if sep != "" {
		parts := strings.Split(s, sep)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return "", fmt.Errorf("invalid revision range: %q", spec)
		}
		left, err := hbValidateCommitRef(parts[0])
		if err != nil {
			return "", fmt.Errorf("invalid revision range %q: %w", spec, err)
		}
		right, err := hbValidateCommitRef(parts[1])
		if err != nil {
			return "", fmt.Errorf("invalid revision range %q: %w", spec, err)
		}
		return left + sep + right, nil
	}

	return hbValidateCommitRef(s)
}

func hbValidateFilterArg(val, label string) (string, error) {
	s := strings.TrimSpace(val)
	if s == "" {
		return "", nil
	}
	if strings.HasPrefix(s, "-") {
		return "", fmt.Errorf("invalid %s (must not start with '-'): %q", label, val)
	}
	if hbHasControlOrSpace(s, true) {
		return "", fmt.Errorf("invalid %s (contains control characters)", label)
	}
	return s, nil
}

func hbValidateFilePath(filePath string) (string, error) {
	s := strings.TrimSpace(filePath)
	if s == "" {
		return "", nil
	}
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, ":(") {
		return "", fmt.Errorf("invalid file path: %q", filePath)
	}
	if hbHasControlOrSpace(s, true) {
		return "", fmt.Errorf("invalid file path (contains control characters)")
	}
	if filepath.IsAbs(s) {
		return "", fmt.Errorf("file path must be relative to repository: %q", filePath)
	}
	cleaned := filepath.ToSlash(filepath.Clean(s))
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("invalid file path traversal: %q", filePath)
	}
	return s, nil
}

func hbValidateStashRef(ref string) (string, error) {
	s := strings.TrimSpace(ref)
	if !hbStashRefRegex.MatchString(s) {
		return "", fmt.Errorf("invalid stash ref (expected stash@{N}): %q", ref)
	}
	return s, nil
}

func hbValidateRemoteName(name string) (string, error) {
	s := strings.TrimSpace(name)
	if !hbRemoteNameRegex.MatchString(s) || strings.Contains(s, "..") {
		return "", fmt.Errorf("invalid remote name: %q", name)
	}
	return s, nil
}

func hbValidateRemoteURL(rawURL string) (string, error) {
	s := strings.TrimSpace(rawURL)
	if s == "" || len(s) > 2048 {
		return "", fmt.Errorf("invalid remote url: %q", rawURL)
	}
	if strings.HasPrefix(s, "-") || hbHasControlOrSpace(s, false) {
		return "", fmt.Errorf("invalid remote url: %q", rawURL)
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "ext::") || strings.HasPrefix(lower, "fd::") {
		return "", fmt.Errorf("disallowed remote url protocol: %q", rawURL)
	}
	if strings.HasPrefix(s, "/") {
		return s, nil
	}
	if hbSCPRemoteRegex.MatchString(s) {
		colonIdx := strings.IndexByte(s, ':')
		if colonIdx > 0 && colonIdx+1 < len(s) && !strings.HasPrefix(s[colonIdx+1:], "-") {
			return s, nil
		}
		return "", fmt.Errorf("invalid scp remote url: %q", rawURL)
	}
	parsed, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("invalid remote url: %w", err)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "https", "http", "ssh", "git":
		if parsed.Host == "" {
			return "", fmt.Errorf("remote url missing host: %q", rawURL)
		}
		return s, nil
	case "file":
		if parsed.Path == "" {
			return "", fmt.Errorf("file remote url missing path: %q", rawURL)
		}
		return s, nil
	default:
		return "", fmt.Errorf("unsupported remote url scheme: %q", rawURL)
	}
}

func hbTruncateUTF8(s string, maxBytes int, suffix string) string {
	return TruncateUTF8WithSuffix(s, maxBytes, suffix)
}

func hbParseCommitRecords(raw string) []CommitLogEntry {
	entries := []CommitLogEntry{}
	if strings.TrimSpace(raw) == "" {
		return entries
	}
	records := strings.Split(raw, "\x1e")
	for _, rec := range records {
		if rec == "" {
			continue
		}
		parts := strings.SplitN(rec, "\x1f", 10)
		if len(parts) < 10 {
			continue
		}
		parents := strings.Fields(parts[2])
		if parents == nil {
			parents = []string{}
		}
		refs := []string{}
		if rawRefs := strings.TrimSpace(parts[7]); rawRefs != "" {
			for _, r := range strings.Split(rawRefs, ",") {
				if trimmed := strings.TrimSpace(r); trimmed != "" {
					refs = append(refs, trimmed)
				}
			}
		}
		entries = append(entries, CommitLogEntry{
			Hash:         strings.TrimSpace(parts[0]),
			Short:        strings.TrimSpace(parts[1]),
			Parents:      parents,
			Author:       parts[3],
			Email:        parts[4],
			Date:         strings.TrimSpace(parts[5]),
			RelativeDate: strings.TrimSpace(parts[6]),
			Refs:         refs,
			Subject:      strings.TrimRight(parts[8], "\r\n"),
			Body:         strings.TrimSpace(parts[9]),
		})
	}
	return entries
}

func hbParseNameStatusZ(raw string) []CommitFileStat {
	files := []CommitFileStat{}
	if raw == "" {
		return files
	}
	tokens := strings.Split(raw, "\x00")
	for i := 0; i < len(tokens); {
		status := strings.TrimLeft(tokens[i], "\r\n")
		if status == "" {
			i++
			continue
		}
		code := status[:1]
		if (code == "R" || code == "C") && i+2 < len(tokens) {
			files = append(files, CommitFileStat{
				OldPath: tokens[i+1],
				Path:    tokens[i+2],
				Status:  code,
			})
			i += 3
			continue
		}
		if i+1 < len(tokens) {
			files = append(files, CommitFileStat{
				Path:   tokens[i+1],
				Status: code,
			})
			i += 2
			continue
		}
		break
	}
	return files
}

type hbNumstatEntry struct {
	add    int
	del    int
	binary bool
}

func hbParseNumstatZ(raw string) map[string]hbNumstatEntry {
	stats := make(map[string]hbNumstatEntry)
	if raw == "" {
		return stats
	}
	tokens := strings.Split(raw, "\x00")
	for i := 0; i < len(tokens); i++ {
		tok := strings.TrimLeft(tokens[i], "\r\n")
		if tok == "" {
			continue
		}
		parts := strings.SplitN(tok, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		isBinary := parts[0] == "-" && parts[1] == "-"
		var add, del int
		if !isBinary {
			add, _ = strconv.Atoi(parts[0])
			del, _ = strconv.Atoi(parts[1])
		}
		path := parts[2]
		if path == "" && i+2 < len(tokens) {
			// Rename/copy entry in --numstat -z: <add>\t<del>\t\x00<oldPath>\x00<newPath>\x00
			path = tokens[i+2]
			i += 2
		}
		if path != "" {
			stats[path] = hbNumstatEntry{add: add, del: del, binary: isBinary}
		}
	}
	return stats
}

func hbParseStashLine(line string) (StashEntry, bool) {
	parts := strings.SplitN(line, "\x1f", 3)
	if len(parts) < 3 {
		return StashEntry{}, false
	}
	ref := strings.TrimSpace(parts[0])
	if !hbStashRefRegex.MatchString(ref) {
		return StashEntry{}, false
	}
	openIdx := strings.IndexByte(ref, '{')
	closeIdx := strings.IndexByte(ref, '}')
	idx, err := strconv.Atoi(ref[openIdx+1 : closeIdx])
	if err != nil {
		return StashEntry{}, false
	}

	date := strings.TrimSpace(parts[1])
	rawSubject := strings.TrimSpace(parts[2])
	branch := ""
	msg := rawSubject

	if strings.HasPrefix(rawSubject, "WIP on ") {
		rest := strings.TrimPrefix(rawSubject, "WIP on ")
		if b, after, ok := strings.Cut(rest, ": "); ok {
			branch = strings.TrimSpace(b)
			msg = "WIP: " + strings.TrimSpace(after)
		}
	} else if strings.HasPrefix(rawSubject, "On ") {
		rest := strings.TrimPrefix(rawSubject, "On ")
		if b, after, ok := strings.Cut(rest, ": "); ok {
			branch = strings.TrimSpace(b)
			msg = strings.TrimSpace(after)
		}
	}

	return StashEntry{
		Ref:     ref,
		Index:   idx,
		Branch:  branch,
		Message: msg,
		Date:    date,
	}, true
}

func hbParseSubmoduleLine(line string) (SubmoduleEntry, bool) {
	line = strings.TrimRight(line, "\r")
	if strings.TrimSpace(line) == "" || len(line) < 2 {
		return SubmoduleEntry{}, false
	}
	status := "clean"
	switch line[0] {
	case ' ':
		status = "clean"
	case '-':
		status = "uninitialized"
	case '+':
		status = "modified"
	case 'U':
		status = "conflict"
	}

	rest := strings.TrimSpace(line[1:])
	sha, afterSHA, ok := strings.Cut(rest, " ")
	if !ok || sha == "" {
		return SubmoduleEntry{}, false
	}
	afterSHA = strings.TrimSpace(afterSHA)
	path := afterSHA
	desc := ""
	if strings.HasSuffix(afterSHA, ")") {
		if idx := strings.LastIndex(afterSHA, " ("); idx > 0 {
			path = strings.TrimSpace(afterSHA[:idx])
			desc = strings.TrimSpace(afterSHA[idx+2 : len(afterSHA)-1])
		}
	}
	if path == "" {
		return SubmoduleEntry{}, false
	}
	return SubmoduleEntry{
		Path:   path,
		SHA:    sha,
		Status: status,
		Desc:   desc,
	}, true
}

// CommitLog returns paginated, filterable commit history entries for repoPath.
// The branch parameter accepts either a single branch/ref or a safe revision range (e.g. "main..HEAD", "HEAD~10..HEAD").
// When filePath is non-empty, `--follow` is enabled to track history across file renames.
func CommitLog(ctx context.Context, repoPath, query, branch, author, filePath string, limit, skip int) ([]CommitLogEntry, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return []CommitLogEntry{}, err
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 300 {
		limit = 300
	}
	if skip < 0 {
		skip = 0
	}

	cleanQuery, err := hbValidateFilterArg(query, "query")
	if err != nil {
		return []CommitLogEntry{}, err
	}
	cleanAuthor, err := hbValidateFilterArg(author, "author")
	if err != nil {
		return []CommitLogEntry{}, err
	}
	cleanBranch := ""
	if strings.TrimSpace(branch) != "" {
		cleanBranch, err = hbValidateLogRevSpec(branch)
		if err != nil {
			return []CommitLogEntry{}, err
		}
	}
	cleanFile, err := hbValidateFilePath(filePath)
	if err != nil {
		return []CommitLogEntry{}, err
	}

	args := []string{
		"log",
		fmt.Sprintf("--max-count=%d", limit),
		fmt.Sprintf("--skip=%d", skip),
		"--pretty=format:" + hbCommitLogFormat,
	}
	if cleanQuery != "" {
		args = append(args, "-i", "--grep="+cleanQuery)
	}
	if cleanAuthor != "" {
		args = append(args, "--author="+cleanAuthor)
	}
	if cleanFile != "" {
		args = append(args, "--follow")
	}
	if cleanBranch != "" {
		args = append(args, cleanBranch)
	}
	if cleanFile != "" {
		args = append(args, "--", cleanFile)
	} else if cleanBranch != "" {
		args = append(args, "--")
	}

	out, err := hbRunGit(ctx, dir, hbDefaultTimeout, nil, args...)
	if err != nil {
		errLower := strings.ToLower(err.Error())
		if strings.Contains(errLower, "does not have any commits yet") ||
			strings.Contains(errLower, "bad default revision") {
			return []CommitLogEntry{}, nil
		}
		return []CommitLogEntry{}, err
	}
	return hbParseCommitRecords(out), nil
}

// CommitDetails inspects a single commit's metadata, changed files with line stats, and unified diff.
func CommitDetails(ctx context.Context, repoPath, sha string) (CommitDetail, error) {
	detail := CommitDetail{
		Files: []CommitFileStat{},
	}
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return detail, err
	}
	cleanSHA, err := hbValidateSHA(sha)
	if err != nil {
		return detail, err
	}

	metaOut, err := hbRunGit(ctx, dir, hbDefaultTimeout, nil,
		"show", "--no-patch", "--pretty=format:"+hbCommitLogFormat, cleanSHA, "--",
	)
	if err != nil {
		return detail, err
	}
	parsed := hbParseCommitRecords(metaOut)
	if len(parsed) == 0 {
		return detail, fmt.Errorf("commit metadata not found for %s", cleanSHA)
	}
	detail.Commit = parsed[0]

	nsOut, err := hbRunGit(ctx, dir, hbDefaultTimeout, nil,
		"diff-tree", "--no-commit-id", "--root", "-r", "-m", "--first-parent", "-M", "-z", "--name-status", cleanSHA,
	)
	if err != nil {
		return detail, err
	}
	files := hbParseNameStatusZ(nsOut)

	numOut, err := hbRunGit(ctx, dir, hbDefaultTimeout, nil,
		"diff-tree", "--no-commit-id", "--root", "-r", "-m", "--first-parent", "-M", "-z", "--numstat", cleanSHA,
	)
	if err != nil {
		return detail, err
	}
	numStats := hbParseNumstatZ(numOut)
	for i := range files {
		if entry, ok := numStats[files[i].Path]; ok {
			files[i].Additions = entry.add
			files[i].Deletions = entry.del
			files[i].Binary = entry.binary
		}
	}
	detail.Files = files

	var diffOut string
	if len(detail.Commit.Parents) > 1 {
		// Merge commit: use -m --first-parent consistently with diff-tree stats above.
		diffOut, err = hbRunGit(ctx, dir, hbDefaultTimeout, nil,
			"show", "--format=", "--patch", "-m", "--first-parent", cleanSHA,
		)
	} else {
		diffOut, err = hbRunGit(ctx, dir, hbDefaultTimeout, nil,
			"show", "--format=", "--patch", cleanSHA,
		)
	}
	if err != nil {
		return detail, err
	}
	detail.Diff = hbTruncateUTF8(diffOut, hbMaxCommitDiffBytes, "\n... [diff truncated]\n")
	return detail, nil
}

// BlameFile returns per-line commit attribution for relPath using `git blame --line-porcelain`,
// capped at maxLines (defaults to 2000 when <= 0).
func BlameFile(ctx context.Context, dir, relPath string, maxLines int) ([]BlameLine, error) {
	cleanDir, err := hbValidateRepoPath(dir)
	if err != nil {
		return []BlameLine{}, err
	}
	cleanRel, err := chgValidateRelPath(cleanDir, relPath)
	if err != nil {
		return []BlameLine{}, err
	}
	if maxLines <= 0 {
		maxLines = 2000
	}
	if maxLines > 20000 {
		maxLines = 20000
	}

	res, err := RunGit(ctx, RunOptions{
		Dir:     cleanDir,
		Timeout: hbDefaultTimeout,
	}, "blame", "--line-porcelain", "--", cleanRel)
	if err != nil {
		return []BlameLine{}, err
	}
	return hbParseBlameLinePorcelain(res.Stdout, maxLines), nil
}

func hbParseBlameLinePorcelain(raw string, maxLines int) []BlameLine {
	lines := []BlameLine{}
	if raw == "" {
		return lines
	}

	type commitMeta struct {
		author  string
		email   string
		date    string
		summary string
	}
	metaBySHA := make(map[string]*commitMeta)

	var (
		curSHA      string
		curOrigLine int
		curLineNum  int
		curMeta     *commitMeta
	)

	rawLines := strings.Split(raw, "\n")
	for _, rawLine := range rawLines {
		if len(lines) >= maxLines {
			break
		}
		if curSHA == "" {
			fields := strings.Fields(rawLine)
			if len(fields) < 3 || !hbHexRegex.MatchString(fields[0]) {
				continue
			}
			curSHA = fields[0]
			curOrigLine, _ = strconv.Atoi(fields[1])
			curLineNum, _ = strconv.Atoi(fields[2])
			m, ok := metaBySHA[curSHA]
			if !ok {
				m = &commitMeta{}
				metaBySHA[curSHA] = m
			}
			curMeta = m
			continue
		}

		if strings.HasPrefix(rawLine, "\t") {
			content := strings.TrimSuffix(rawLine[1:], "\r")
			short := curSHA
			if len(short) > 7 {
				short = short[:7]
			}
			lines = append(lines, BlameLine{
				LineNumber: curLineNum,
				OrigLine:   curOrigLine,
				Hash:       curSHA,
				Short:      short,
				Author:     curMeta.author,
				Email:      curMeta.email,
				Date:       curMeta.date,
				Summary:    curMeta.summary,
				Content:    content,
			})
			curSHA = ""
			curMeta = nil
			continue
		}

		switch {
		case strings.HasPrefix(rawLine, "author "):
			curMeta.author = strings.TrimSpace(strings.TrimPrefix(rawLine, "author "))
		case strings.HasPrefix(rawLine, "author-mail "):
			mail := strings.TrimSpace(strings.TrimPrefix(rawLine, "author-mail "))
			curMeta.email = strings.Trim(mail, "<>")
		case strings.HasPrefix(rawLine, "author-time "):
			tsStr := strings.TrimSpace(strings.TrimPrefix(rawLine, "author-time "))
			if sec, err := strconv.ParseInt(tsStr, 10, 64); err == nil {
				curMeta.date = time.Unix(sec, 0).UTC().Format(time.RFC3339)
			}
		case strings.HasPrefix(rawLine, "summary "):
			curMeta.summary = strings.TrimRight(strings.TrimPrefix(rawLine, "summary "), "\r")
		}
	}

	return lines
}

// FileAtCommit returns the file contents of relPath at the specified commit SHA or safe revision
// using `git show <sha>:<relPath>`.
func FileAtCommit(ctx context.Context, dir, sha, relPath string) (string, error) {
	cleanDir, err := hbValidateRepoPath(dir)
	if err != nil {
		return "", err
	}
	cleanRef, err := hbValidateCommitRef(sha)
	if err != nil {
		return "", err
	}
	cleanRel, err := chgValidateRelPath(cleanDir, relPath)
	if err != nil {
		return "", err
	}

	res, err := RunGit(ctx, RunOptions{
		Dir:     cleanDir,
		Timeout: hbDefaultTimeout,
	}, "show", cleanRef+":"+cleanRel)
	if err != nil {
		return "", err
	}
	return res.Stdout, nil
}

// CherryPick applies the changes introduced by commit sha onto the current branch.
func CherryPick(ctx context.Context, repoPath, sha string) (ActionResult, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return ActionResult{Action: "cherry-pick", Success: false, Output: err.Error()}, err
	}
	cleanSHA, err := hbValidateSHA(sha)
	if err != nil {
		return ActionResult{Action: "cherry-pick", Success: false, Output: err.Error()}, err
	}
	out, err := hbRunGitMutating(ctx, dir, hbDefaultTimeout, []string{"GIT_EDITOR=true"}, "cherry-pick", cleanSHA)
	if err != nil {
		return ActionResult{Action: "cherry-pick", Success: false, Output: out}, err
	}
	return ActionResult{Action: "cherry-pick", Success: true, Output: strings.TrimSpace(out)}, nil
}

// RevertCommit creates a new commit reverting the changes introduced by sha.
func RevertCommit(ctx context.Context, repoPath, sha string) (ActionResult, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return ActionResult{Action: "revert", Success: false, Output: err.Error()}, err
	}
	cleanSHA, err := hbValidateSHA(sha)
	if err != nil {
		return ActionResult{Action: "revert", Success: false, Output: err.Error()}, err
	}
	out, err := hbRunGitMutating(ctx, dir, hbDefaultTimeout, []string{"GIT_EDITOR=true"}, "revert", "--no-edit", cleanSHA)
	if err != nil {
		return ActionResult{Action: "revert", Success: false, Output: out}, err
	}
	return ActionResult{Action: "revert", Success: true, Output: strings.TrimSpace(out)}, nil
}

// ResetTo resets the current HEAD to target using mode ("soft", "mixed", or "hard").
func ResetTo(ctx context.Context, repoPath, target, mode string) (ActionResult, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return ActionResult{Action: "reset", Success: false, Output: err.Error()}, err
	}
	cleanTarget, err := hbValidateRevision(target)
	if err != nil {
		return ActionResult{Action: "reset", Success: false, Output: err.Error()}, err
	}
	cleanMode := strings.TrimSpace(mode)
	switch cleanMode {
	case "soft", "mixed", "hard":
	default:
		err := fmt.Errorf("invalid reset mode (must be soft, mixed, or hard): %q", mode)
		return ActionResult{Action: "reset", Success: false, Output: err.Error()}, err
	}

	out, err := hbRunGitMutating(ctx, dir, hbDefaultTimeout, nil, "reset", "--"+cleanMode, cleanTarget)
	if err != nil {
		return ActionResult{Action: "reset", Success: false, Output: out}, err
	}
	return ActionResult{Action: "reset", Success: true, Output: strings.TrimSpace(out)}, nil
}

// ListAllBranches returns all local and remote-tracking branches sorted by latest committer date.
func ListAllBranches(ctx context.Context, repoPath string) ([]LocalBranchInfo, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return []LocalBranchInfo{}, err
	}

	const branchFmt = "%(HEAD)%1f%(refname:short)%1f%(refname)%1f%(symref)%1f%(upstream:short)%1f%(upstream:track,nobracket)%1f%(objectname:short)%1f%(contents:subject)%1f%(committerdate:iso-strict)"
	out, err := hbRunGit(ctx, dir, hbDefaultTimeout, nil,
		"for-each-ref",
		"--sort=-committerdate",
		"--format="+branchFmt,
		"refs/heads",
		"refs/remotes",
	)
	if err != nil {
		return []LocalBranchInfo{}, err
	}

	branches := []LocalBranchInfo{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.SplitN(line, "\x1f", 9)
		if len(parts) < 9 {
			continue
		}
		fullRef := parts[2]
		symref := strings.TrimSpace(parts[3])
		if symref != "" || strings.HasSuffix(fullRef, "/HEAD") {
			continue
		}
		branches = append(branches, LocalBranchInfo{
			Name:        parts[1],
			FullRef:     fullRef,
			Remote:      strings.HasPrefix(fullRef, "refs/remotes/"),
			Current:     strings.TrimSpace(parts[0]) == "*",
			Upstream:    parts[4],
			TrackStatus: parts[5],
			CommitSHA:   parts[6],
			CommitSubj:  parts[7],
			CommitDate:  parts[8],
		})
	}
	return branches, nil
}

// DeleteBranch deletes a local branch using -d (safe) or -D (force).
func DeleteBranch(ctx context.Context, repoPath, branch string, force bool) (ActionResult, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return ActionResult{Action: "delete-branch", Success: false, Output: err.Error()}, err
	}
	cleanBranch, err := hbValidateBranchName(branch, "branch")
	if err != nil {
		return ActionResult{Action: "delete-branch", Success: false, Output: err.Error()}, err
	}
	flag := "-d"
	if force {
		flag = "-D"
	}
	out, err := hbRunGitMutating(ctx, dir, hbDefaultTimeout, nil, "branch", flag, cleanBranch)
	if err != nil {
		return ActionResult{Action: "delete-branch", Success: false, Output: out}, err
	}
	return ActionResult{Action: "delete-branch", Success: true, Output: strings.TrimSpace(out)}, nil
}

// RenameBranch renames a local branch from oldName to newName.
func RenameBranch(ctx context.Context, repoPath, oldName, newName string) (ActionResult, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return ActionResult{Action: "rename-branch", Success: false, Output: err.Error()}, err
	}
	cleanOld, err := hbValidateBranchName(oldName, "old branch name")
	if err != nil {
		return ActionResult{Action: "rename-branch", Success: false, Output: err.Error()}, err
	}
	cleanNew, err := hbValidateBranchName(newName, "new branch name")
	if err != nil {
		return ActionResult{Action: "rename-branch", Success: false, Output: err.Error()}, err
	}
	out, err := hbRunGitMutating(ctx, dir, hbDefaultTimeout, nil, "branch", "-m", cleanOld, cleanNew)
	if err != nil {
		return ActionResult{Action: "rename-branch", Success: false, Output: out}, err
	}
	return ActionResult{Action: "rename-branch", Success: true, Output: strings.TrimSpace(out)}, nil
}

// MergeBranch merges sourceBranch into the currently checked-out branch.
func MergeBranch(ctx context.Context, repoPath, sourceBranch string, noFF, squash bool) (ActionResult, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return ActionResult{Action: "merge", Success: false, Output: err.Error()}, err
	}
	cleanSource, err := hbValidateBranchName(sourceBranch, "source branch")
	if err != nil {
		return ActionResult{Action: "merge", Success: false, Output: err.Error()}, err
	}
	if noFF && squash {
		err := errors.New("cannot combine --no-ff and --squash")
		return ActionResult{Action: "merge", Success: false, Output: err.Error()}, err
	}

	args := []string{"merge"}
	if squash {
		args = append(args, "--squash")
	} else {
		if noFF {
			args = append(args, "--no-ff")
		}
		args = append(args, "--no-edit")
	}
	args = append(args, cleanSource)

	out, err := hbRunGitMutating(ctx, dir, hbDefaultTimeout, []string{"GIT_EDITOR=true"}, args...)
	if err != nil {
		return ActionResult{Action: "merge", Success: false, Output: out}, err
	}
	return ActionResult{Action: "merge", Success: true, Output: strings.TrimSpace(out)}, nil
}

// RebaseBranch rebases the current branch onto ontoBranch.
func RebaseBranch(ctx context.Context, repoPath, ontoBranch string) (ActionResult, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return ActionResult{Action: "rebase", Success: false, Output: err.Error()}, err
	}
	cleanOnto, err := hbValidateBranchName(ontoBranch, "onto branch")
	if err != nil {
		return ActionResult{Action: "rebase", Success: false, Output: err.Error()}, err
	}
	out, err := hbRunGitMutating(ctx, dir, hbDefaultTimeout, []string{"GIT_EDITOR=true", "GIT_SEQUENCE_EDITOR=true"}, "rebase", cleanOnto)
	if err != nil {
		return ActionResult{Action: "rebase", Success: false, Output: out}, err
	}
	return ActionResult{Action: "rebase", Success: true, Output: strings.TrimSpace(out)}, nil
}

// ContinueOrAbortOp continues, aborts, or skips an in-progress merge, rebase, cherry-pick, or revert non-interactively.
// The "skip" action (--skip) is supported for "rebase" and "cherry-pick".
func ContinueOrAbortOp(ctx context.Context, repoPath, op, action string) (ActionResult, error) {
	cleanOp := strings.TrimSpace(op)
	cleanAction := strings.TrimSpace(action)
	actionName := cleanOp + "-" + cleanAction

	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return ActionResult{Action: actionName, Success: false, Output: err.Error()}, err
	}
	switch cleanOp {
	case "merge", "rebase", "cherry-pick", "revert":
	default:
		err := fmt.Errorf("invalid git operation (must be merge, rebase, cherry-pick, or revert): %q", op)
		return ActionResult{Action: "op-control", Success: false, Output: err.Error()}, err
	}
	switch cleanAction {
	case "continue", "abort":
	case "skip":
		if cleanOp != "rebase" && cleanOp != "cherry-pick" {
			err := fmt.Errorf("action %q is only supported for rebase and cherry-pick (got %q)", cleanAction, cleanOp)
			return ActionResult{Action: actionName, Success: false, Output: err.Error()}, err
		}
	default:
		err := fmt.Errorf("invalid operation action (must be continue, abort, or skip): %q", action)
		return ActionResult{Action: actionName, Success: false, Output: err.Error()}, err
	}

	out, err := hbRunGitMutating(ctx, dir, hbDefaultTimeout, []string{"GIT_EDITOR=true", "GIT_SEQUENCE_EDITOR=true"}, cleanOp, "--"+cleanAction)
	if err != nil {
		return ActionResult{Action: actionName, Success: false, Output: out}, err
	}
	return ActionResult{Action: actionName, Success: true, Output: strings.TrimSpace(out)}, nil
}

// ListStashes returns all entries currently stored in the git stash stack.
func ListStashes(ctx context.Context, repoPath string) ([]StashEntry, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return []StashEntry{}, err
	}
	out, err := hbRunGit(ctx, dir, hbDefaultTimeout, nil, "stash", "list", "--pretty=format:%gd%x1f%aI%x1f%gs")
	if err != nil {
		return []StashEntry{}, err
	}
	stashes := []StashEntry{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if entry, ok := hbParseStashLine(line); ok {
			stashes = append(stashes, entry)
		}
	}
	return stashes, nil
}

// CreateStash creates a new stash entry via git stash push.
func CreateStash(ctx context.Context, repoPath, message string, includeUntracked, keepIndex bool) (ActionResult, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return ActionResult{Action: "stash-push", Success: false, Output: err.Error()}, err
	}
	msg := strings.TrimSpace(message)
	if msg != "" && hbHasControlOrSpace(msg, true) {
		err := errors.New("stash message must not contain control characters")
		return ActionResult{Action: "stash-push", Success: false, Output: err.Error()}, err
	}

	args := []string{"stash", "push"}
	if includeUntracked {
		args = append(args, "-u")
	}
	if keepIndex {
		args = append(args, "-k")
	}
	if msg != "" {
		args = append(args, "-m", msg)
	}

	out, err := hbRunGitMutating(ctx, dir, hbDefaultTimeout, nil, args...)
	if err != nil {
		return ActionResult{Action: "stash-push", Success: false, Output: out}, err
	}
	return ActionResult{Action: "stash-push", Success: true, Output: strings.TrimSpace(out)}, nil
}

// StashDiff returns the unified diff of a stash entry (capped at 64KB UTF-8 safe).
func StashDiff(ctx context.Context, repoPath, ref string) (string, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return "", err
	}
	cleanRef, err := hbValidateStashRef(ref)
	if err != nil {
		return "", err
	}
	out, err := hbRunGit(ctx, dir, hbDefaultTimeout, nil, "stash", "show", "-p", cleanRef)
	if err != nil {
		return "", err
	}
	return hbTruncateUTF8(out, hbMaxStashDiffBytes, "\n... [stash diff truncated]\n"), nil
}

// ApplyStash applies (or pops) a stash entry identified by ref (stash@{N}).
func ApplyStash(ctx context.Context, repoPath, ref string, pop bool) (ActionResult, error) {
	action := "stash-apply"
	subcmd := "apply"
	if pop {
		action = "stash-pop"
		subcmd = "pop"
	}
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return ActionResult{Action: action, Success: false, Output: err.Error()}, err
	}
	cleanRef, err := hbValidateStashRef(ref)
	if err != nil {
		return ActionResult{Action: action, Success: false, Output: err.Error()}, err
	}
	out, err := hbRunGitMutating(ctx, dir, hbDefaultTimeout, nil, "stash", subcmd, cleanRef)
	if err != nil {
		return ActionResult{Action: action, Success: false, Output: out}, err
	}
	return ActionResult{Action: action, Success: true, Output: strings.TrimSpace(out)}, nil
}

// DropStash deletes a stash entry identified by ref (stash@{N}).
func DropStash(ctx context.Context, repoPath, ref string) (ActionResult, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return ActionResult{Action: "stash-drop", Success: false, Output: err.Error()}, err
	}
	cleanRef, err := hbValidateStashRef(ref)
	if err != nil {
		return ActionResult{Action: "stash-drop", Success: false, Output: err.Error()}, err
	}
	out, err := hbRunGitMutating(ctx, dir, hbDefaultTimeout, nil, "stash", "drop", cleanRef)
	if err != nil {
		return ActionResult{Action: "stash-drop", Success: false, Output: out}, err
	}
	return ActionResult{Action: "stash-drop", Success: true, Output: strings.TrimSpace(out)}, nil
}

// ListRemotes returns all configured Git remotes with their sanitized fetch and push URLs grouped by remote name.
func ListRemotes(ctx context.Context, repoPath string) ([]RemoteEntry, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return []RemoteEntry{}, err
	}
	out, err := hbRunGit(ctx, dir, hbDefaultTimeout, nil, "remote", "-v")
	if err != nil {
		return []RemoteEntry{}, err
	}

	order := []string{}
	byName := make(map[string]*RemoteEntry)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if line == "" {
			continue
		}
		var name, rest string
		if n, r, ok := strings.Cut(line, "\t"); ok {
			name = strings.TrimSpace(n)
			rest = strings.TrimSpace(r)
		} else if n, r, ok := strings.Cut(line, " "); ok {
			name = strings.TrimSpace(n)
			rest = strings.TrimSpace(r)
		} else {
			continue
		}
		if name == "" {
			continue
		}
		entry, exists := byName[name]
		if !exists {
			entry = &RemoteEntry{Name: name}
			byName[name] = entry
			order = append(order, name)
		}
		switch {
		case strings.HasSuffix(rest, " (fetch)"):
			entry.FetchURL = SanitizeURL(strings.TrimSuffix(rest, " (fetch)"))
		case strings.HasSuffix(rest, " (push)"):
			entry.PushURL = SanitizeURL(strings.TrimSuffix(rest, " (push)"))
		default:
			sanitized := SanitizeURL(rest)
			if entry.FetchURL == "" {
				entry.FetchURL = sanitized
			}
			if entry.PushURL == "" {
				entry.PushURL = sanitized
			}
		}
	}

	remotes := make([]RemoteEntry, 0, len(order))
	for _, name := range order {
		remotes = append(remotes, *byName[name])
	}
	return remotes, nil
}

// AddRemote registers a new Git remote with the given name and URL.
func AddRemote(ctx context.Context, repoPath, name, rawURL string) (ActionResult, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return ActionResult{Action: "remote-add", Success: false, Output: err.Error()}, err
	}
	cleanName, err := hbValidateRemoteName(name)
	if err != nil {
		return ActionResult{Action: "remote-add", Success: false, Output: err.Error()}, err
	}
	cleanURL, err := hbValidateRemoteURL(rawURL)
	if err != nil {
		return ActionResult{Action: "remote-add", Success: false, Output: err.Error()}, err
	}
	out, err := hbRunGitMutating(ctx, dir, hbDefaultTimeout, nil, "remote", "add", cleanName, cleanURL)
	if err != nil {
		return ActionResult{Action: "remote-add", Success: false, Output: out}, err
	}
	return ActionResult{Action: "remote-add", Success: true, Output: strings.TrimSpace(out)}, nil
}

// SetRemoteURL updates the URL of an existing Git remote.
func SetRemoteURL(ctx context.Context, repoPath, name, rawURL string) (ActionResult, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return ActionResult{Action: "remote-set-url", Success: false, Output: err.Error()}, err
	}
	cleanName, err := hbValidateRemoteName(name)
	if err != nil {
		return ActionResult{Action: "remote-set-url", Success: false, Output: err.Error()}, err
	}
	cleanURL, err := hbValidateRemoteURL(rawURL)
	if err != nil {
		return ActionResult{Action: "remote-set-url", Success: false, Output: err.Error()}, err
	}
	out, err := hbRunGitMutating(ctx, dir, hbDefaultTimeout, nil, "remote", "set-url", cleanName, cleanURL)
	if err != nil {
		return ActionResult{Action: "remote-set-url", Success: false, Output: out}, err
	}
	return ActionResult{Action: "remote-set-url", Success: true, Output: strings.TrimSpace(out)}, nil
}

// RemoveRemote removes a configured Git remote by name.
func RemoveRemote(ctx context.Context, repoPath, name string) (ActionResult, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return ActionResult{Action: "remote-remove", Success: false, Output: err.Error()}, err
	}
	cleanName, err := hbValidateRemoteName(name)
	if err != nil {
		return ActionResult{Action: "remote-remove", Success: false, Output: err.Error()}, err
	}
	out, err := hbRunGitMutating(ctx, dir, hbDefaultTimeout, nil, "remote", "remove", cleanName)
	if err != nil {
		return ActionResult{Action: "remote-remove", Success: false, Output: out}, err
	}
	return ActionResult{Action: "remote-remove", Success: true, Output: strings.TrimSpace(out)}, nil
}

// ListSubmodules returns the status of all Git submodules in repoPath.
func ListSubmodules(ctx context.Context, repoPath string) ([]SubmoduleEntry, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return []SubmoduleEntry{}, err
	}
	out, err := hbRunGit(ctx, dir, hbDefaultTimeout, nil, "submodule", "status")
	if err != nil {
		return []SubmoduleEntry{}, err
	}
	entries := []SubmoduleEntry{}
	for _, line := range strings.Split(out, "\n") {
		if entry, ok := hbParseSubmoduleLine(line); ok {
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

// UpdateSubmodules initializes and recursively updates all Git submodules.
func UpdateSubmodules(ctx context.Context, repoPath string) (ActionResult, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return ActionResult{Action: "submodule-update", Success: false, Output: err.Error()}, err
	}
	out, err := hbRunGitMutating(ctx, dir, hbSubmoduleTimeout, nil, "submodule", "update", "--init", "--recursive")
	if err != nil {
		return ActionResult{Action: "submodule-update", Success: false, Output: out}, err
	}
	return ActionResult{Action: "submodule-update", Success: true, Output: strings.TrimSpace(out)}, nil
}

// DeleteTag deletes a local Git tag by name.
func DeleteTag(ctx context.Context, repoPath, tagName string) (ActionResult, error) {
	dir, err := hbValidateRepoPath(repoPath)
	if err != nil {
		return ActionResult{Action: "delete-tag", Success: false, Output: err.Error()}, err
	}
	cleanTag, err := hbValidateBranchName(tagName, "tag name")
	if err != nil {
		return ActionResult{Action: "delete-tag", Success: false, Output: err.Error()}, err
	}
	out, err := hbRunGitMutating(ctx, dir, hbDefaultTimeout, nil, "tag", "-d", cleanTag)
	if err != nil {
		return ActionResult{Action: "delete-tag", Success: false, Output: out}, err
	}
	return ActionResult{Action: "delete-tag", Success: true, Output: strings.TrimSpace(out)}, nil
}
