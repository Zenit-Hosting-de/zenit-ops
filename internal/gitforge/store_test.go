package gitforge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseRemoteURL(t *testing.T) {
	tests := []struct {
		name          string
		raw           string
		wantHost      string
		wantScheme    string
		wantBaseURL   string
		wantProvider  ProviderType
		wantOwner     string
		wantRepo      string
		wantFullPath  string
		wantNoSubstrs []string
	}{
		{
			name:         "github https with .git",
			raw:          "https://github.com/acme-org/zenit-ops.git",
			wantHost:     "github.com",
			wantScheme:   "https",
			wantBaseURL:  "https://github.com",
			wantProvider: ProviderGitHub,
			wantOwner:    "acme-org",
			wantRepo:     "zenit-ops",
			wantFullPath: "acme-org/zenit-ops",
		},
		{
			name:         "github ssh scp-style",
			raw:          "git@github.com:owner/repo.git",
			wantHost:     "github.com",
			wantScheme:   "ssh",
			wantBaseURL:  "https://github.com",
			wantProvider: ProviderGitHub,
			wantOwner:    "owner",
			wantRepo:     "repo",
			wantFullPath: "owner/repo",
		},
		{
			name:         "gitlab nested subgroups scp-style",
			raw:          "git@gitlab.com:org/team/subteam/service.git",
			wantHost:     "gitlab.com",
			wantScheme:   "ssh",
			wantBaseURL:  "https://gitlab.com",
			wantProvider: ProviderGitLab,
			wantOwner:    "org/team/subteam",
			wantRepo:     "service",
			wantFullPath: "org/team/subteam/service",
		},
		{
			name:         "custom host scp-style nested subgroups",
			raw:          "git@git.company.de:group/subgroup/repo.git",
			wantHost:     "git.company.de",
			wantScheme:   "ssh",
			wantBaseURL:  "https://git.company.de",
			wantProvider: "",
			wantOwner:    "group/subgroup",
			wantRepo:     "repo",
			wantFullPath: "group/subgroup/repo",
		},
		{
			name:         "ssh scheme with custom ssh port and nested subgroups",
			raw:          "ssh://git@git.company.de:2222/group/subgroup/repo.git",
			wantHost:     "git.company.de",
			wantScheme:   "ssh",
			wantBaseURL:  "https://git.company.de",
			wantProvider: "",
			wantOwner:    "group/subgroup",
			wantRepo:     "repo",
			wantFullPath: "group/subgroup/repo",
		},
		{
			name:          "https custom host with port and userinfo stripped",
			raw:           "https://user:secretpass@Git.Company.DE:8443/group/subgroup/repo.git",
			wantHost:      "git.company.de:8443",
			wantScheme:    "https",
			wantBaseURL:   "https://git.company.de:8443",
			wantProvider:  "",
			wantOwner:     "group/subgroup",
			wantRepo:      "repo",
			wantFullPath:  "group/subgroup/repo",
			wantNoSubstrs: []string{"user", "secretpass"},
		},
		{
			name:         "http custom host with port without .git",
			raw:          "http://gitlab.internal:8080/platform/core",
			wantHost:     "gitlab.internal:8080",
			wantScheme:   "http",
			wantBaseURL:  "http://gitlab.internal:8080",
			wantProvider: ProviderGitLab,
			wantOwner:    "platform",
			wantRepo:     "core",
			wantFullPath: "platform/core",
		},
		{
			name:         "github enterprise host detection",
			raw:          "https://github.enterprise.local/infra/deploy.git",
			wantHost:     "github.enterprise.local",
			wantScheme:   "https",
			wantBaseURL:  "https://github.enterprise.local",
			wantProvider: ProviderGitHub,
			wantOwner:    "infra",
			wantRepo:     "deploy",
			wantFullPath: "infra/deploy",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseRemoteURL(tc.raw)
			if err != nil {
				t.Fatalf("ParseRemoteURL(%q) unexpected error: %v", tc.raw, err)
			}
			if got.Host != tc.wantHost {
				t.Errorf("Host = %q, want %q", got.Host, tc.wantHost)
			}
			if got.Scheme != tc.wantScheme {
				t.Errorf("Scheme = %q, want %q", got.Scheme, tc.wantScheme)
			}
			if got.BaseURL != tc.wantBaseURL {
				t.Errorf("BaseURL = %q, want %q", got.BaseURL, tc.wantBaseURL)
			}
			if got.ProviderGuess != tc.wantProvider {
				t.Errorf("ProviderGuess = %q, want %q", got.ProviderGuess, tc.wantProvider)
			}
			if got.Owner != tc.wantOwner {
				t.Errorf("Owner = %q, want %q", got.Owner, tc.wantOwner)
			}
			if got.Repo != tc.wantRepo {
				t.Errorf("Repo = %q, want %q", got.Repo, tc.wantRepo)
			}
			if got.FullPath != tc.wantFullPath {
				t.Errorf("FullPath = %q, want %q", got.FullPath, tc.wantFullPath)
			}
			for _, forbidden := range tc.wantNoSubstrs {
				if strings.Contains(got.BaseURL, forbidden) || strings.Contains(got.RawURL, forbidden) || strings.Contains(got.Host, forbidden) {
					t.Errorf("parsed remote leaked sensitive substring %q: %+v", forbidden, got)
				}
			}
		})
	}

	invalid := []string{
		"",
		"   ",
		"not-a-remote-url",
		"/local/repo/path",
		"https://github.com/only-owner",
		"https://github.com/",
		"git@github.com:",
		"https:///owner/repo.git",
	}
	for _, raw := range invalid {
		if _, err := ParseRemoteURL(raw); err == nil {
			t.Errorf("ParseRemoteURL(%q) expected error, got nil", raw)
		}
	}
}

func TestNormalizeBaseURL(t *testing.T) {
	tests := []struct {
		provider ProviderType
		raw      string
		want     string
	}{
		{ProviderGitHub, "", "https://github.com"},
		{ProviderGitLab, "", "https://gitlab.com"},
		{ProviderGitLab, "git.company.de/", "https://git.company.de"},
		{ProviderGitLab, "https://Git.Company.DE:8443///", "https://git.company.de:8443"},
		{ProviderGitLab, "http://git.local:8080/", "http://git.local:8080"},
		{ProviderGitHub, "https://github.com:443/", "https://github.com"},
		{ProviderGitLab, "http://git.local:80/", "http://git.local"},
	}

	for _, tc := range tests {
		got := NormalizeBaseURL(tc.provider, tc.raw)
		if got != tc.want {
			t.Errorf("NormalizeBaseURL(%q, %q) = %q, want %q", tc.provider, tc.raw, got, tc.want)
		}
	}
}

func TestResolveAPIBaseURL(t *testing.T) {
	tests := []struct {
		name string
		inst InstanceConfig
		want string
	}{
		{
			name: "github.com default",
			inst: InstanceConfig{Provider: ProviderGitHub},
			want: "https://api.github.com",
		},
		{
			name: "github.com explicit",
			inst: InstanceConfig{Provider: ProviderGitHub, BaseURL: "https://github.com/"},
			want: "https://api.github.com",
		},
		{
			name: "github enterprise",
			inst: InstanceConfig{Provider: ProviderGitHub, BaseURL: "https://ghe.company.de/"},
			want: "https://ghe.company.de/api/v3",
		},
		{
			name: "gitlab.com default",
			inst: InstanceConfig{Provider: ProviderGitLab},
			want: "https://gitlab.com/api/v4",
		},
		{
			name: "custom self-hosted gitlab with port",
			inst: InstanceConfig{Provider: ProviderGitLab, BaseURL: "git.example.com:8443/"},
			want: "https://git.example.com:8443/api/v4",
		},
		{
			name: "explicit apiBaseUrl trimmed",
			inst: InstanceConfig{Provider: ProviderGitLab, BaseURL: "https://git.company.de", APIBaseURL: "https://api.git.company.de/v4/"},
			want: "https://api.git.company.de/v4",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveAPIBaseURL(tc.inst)
			if got != tc.want {
				t.Errorf("ResolveAPIBaseURL(%+v) = %q, want %q", tc.inst, got, tc.want)
			}
		})
	}
}

func TestMaskToken(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"short", "****"},
		{"12345678", "****"},
		{"123456789", "1234...6789"},
		{"glpat-abcdef1234569a2f", "glpat-...9a2f"},
		{"ghp_1234567890abcdef", "ghp_12...cdef"},
	}

	for _, tc := range tests {
		got := MaskToken(tc.in)
		if got != tc.want {
			t.Errorf("MaskToken(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestStoreCRUDAndTokenPreservation(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	if len(store.List()) != 0 {
		t.Fatalf("expected empty store on initial load, got %d", len(store.List()))
	}

	// Reject unsupported provider.
	if _, err := store.Add(InstanceConfig{Provider: "bitbucket", BaseURL: "https://bitbucket.org"}); err == nil {
		t.Fatal("expected error for unsupported provider, got nil")
	}

	// Add GitHub instance.
	ghAdded, err := store.Add(InstanceConfig{
		Name:             "GitHub Cloud",
		Provider:         ProviderGitHub,
		Token:            "ghp_secretTokenValue9876",
		DefaultNamespace: "acme-org",
		IsDefault:        true,
	})
	if err != nil {
		t.Fatalf("Add GitHub failed: %v", err)
	}
	if !strings.HasPrefix(ghAdded.ID, "forge-") {
		t.Errorf("expected ID prefix 'forge-', got %q", ghAdded.ID)
	}
	if ghAdded.BaseURL != "https://github.com" {
		t.Errorf("BaseURL = %q, want https://github.com", ghAdded.BaseURL)
	}
	if ghAdded.APIBaseURL != "https://api.github.com" {
		t.Errorf("APIBaseURL = %q, want https://api.github.com", ghAdded.APIBaseURL)
	}
	if ghAdded.Token != "" {
		t.Errorf("Add must return masked copy without raw token, got %q", ghAdded.Token)
	}
	if !ghAdded.HasToken || ghAdded.TokenHint != "ghp_se...9876" {
		t.Errorf("unexpected token metadata: hasToken=%v hint=%q", ghAdded.HasToken, ghAdded.TokenHint)
	}

	// Verify 0600 permissions on forges.json.
	info, err := os.Stat(filepath.Join(dir, "forges.json"))
	if err != nil {
		t.Fatalf("stat forges.json: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("forges.json permissions = %o, want 600", perm)
	}

	// Verify GetRaw.
	raw, ok := store.GetRaw(ghAdded.ID)
	if !ok || raw.Token != "ghp_secretTokenValue9876" {
		t.Fatalf("GetRaw returned unexpected value: ok=%v inst=%+v", ok, raw)
	}

	// Add two GitLab instances and verify only one IsDefault per provider.
	gl1, err := store.Add(InstanceConfig{
		Name:      "GitLab Primary",
		Provider:  ProviderGitLab,
		BaseURL:   "git.example.com/",
		Token:     "glpat-firstToken1111",
		IsDefault: true,
	})
	if err != nil {
		t.Fatalf("Add GitLab 1 failed: %v", err)
	}
	if gl1.BaseURL != "https://git.example.com" || gl1.APIBaseURL != "https://git.example.com/api/v4" {
		t.Errorf("unexpected normalized URLs for gl1: base=%q api=%q", gl1.BaseURL, gl1.APIBaseURL)
	}

	gl2, err := store.Add(InstanceConfig{
		Name:      "GitLab Cloud",
		Provider:  ProviderGitLab,
		Token:     "glpat-secondToken2222",
		IsDefault: true,
	})
	if err != nil {
		t.Fatalf("Add GitLab 2 failed: %v", err)
	}

	gl1Reload, _ := store.GetRaw(gl1.ID)
	if gl1Reload.IsDefault {
		t.Errorf("expected gl1.IsDefault to be cleared when gl2 became default")
	}
	ghReload, _ := store.GetRaw(ghAdded.ID)
	if !ghReload.IsDefault {
		t.Errorf("expected GitHub default to remain unaffected by GitLab default change")
	}

	// Update with empty token must preserve existing token.
	updated, err := store.Update(gl1.ID, InstanceConfig{
		Name:               "Zenit GitLab",
		BaseURL:            "https://git.example.com:8443/",
		DefaultNamespace:   "zenit-ops",
		InsecureSkipVerify: true,
		IsDefault:          true,
		Token:              "",
	})
	if err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if updated.Name != "Zenit GitLab" || updated.BaseURL != "https://git.example.com:8443" || updated.APIBaseURL != "https://git.example.com:8443/api/v4" {
		t.Errorf("unexpected updated fields: %+v", updated)
	}
	if !updated.HasToken || updated.Token != "" || !updated.InsecureSkipVerify || updated.DefaultNamespace != "zenit-ops" {
		t.Errorf("unexpected updated metadata: %+v", updated)
	}
	rawGL1, _ := store.GetRaw(gl1.ID)
	if rawGL1.Token != "glpat-firstToken1111" {
		t.Errorf("expected token to be preserved on empty patch.Token, got %q", rawGL1.Token)
	}

	// SetUsername caches username without disturbing token.
	store.SetUsername(gl1.ID, "alice")
	rawGL1, _ = store.GetRaw(gl1.ID)
	if rawGL1.Username != "alice" || rawGL1.Token != "glpat-firstToken1111" {
		t.Errorf("SetUsername unexpected state: %+v", rawGL1)
	}

	// Update with __CLEAR__ removes token.
	cleared, err := store.Update(gl1.ID, InstanceConfig{
		Name:  "Zenit GitLab",
		Token: "__CLEAR__",
	})
	if err != nil {
		t.Fatalf("Update clear token failed: %v", err)
	}
	if cleared.HasToken || cleared.TokenHint != "" {
		t.Errorf("expected token cleared, got hasToken=%v hint=%q", cleared.HasToken, cleared.TokenHint)
	}
	rawGL1, _ = store.GetRaw(gl1.ID)
	if rawGL1.Token != "" {
		t.Errorf("expected empty raw token after __CLEAR__, got %q", rawGL1.Token)
	}

	// Delete instance.
	if err := store.Delete(gl2.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if err := store.Delete("forge-nonexistent"); err == nil {
		t.Error("expected error deleting non-existent id")
	}
}

func TestStoreFindByHost(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	_, err = store.Add(InstanceConfig{
		Name:     "Company GitLab",
		Provider: ProviderGitLab,
		BaseURL:  "https://git.company.de:8443",
		Token:    "glpat-companyToken8443",
	})
	if err != nil {
		t.Fatalf("Add failed: %v", err)
	}

	_, err = store.Add(InstanceConfig{
		Name:     "GitHub",
		Provider: ProviderGitHub,
		BaseURL:  "https://github.com",
		Token:    "ghp_publicGitHubToken1",
	})
	if err != nil {
		t.Fatalf("Add failed: %v", err)
	}

	// Case-insensitive exact host+port match.
	found, ok := store.FindByHost("GIT.COMPANY.DE:8443")
	if !ok || found.Token != "glpat-companyToken8443" {
		t.Fatalf("FindByHost exact host:port failed: ok=%v inst=%+v", ok, found)
	}

	// Hostname match without port (e.g. from SSH remote URL).
	found, ok = store.FindByHost("git.company.de")
	if !ok || found.Token != "glpat-companyToken8443" {
		t.Fatalf("FindByHost without port failed: ok=%v inst=%+v", ok, found)
	}

	// Hostname match with different transport port (e.g. SSH :2222).
	found, ok = store.FindByHost("git.company.de:2222")
	if !ok || found.Token != "glpat-companyToken8443" {
		t.Fatalf("FindByHost with different port failed: ok=%v inst=%+v", ok, found)
	}

	// GitHub match.
	found, ok = store.FindByHost("GitHub.COM")
	if !ok || found.Provider != ProviderGitHub || found.Token != "ghp_publicGitHubToken1" {
		t.Fatalf("FindByHost github.com failed: ok=%v inst=%+v", ok, found)
	}

	// Unknown host.
	if _, ok := store.FindByHost("unknown.example.org"); ok {
		t.Error("expected FindByHost to return false for unknown host")
	}
}

func TestStorePersistenceAcrossReload(t *testing.T) {
	dir := t.TempDir()
	store1, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore(1) failed: %v", err)
	}

	added, err := store1.Add(InstanceConfig{
		Name:               "Self-Hosted GitLab",
		Provider:           ProviderGitLab,
		BaseURL:            "https://git.example.com:8443",
		Token:              "glpat-persistedSecret9999",
		DefaultNamespace:   "zenit/infra",
		InsecureSkipVerify: true,
		IsDefault:          true,
	})
	if err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	store1.SetUsername(added.ID, "devops-bot")

	// Reload in a fresh Store instance.
	store2, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore(2) failed: %v", err)
	}

	list := store2.List()
	if len(list) != 1 {
		t.Fatalf("reloaded List length = %d, want 1", len(list))
	}
	if list[0].Token != "" || !list[0].HasToken || list[0].TokenHint != "glpat-...9999" {
		t.Errorf("reloaded masked item invalid: %+v", list[0])
	}

	got, ok := store2.GetRaw(added.ID)
	if !ok {
		t.Fatalf("reloaded GetRaw(%s) not found", added.ID)
	}
	if got.ID != added.ID ||
		got.Name != "Self-Hosted GitLab" ||
		got.Provider != ProviderGitLab ||
		got.BaseURL != "https://git.example.com:8443" ||
		got.APIBaseURL != "https://git.example.com:8443/api/v4" ||
		got.Token != "glpat-persistedSecret9999" ||
		got.Username != "devops-bot" ||
		got.DefaultNamespace != "zenit/infra" ||
		!got.InsecureSkipVerify ||
		!got.IsDefault {
		t.Errorf("reloaded raw instance mismatch: %+v", got)
	}
}

func TestStoreAPIBaseURLHostPinning(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	if _, err := store.Add(InstanceConfig{Provider: ProviderGitHub, APIBaseURL: "https://evil.tld"}); err == nil {
		t.Fatal("Add with foreign apiBaseUrl host must fail")
	}
	gh, err := store.Add(InstanceConfig{Provider: ProviderGitHub, APIBaseURL: "https://api.github.com", Token: "ghp_tok"})
	if err != nil {
		t.Fatalf("Add github.com with api.github.com failed: %v", err)
	}
	if _, err := store.Update(gh.ID, InstanceConfig{APIBaseURL: "https://evil.tld"}); err == nil {
		t.Fatal("Update with foreign apiBaseUrl host must fail")
	}
	if raw, _ := store.GetRaw(gh.ID); raw.Token != "ghp_tok" || raw.APIBaseURL != "https://api.github.com" {
		t.Fatalf("rejected update changed state: %+v", raw)
	}
	if _, err := store.Update(gh.ID, InstanceConfig{BaseURL: "https://ghe.example.com"}); err != nil {
		t.Fatalf("Update base host failed: %v", err)
	}
	if raw, _ := store.GetRaw(gh.ID); raw.Token != "" || raw.APIBaseURL != "https://ghe.example.com/api/v3" {
		t.Fatalf("token must be dropped on base host change: %+v", raw)
	}
}

func TestAPISubdomainForGHEDataResidency(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	if _, err := store.Add(InstanceConfig{Provider: ProviderGitHub, BaseURL: "https://octo.ghe.com", APIBaseURL: "https://api.octo.ghe.com"}); err != nil {
		t.Fatalf("GHE.com api.<host> must be accepted: %v", err)
	}
	if _, err := store.Add(InstanceConfig{Provider: ProviderGitHub, BaseURL: "https://octo.ghe.com", APIBaseURL: "https://api.octo.ghe.com.evil.tld"}); err == nil {
		t.Fatal("api host outside the base host must be rejected")
	}

	ghCLITokenCacheMu.Lock()
	origFetcher := ghCLITokenFetcher
	ghCLITokenCache = make(map[string]ghCLITokenCacheEntry)
	ghCLITokenFetcher = func(hostname string) string {
		if hostname == "octo.ghe.com" {
			return "gho_ghecom"
		}
		return ""
	}
	ghCLITokenCacheMu.Unlock()
	t.Cleanup(func() {
		ghCLITokenCacheMu.Lock()
		ghCLITokenFetcher = origFetcher
		ghCLITokenCache = make(map[string]ghCLITokenCacheEntry)
		ghCLITokenCacheMu.Unlock()
	})
	c := NewGitHubClient(InstanceConfig{BaseURL: "https://octo.ghe.com", APIBaseURL: "https://api.octo.ghe.com"})
	if c.token != "gho_ghecom" || c.authSource != "gh-cli" {
		t.Fatalf("gh CLI token for octo.ghe.com not used: source=%q", c.authSource)
	}
}
