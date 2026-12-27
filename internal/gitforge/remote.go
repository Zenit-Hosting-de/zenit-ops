package gitforge

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

func sanitizeRemoteURLForError(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	sanitized := gitops.SanitizeURL(trimmed)
	if sanitized != trimmed {
		return sanitized
	}
	// gitops.SanitizeURL returns trimmed unchanged when url.Parse fails (e.g. control
	// characters, invalid percent-escapes, or empty scheme like "://user:pass@host/repo")
	// or when SCP-style input contains a slash before '@'. Strip userinfo heuristically.
	if schemeIdx := strings.Index(sanitized, "://"); schemeIdx >= 0 {
		prefix := sanitized[:schemeIdx+3]
		rest := sanitized[schemeIdx+3:]
		pathStart := strings.IndexAny(rest, "/?#")
		authority := rest
		tail := ""
		if pathStart >= 0 {
			authority = rest[:pathStart]
			tail = rest[pathStart:]
		}
		if atIdx := strings.LastIndex(authority, "@"); atIdx >= 0 {
			return prefix + authority[atIdx+1:] + tail
		}
		return sanitized
	}
	if atIdx := strings.LastIndex(sanitized, "@"); atIdx >= 0 {
		if colonIdx := strings.IndexByte(sanitized[:atIdx], ':'); colonIdx >= 0 {
			return sanitized[:colonIdx] + sanitized[atIdx:]
		}
	}
	return sanitized
}

// ParseRemoteURL parses SSH SCP-style, ssh://, git://, and HTTP/HTTPS Git remote URLs
// for GitHub and GitLab (including self-hosted instances with custom ports and nested subgroups).
func ParseRemoteURL(raw string) (ParsedRemote, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedRemote{}, errors.New("remote URL is empty")
	}

	var (
		scheme   string
		host     string
		hostname string
		baseURL  string
		rawPath  string
		cleanRaw = trimmed
	)

	if strings.Contains(trimmed, "://") {
		u, err := url.Parse(trimmed)
		if err != nil {
			return ParsedRemote{}, fmt.Errorf("invalid remote URL %q", sanitizeRemoteURLForError(trimmed))
		}

		scheme = strings.ToLower(strings.TrimSpace(u.Scheme))
		if scheme == "" {
			return ParsedRemote{}, fmt.Errorf("remote URL %q is missing a scheme", sanitizeRemoteURLForError(trimmed))
		}

		hostname = strings.ToLower(strings.TrimSpace(u.Hostname()))
		if hostname == "" {
			return ParsedRemote{}, fmt.Errorf("remote URL %q is missing a host", sanitizeRemoteURLForError(trimmed))
		}

		port := u.Port()
		rawPath = u.Path

		switch scheme {
		case "http", "https":
			host = formatHostPort(hostname, port, scheme)
			baseURL = scheme + "://" + host
			if u.User != nil {
				sanitized := *u
				sanitized.User = nil
				sanitized.Scheme = scheme
				sanitized.Host = host
				cleanRaw = sanitized.String()
			}
		case "ssh", "git":
			// SSH/git transport ports (e.g. :2222) are not web/API ports.
			host = hostname
			baseURL = "https://" + formatHostnameForURL(hostname)
			if u.User != nil {
				if _, hasPass := u.User.Password(); hasPass {
					sanitized := *u
					sanitized.User = url.User(u.User.Username())
					cleanRaw = sanitized.String()
				}
			}
		default:
			return ParsedRemote{}, fmt.Errorf("unsupported remote URL scheme %q", scheme)
		}
	} else {
		// SCP-style SSH URL: [user[:pass]@]host:owner/repo[.git]
		// Skip past any [user[:pass]@] prefix before locating the host:path colon or IPv6 brackets.
		hostStart := 0
		authorityEnd := strings.IndexAny(trimmed, `/\`)
		if authorityEnd < 0 {
			authorityEnd = len(trimmed)
		}
		if atIdx := strings.LastIndex(trimmed[:authorityEnd], "@"); atIdx >= 0 {
			hostStart = atIdx + 1
		}
		hostAndPath := trimmed[hostStart:]

		relColon := strings.Index(hostAndPath, ":")
		if openIdx := strings.Index(hostAndPath, "["); openIdx >= 0 && (relColon < 0 || openIdx < relColon) {
			closeRel := strings.Index(hostAndPath[openIdx:], "]")
			if closeRel < 0 {
				return ParsedRemote{}, fmt.Errorf("invalid remote URL %q", sanitizeRemoteURLForError(trimmed))
			}
			afterBracket := openIdx + closeRel + 1
			if afterBracket >= len(hostAndPath) || hostAndPath[afterBracket] != ':' {
				return ParsedRemote{}, fmt.Errorf("invalid remote URL %q", sanitizeRemoteURLForError(trimmed))
			}
			relColon = afterBracket
		}
		if relColon < 0 {
			return ParsedRemote{}, fmt.Errorf("invalid remote URL %q", sanitizeRemoteURLForError(trimmed))
		}
		if relColon == 0 {
			return ParsedRemote{}, fmt.Errorf("remote URL %q is missing a host", sanitizeRemoteURLForError(trimmed))
		}

		left := hostAndPath[:relColon]
		rawPath = hostAndPath[relColon+1:]
		if strings.Contains(left, "/") || strings.Contains(left, "\\") {
			return ParsedRemote{}, fmt.Errorf("invalid remote URL %q", sanitizeRemoteURLForError(trimmed))
		}

		hostname = strings.ToLower(strings.TrimSpace(left))
		if strings.HasPrefix(hostname, "[") && strings.HasSuffix(hostname, "]") {
			hostname = strings.TrimPrefix(hostname, "[")
			hostname = strings.TrimSuffix(hostname, "]")
		}
		if strings.ContainsAny(hostname, "[]") {
			return ParsedRemote{}, fmt.Errorf("invalid remote URL %q", sanitizeRemoteURLForError(trimmed))
		}
		if hostname == "" {
			return ParsedRemote{}, fmt.Errorf("remote URL %q is missing a host", sanitizeRemoteURLForError(trimmed))
		}

		scheme = "ssh"
		host = hostname
		baseURL = "https://" + formatHostnameForURL(hostname)
		cleanRaw = sanitizeRemoteURLForError(trimmed)
	}

	providerGuess := guessProviderFromHost(hostname)

	// Detect self-hosted GitLab mounted under a /gitlab subpath (e.g. https://host/gitlab/org/repo.git)
	// on non-cloud hosts when at least 3 path segments exist (subpath + owner + repo).
	if (scheme == "http" || scheme == "https") && !isPublicCloudForgeHost(hostname) {
		if prefix, stripped, ok := stripGitLabSubpath(rawPath); ok {
			baseURL = strings.TrimRight(baseURL, "/") + "/" + prefix
			rawPath = stripped
			if providerGuess == "" {
				providerGuess = ProviderGitLab
			}
		}
	}

	owner, repo, fullPath, err := splitRepoPath(rawPath)
	if err != nil {
		return ParsedRemote{}, fmt.Errorf("invalid remote URL path in %q: %w", sanitizeRemoteURLForError(cleanRaw), err)
	}

	return ParsedRemote{
		RawURL:        cleanRaw,
		Host:          host,
		Scheme:        scheme,
		BaseURL:       baseURL,
		ProviderGuess: providerGuess,
		Owner:         owner,
		Repo:          repo,
		FullPath:      fullPath,
	}, nil
}

// ApplyInstanceBasePath strips a configured instance's subpath prefix (e.g. "/gitlab" or "/scm")
// from parsed.FullPath and parsed.Owner when the remote URL includes that mount prefix,
// while updating parsed.BaseURL accordingly and avoiding double-stripping.
func ApplyInstanceBasePath(parsed ParsedRemote, instanceBaseURL string) ParsedRemote {
	trimmedBase := strings.TrimSpace(instanceBaseURL)
	if trimmedBase == "" || parsed.FullPath == "" {
		return parsed
	}
	if !strings.Contains(trimmedBase, "://") {
		trimmedBase = "https://" + strings.TrimLeft(trimmedBase, "/")
	}
	u, err := url.Parse(trimmedBase)
	if err != nil {
		return parsed
	}
	basePath := strings.Trim(strings.TrimSpace(u.Path), "/")
	if basePath == "" {
		return parsed
	}

	// Avoid double-stripping if ParseRemoteURL already absorbed this basePath into parsed.BaseURL.
	if pu, pErr := url.Parse(parsed.BaseURL); pErr == nil {
		existingPath := strings.Trim(strings.TrimSpace(pu.Path), "/")
		if strings.EqualFold(existingPath, basePath) {
			return parsed
		}
	}

	lowerFull := strings.ToLower(parsed.FullPath)
	lowerPrefix := strings.ToLower(basePath) + "/"
	if !strings.HasPrefix(lowerFull, lowerPrefix) {
		return parsed
	}

	remainder := parsed.FullPath[len(basePath)+1:]
	owner, repo, fullPath, splitErr := splitRepoPath(remainder)
	if splitErr != nil {
		return parsed
	}
	parsed.Owner = owner
	parsed.Repo = repo
	parsed.FullPath = fullPath
	parsed.BaseURL = strings.TrimRight(parsed.BaseURL, "/") + "/" + basePath
	return parsed
}

func isPublicCloudForgeHost(hostname string) bool {
	switch strings.ToLower(strings.TrimSpace(hostname)) {
	case "github.com", "www.github.com", "gitlab.com", "www.gitlab.com":
		return true
	default:
		return false
	}
}

func stripGitLabSubpath(rawPath string) (prefix string, remainder string, ok bool) {
	p := strings.Trim(strings.TrimSpace(rawPath), "/")
	cleaned := p
	if strings.HasSuffix(strings.ToLower(cleaned), ".git") {
		cleaned = strings.TrimRight(cleaned[:len(cleaned)-4], "/")
	}
	rawParts := strings.Split(cleaned, "/")
	parts := make([]string, 0, len(rawParts))
	for _, seg := range rawParts {
		if s := strings.TrimSpace(seg); s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) < 3 {
		return "", "", false
	}
	if !strings.EqualFold(parts[0], "gitlab") {
		return "", "", false
	}
	return parts[0], strings.Join(parts[1:], "/"), true
}

// NormalizeBaseURL normalizes a forge instance base URL, applying provider defaults when empty,
// ensuring an https:// scheme if none is given (preserving explicit http://), lowercasing host,
// stripping any embedded userinfo, and removing trailing slashes.
func NormalizeBaseURL(provider ProviderType, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		switch provider {
		case ProviderGitHub:
			return "https://github.com"
		case ProviderGitLab:
			return "https://gitlab.com"
		default:
			return ""
		}
	}

	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		if strings.Contains(trimmed, "://") {
			// Replace non-HTTP scheme or preserve as parsed below.
		} else {
			trimmed = "https://" + strings.TrimLeft(trimmed, "/")
		}
	}

	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return strings.TrimRight(trimmed, "/")
	}

	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		scheme = "https"
	}

	hostname := strings.ToLower(u.Hostname())
	host := formatHostPort(hostname, u.Port(), scheme)

	cleanPath := strings.TrimRight(u.Path, "/")
	return scheme + "://" + host + cleanPath
}

// ResolveAPIBaseURL computes the REST API base URL for the given forge instance.
func ResolveAPIBaseURL(inst InstanceConfig) string {
	if api := strings.TrimSpace(inst.APIBaseURL); api != "" {
		return strings.TrimRight(api, "/")
	}

	base := NormalizeBaseURL(inst.Provider, inst.BaseURL)
	if base == "" {
		return ""
	}

	switch inst.Provider {
	case ProviderGitHub:
		if u, err := url.Parse(base); err == nil && strings.ToLower(u.Hostname()) == "github.com" {
			return "https://api.github.com"
		}
		return base + "/api/v3"
	case ProviderGitLab:
		return base + "/api/v4"
	default:
		return base
	}
}

// MaskToken returns a redacted preview of a personal access token safe for UI display.
func MaskToken(token string) string {
	t := strings.TrimSpace(token)
	if t == "" {
		return ""
	}
	runes := []rune(t)
	if len(runes) <= 8 {
		return "****"
	}
	prefixLen := 4
	if len(runes) >= 12 {
		prefixLen = 6
	}
	return string(runes[:prefixLen]) + "..." + string(runes[len(runes)-4:])
}

func guessProviderFromHost(hostname string) ProviderType {
	h := strings.ToLower(strings.TrimSpace(hostname))
	switch {
	case h == "github.com" || strings.Contains(h, "github"):
		return ProviderGitHub
	case h == "gitlab.com" || strings.Contains(h, "gitlab"):
		return ProviderGitLab
	default:
		return ""
	}
}

func splitRepoPath(rawPath string) (owner, repo, fullPath string, err error) {
	p := strings.TrimSpace(rawPath)
	p = strings.Trim(p, "/")
	if strings.HasSuffix(strings.ToLower(p), ".git") {
		p = p[:len(p)-4]
		p = strings.TrimRight(p, "/")
	}
	if p == "" {
		return "", "", "", errors.New("repository path is empty")
	}

	rawParts := strings.Split(p, "/")
	parts := make([]string, 0, len(rawParts))
	for _, seg := range rawParts {
		seg = strings.TrimSpace(seg)
		if seg != "" {
			parts = append(parts, seg)
		}
	}
	if len(parts) < 2 {
		return "", "", "", errors.New("repository path must contain at least owner and repo")
	}

	repo = parts[len(parts)-1]
	owner = strings.Join(parts[:len(parts)-1], "/")
	fullPath = owner + "/" + repo
	return owner, repo, fullPath, nil
}

func formatHostnameForURL(hostname string) string {
	if strings.Contains(hostname, ":") && !strings.HasPrefix(hostname, "[") {
		return "[" + hostname + "]"
	}
	return hostname
}

func formatHostPort(hostname, port, scheme string) string {
	if port == "" || (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		return formatHostnameForURL(hostname)
	}
	return net.JoinHostPort(hostname, port)
}

// normalizeHostKey extracts lowercase host:port (if non-default port) and bare hostname
// from either a URL or a raw host/host:port string.
func normalizeHostKey(raw string) (hostPort, hostname string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", ""
	}
	if !strings.Contains(s, "://") {
		s = "https://" + strings.TrimLeft(s, "/")
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", ""
	}
	hostname = strings.ToLower(strings.TrimSpace(u.Hostname()))
	if hostname == "" {
		return "", ""
	}
	scheme := strings.ToLower(u.Scheme)
	hostPort = formatHostPort(hostname, u.Port(), scheme)
	return hostPort, hostname
}
