package gitforge

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

// resolveEffectiveAuthToken resolves the effective authentication token for a forge instance:
//  1. Explicit PAT configured on inst.Token ("pat")
//  2. GitHub: GH_TOKEN / GITHUB_TOKEN (github.com only) or `gh auth token` CLI (non-loopback)
//  3. GitLab: GITLAB_TOKEN / GL_TOKEN (gitlab.com or empty base URL only)
//  4. Otherwise ("", "anonymous")
func resolveEffectiveAuthToken(inst InstanceConfig) (token string, authSource string) {
	if tok := strings.TrimSpace(inst.Token); tok != "" {
		return tok, "pat"
	}

	provider := ProviderType(strings.ToLower(strings.TrimSpace(string(inst.Provider))))
	switch provider {
	case ProviderGitHub:
		host := githubExtractHost(inst)
		return githubResolveToken(inst, host)
	case ProviderGitLab:
		if isGitLabComOrEmpty(inst.BaseURL) {
			if tok := strings.TrimSpace(os.Getenv("GITLAB_TOKEN")); tok != "" {
				return tok, "env"
			}
			if tok := strings.TrimSpace(os.Getenv("GL_TOKEN")); tok != "" {
				return tok, "env"
			}
		}
		return "", "anonymous"
	default:
		return "", "anonymous"
	}
}

// resolveEffectiveInstance enriches a matched configured instance with env/CLI fallback tokens
// when its stored Token is empty, or synthesizes an implicit github.com / gitlab.com instance
// when a fallback token is available in the environment or `gh` CLI.
func resolveEffectiveInstance(inst InstanceConfig, hasInst bool, parsed ParsedRemote, hasParsed bool) (InstanceConfig, bool) {
	if hasInst {
		if strings.TrimSpace(inst.Token) == "" {
			if tok, _ := resolveEffectiveAuthToken(inst); tok != "" {
				inst.Token = tok
				inst.HasToken = true
			}
		}
		return inst, true
	}

	if hasParsed && (parsed.ProviderGuess == ProviderGitHub || parsed.ProviderGuess == ProviderGitLab) {
		implicit := buildImplicitInstance(parsed.ProviderGuess, parsed.BaseURL)
		if tok, _ := resolveEffectiveAuthToken(implicit); tok != "" {
			implicit.Token = tok
			implicit.HasToken = true
			return implicit, true
		}
	}

	return InstanceConfig{}, false
}

// buildGitHTTPAuthConfig builds environment-injected git config entries (GIT_CONFIG_COUNT/KEY/VALUE)
// for HTTP(S) authentication and optional self-signed TLS verification bypass.
//
// Security properties:
//   - Credentials are NEVER passed on the command line (-c ...), eliminating /proc/<pid>/cmdline exposure.
//   - Both http.<origin>.extraHeader and http.<origin>.sslVerify are strictly scoped to the target origin
//     (<scheme>://<host>/) so Git never forwards PATs on cross-host redirects or third-party submodules.
//   - Cross-host target URLs that do not match inst.BaseURL are rejected with an error.
func buildGitHTTPAuthConfig(inst InstanceConfig, targetURL string) ([]gitops.GitConfigKV, error) {
	if !isHTTPURL(targetURL) {
		return nil, nil
	}

	tok := strings.TrimSpace(inst.Token)
	if tok == "" && !inst.InsecureSkipVerify {
		return nil, nil
	}

	if err := verifyInstanceHostMatch(inst, targetURL); err != nil {
		return nil, err
	}

	origin, err := extractHTTPOrigin(targetURL)
	if err != nil {
		return nil, err
	}
	originPrefix := origin + "/"

	var cfg []gitops.GitConfigKV
	if tok != "" {
		user := "oauth2"
		if strings.EqualFold(strings.TrimSpace(string(inst.Provider)), string(ProviderGitHub)) {
			user = "x-access-token"
		}
		encoded := base64.StdEncoding.EncodeToString([]byte(user + ":" + tok))
		cfg = append(cfg,
			gitops.GitConfigKV{Key: "credential.helper", Value: ""},
			gitops.GitConfigKV{Key: "http." + originPrefix + ".extraHeader", Value: "Authorization: Basic " + encoded},
		)
	}
	if inst.InsecureSkipVerify {
		cfg = append(cfg, gitops.GitConfigKV{Key: "http." + originPrefix + ".sslVerify", Value: "false"})
	}
	return cfg, nil
}

// verifyInstanceHostMatch verifies that a network targetURL (HTTP(S), SSH, git://, or SCP)
// matches the configured forge instance's BaseURL host, preventing cross-host PAT exfiltration.
// Local filesystem bare paths are permitted because no network credentials are ever sent to them.
func verifyInstanceHostMatch(inst InstanceConfig, targetURL string) error {
	rawTarget := strings.TrimSpace(targetURL)
	if rawTarget == "" {
		return errors.New("Ziel-URL darf nicht leer sein")
	}

	instBase := NormalizeBaseURL(inst.Provider, inst.BaseURL)
	if instBase == "" {
		return errors.New("Cross-Host-Schutz: Forge-Instanz hat keine gültige BaseURL")
	}
	instScheme, instHostPort, instHostname, err := parseHTTPOriginParts(instBase)
	if err != nil {
		return fmt.Errorf("Cross-Host-Schutz: ungültige Instanz-BaseURL %q: %w", instBase, err)
	}

	if isHTTPURL(rawTarget) {
		targetScheme, targetHostPort, _, err := parseHTTPOriginParts(rawTarget)
		if err != nil {
			return fmt.Errorf("Cross-Host-Schutz: ungültige Ziel-URL %q: %w", gitops.SanitizeURL(rawTarget), err)
		}
		if targetScheme != instScheme || targetHostPort != instHostPort {
			return fmt.Errorf(
				"Cross-Host-Schutz: Ziel-URL (%s://%s) stimmt nicht mit der konfigurierten Instanz (%s://%s) überein — Zugangsdaten werden nicht gesendet",
				targetScheme, targetHostPort, instScheme, instHostPort,
			)
		}
		return nil
	}

	if isSSHOrGitURL(rawTarget) {
		parsed, parseErr := ParseRemoteURL(rawTarget)
		if parseErr != nil {
			return fmt.Errorf("Cross-Host-Schutz: Ziel-URL konnte nicht geprüft werden: %w", parseErr)
		}
		_, targetHostname := normalizeHostKey(parsed.Host)
		if targetHostname == "" {
			targetHostname = strings.ToLower(strings.TrimSpace(parsed.Host))
		}
		if targetHostname != instHostname {
			return fmt.Errorf(
				"Cross-Host-Schutz: Ziel-Host (%s) stimmt nicht mit der konfigurierten Instanz (%s) überein — Zugangsdaten werden nicht gesendet",
				targetHostname, instHostname,
			)
		}
		return nil
	}

	// Non-network local filesystem path: no HTTP/SSH credentials are ever sent.
	return nil
}

func extractHTTPOrigin(rawURL string) (string, error) {
	scheme, hostPort, _, err := parseHTTPOriginParts(rawURL)
	if err != nil {
		return "", err
	}
	return scheme + "://" + hostPort, nil
}

func parseHTTPOriginParts(rawURL string) (scheme, hostPort, hostname string, err error) {
	u, parseErr := url.Parse(strings.TrimSpace(rawURL))
	if parseErr != nil {
		return "", "", "", parseErr
	}
	scheme = strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return "", "", "", fmt.Errorf("unerwartetes Schema %q", u.Scheme)
	}
	hostname = strings.ToLower(strings.TrimSpace(u.Hostname()))
	if hostname == "" {
		return "", "", "", errors.New("Host fehlt in URL")
	}
	hostPort = formatHostPort(hostname, u.Port(), scheme)
	return scheme, hostPort, hostname, nil
}

// buildTransientHTTPSURL derives a transient HTTPS clone/sync URL (<baseURL>/<fullPath>.git)
// for a configured forge instance without modifying .git/config.
func buildTransientHTTPSURL(inst InstanceConfig, fullPath string) string {
	baseURL := strings.TrimRight(strings.TrimSpace(NormalizeBaseURL(inst.Provider, inst.BaseURL)), "/")
	if !isHTTPURL(baseURL) {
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

func isHTTPURL(rawURL string) bool {
	lower := strings.ToLower(strings.TrimSpace(rawURL))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func isSSHURL(rawURL string) bool {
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

func isSSHOrGitURL(rawURL string) bool {
	if isSSHURL(rawURL) {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(rawURL))
	return strings.HasPrefix(lower, "git://")
}
