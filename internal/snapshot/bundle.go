package snapshot

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/apistudio"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
)

const redactedPlaceholder = "[REDACTED]"

var (
	rePEMBlock    = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	rePEMUnclosed = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*`)
	reGitHubToken = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9_-]{4,}|github_pat_[A-Za-z0-9_-]{8,})\b`)
	reSecretKey   = regexp.MustCompile(`\bsk-(?:proj-|ant-|live-|test-)?[A-Za-z0-9_-]{6,}\b`)
	reAWSAccess   = regexp.MustCompile(`\bAKIA[0-9A-Z]{8,}\b`)
)

// ExportWorkspace builds a 100% secret-free portable JSON snapshot of a Zenit Ops workspace setup
// suitable for team sharing, onboarding, or reproducible backup.
func ExportWorkspace(
	ws config.Workspace,
	sourceVersion string,
	memStore *memory.Store,
	devMgr *devstack.Manager,
	apiStore *apistudio.Store,
) WorkspaceBundle {
	layers := make([]PortableLayer, 0, len(ws.Layers))
	for _, layer := range ws.Layers {
		layers = append(layers, PortableLayer{
			ID:           layer.ID,
			Name:         layer.Name,
			Role:         layer.Role,
			RelativePath: portableRelativePath(ws.Path, layer.Path),
			Provider:     layer.Provider,
			Model:        layer.Model,
			Effort:       layer.Effort,
		})
	}

	pinnedMemory := make([]memory.Entry, 0)
	if memStore != nil && strings.TrimSpace(ws.ID) != "" {
		for _, entry := range memStore.List(ws.ID, "") {
			if !entry.Pinned {
				continue
			}
			pinnedMemory = append(pinnedMemory, sanitizeMemoryEntry(entry))
		}
	}

	customServices := make([]devstack.CreateServiceRequest, 0)
	if devMgr != nil {
		snap := devMgr.Snapshot(ws)
		for _, rt := range snap.Services {
			if rt.Spec.AutoDiscovered {
				continue
			}
			customServices = append(customServices, devstack.CreateServiceRequest{
				ID:         rt.Spec.ID,
				Name:       rt.Spec.Name,
				Category:   rt.Spec.Category,
				Command:    redactSecrets(rt.Spec.Command),
				WorkingDir: portableRelativePath(ws.Path, rt.Spec.WorkingDir),
				Port:       rt.Spec.Port,
				HealthURL:  rt.Spec.HealthURL,
				Env:        nil, // Strip all environment variables to guarantee zero secret leakage.
			})
		}
	}

	savedRequests := make([]apistudio.SavedRequest, 0)
	if apiStore != nil && strings.TrimSpace(ws.ID) != "" {
		for _, req := range apiStore.ListSaved(ws.ID) {
			savedRequests = append(savedRequests, sanitizeSavedRequest(req))
		}
	}

	redactedNotes := []string{
		"SSH-Keys, SSH-Zugangsdaten und Server-Passphrases wurden vollständig ausgeschlossen.",
		"LAN-Access-Tokens (.access_token) sowie sensible API-Auth-Header (Authorization, Cookie, X-API-Key, Tokens) wurden auf [REDACTED] geschwärzt.",
		"Lokale .env-Dateien und Umgebungsvariablen-Werte werden niemals in Team-Blueprints exportiert.",
		"DevStack Service-Env-Secrets wurden vollständig entfernt (env: null).",
		"Maschinenabhängige absolute Pfade wurden in portable relative Pfade konvertiert.",
		"Geschützte Claude-Konfigurationen (.claude/ und CLAUDE.md) werden strikt ausgeschlossen und niemals verändert.",
		"Erkannte Secret-Muster in gepinnten Memory-Einträgen (ghp_, sk-, AKIA, Private Keys) wurden automatisch auf [REDACTED] geschwärzt.",
	}

	return WorkspaceBundle{
		SchemaVersion:  BundleSchemaVersion,
		ExportedAt:     time.Now().UTC(),
		SourceVersion:  strings.TrimSpace(sourceVersion),
		WorkspaceName:  ws.Name,
		Group:          ws.Group,
		Description:    ws.Description,
		DefaultProv:    ws.DefaultProvider,
		Policy:         sanitizePolicy(ws.Policy),
		Layers:         layers,
		PinnedMemory:   pinnedMemory,
		CustomServices: customServices,
		SavedRequests:  savedRequests,
		RedactedNotes:  redactedNotes,
	}
}

// ImportWorkspace validates and merges selected parts of a WorkspaceBundle into an existing workspace.
// When req.DryRun is true, exact counts and warnings are computed without persisting any changes.
func ImportWorkspace(
	ws config.Workspace,
	req ImportRequest,
	cfgStore *config.Store,
	memStore *memory.Store,
	devMgr *devstack.Manager,
	apiStore *apistudio.Store,
) (ImportResult, error) {
	res := ImportResult{
		DryRun:   req.DryRun,
		Warnings: []string{},
	}

	schema := strings.TrimSpace(req.Bundle.SchemaVersion)
	if schema == "" {
		return res, errors.New("ungültiges Team-Blueprint: schemaVersion fehlt")
	}
	if schema != BundleSchemaVersion {
		return res, fmt.Errorf("nicht unterstützte Blueprint-Schema-Version %q (erwartet %q)", schema, BundleSchemaVersion)
	}
	if strings.TrimSpace(ws.ID) == "" {
		return res, errors.New("Workspace-ID darf nicht leer sein")
	}

	// 1. Policy import
	if req.ImportPolicy {
		if cfgStore == nil {
			res.Warnings = append(res.Warnings, "Policy konnte nicht importiert werden: Config-Store nicht verfügbar.")
		} else {
			if !req.DryRun {
				if _, err := cfgStore.SetPolicy(ws.ID, req.Bundle.Policy); err != nil {
					return res, fmt.Errorf("Policy importieren: %w", err)
				}
			}
			res.PolicyUpdated = true
		}
	}

	// 2. Pinned memory import (deduplicated by normalized lowercase title)
	if req.ImportMemory && memStore != nil {
		existing := memStore.List(ws.ID, "")
		seenTitles := make(map[string]struct{}, len(existing)+len(req.Bundle.PinnedMemory))
		for _, item := range existing {
			if norm := normalizeTitle(item.Title); norm != "" {
				seenTitles[norm] = struct{}{}
			}
		}

		for _, rawEntry := range req.Bundle.PinnedMemory {
			cleanTitle := strings.TrimSpace(redactSecrets(rawEntry.Title))
			cleanContent := strings.TrimSpace(redactSecrets(rawEntry.Content))
			normTitle := normalizeTitle(cleanTitle)
			if normTitle == "" || cleanContent == "" {
				res.MemorySkipped++
				res.Warnings = append(res.Warnings, "Leerer oder unvollständiger Memory-Eintrag wurde übersprungen.")
				continue
			}
			if _, exists := seenTitles[normTitle]; exists {
				res.MemorySkipped++
				continue
			}

			seenTitles[normTitle] = struct{}{}
			if req.DryRun {
				res.MemoryImported++
				continue
			}

			entryType := rawEntry.Type
			if !memory.ValidEntryType(entryType) {
				entryType = memory.TypeConvention
			}
			source := strings.TrimSpace(rawEntry.Source)
			if source == "" {
				source = "blueprint-import"
			}

			toCreate := memory.Entry{
				WorkspaceID: ws.ID,
				Type:        entryType,
				Title:       cleanTitle,
				Content:     cleanContent,
				Tags:        redactStringSlice(rawEntry.Tags),
				Pinned:      rawEntry.Pinned,
				Source:      source,
			}
			if _, err := memStore.Create(ws.ID, toCreate); err != nil {
				res.MemorySkipped++
				res.Warnings = append(res.Warnings, fmt.Sprintf("Memory-Eintrag %q konnte nicht importiert werden: %v", cleanTitle, err))
				continue
			}
			res.MemoryImported++
		}
	}

	// 3. Custom DevStack services import (strict workingDir containment, env stripped)
	if req.ImportServices && devMgr != nil {
		for _, svc := range req.Bundle.CustomServices {
			name := strings.TrimSpace(svc.Name)
			command := strings.TrimSpace(svc.Command)
			if name == "" || command == "" {
				res.Warnings = append(res.Warnings, "Custom-Service ohne Name oder Befehl wurde übersprungen.")
				continue
			}
			if svc.Port < 0 || svc.Port > 65535 {
				res.Warnings = append(res.Warnings, fmt.Sprintf("Service %q übersprungen: ungültiger Port %d.", name, svc.Port))
				continue
			}

			resolvedDir, err := resolveSafeWorkingDir(ws.Path, svc.WorkingDir)
			if err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("Service %q blockiert: %v", name, err))
				continue
			}

			if len(svc.Env) > 0 {
				res.Warnings = append(res.Warnings, fmt.Sprintf("Service %q: mitgelieferte Env-Variablen wurden aus Sicherheitsgründen ignoriert.", name))
			}

			if req.DryRun {
				res.ServicesAdded++
				continue
			}

			safeSvc := devstack.CreateServiceRequest{
				ID:         strings.TrimSpace(svc.ID),
				Name:       name,
				Category:   strings.TrimSpace(svc.Category),
				Command:    redactSecrets(command),
				WorkingDir: resolvedDir,
				Port:       svc.Port,
				HealthURL:  strings.TrimSpace(svc.HealthURL),
				Env:        nil, // Always ignore imported Env maps for safety.
			}
			if _, err := devMgr.SaveCustomService(ws, safeSvc); err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("Service %q konnte nicht gespeichert werden: %v", name, err))
				continue
			}
			res.ServicesAdded++
		}
	}

	// 4. Saved API Studio requests import (redacting sensitive headers)
	if req.ImportAPIRequests && apiStore != nil {
		for _, rawReq := range req.Bundle.SavedRequests {
			safeReq := sanitizeSavedRequest(rawReq)
			safeReq.URL = strings.TrimSpace(safeReq.URL)
			if safeReq.URL == "" {
				res.Warnings = append(res.Warnings, "API-Request ohne URL wurde übersprungen.")
				continue
			}
			method := strings.ToUpper(strings.TrimSpace(safeReq.Method))
			if method == "" {
				method = "GET"
			}
			if !isValidHTTPMethod(method) {
				res.Warnings = append(res.Warnings, fmt.Sprintf("API-Request %q übersprungen: ungültige HTTP-Methode %q.", safeReq.Name, method))
				continue
			}
			safeReq.Method = method

			if req.DryRun {
				res.RequestsAdded++
				continue
			}

			if _, err := apiStore.SaveRequest(ws.ID, safeReq); err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("API-Request %q konnte nicht gespeichert werden: %v", safeReq.Name, err))
				continue
			}
			res.RequestsAdded++
		}
	}

	res.Message = formatImportMessage(res)
	return res, nil
}

func formatImportMessage(res ImportResult) string {
	parts := make([]string, 0, 4)
	if res.PolicyUpdated {
		if res.DryRun {
			parts = append(parts, "Policy wird aktualisiert")
		} else {
			parts = append(parts, "Policy aktualisiert")
		}
	}
	if res.MemoryImported > 0 || res.MemorySkipped > 0 {
		if res.DryRun {
			parts = append(parts, fmt.Sprintf("%d Memory-Einträge neu (%d übersprungen)", res.MemoryImported, res.MemorySkipped))
		} else {
			parts = append(parts, fmt.Sprintf("%d Memory-Einträge importiert (%d übersprungen)", res.MemoryImported, res.MemorySkipped))
		}
	}
	if res.ServicesAdded > 0 {
		if res.DryRun {
			parts = append(parts, fmt.Sprintf("%d Custom-Services", res.ServicesAdded))
		} else {
			parts = append(parts, fmt.Sprintf("%d Custom-Services gespeichert", res.ServicesAdded))
		}
	}
	if res.RequestsAdded > 0 {
		if res.DryRun {
			parts = append(parts, fmt.Sprintf("%d API-Requests", res.RequestsAdded))
		} else {
			parts = append(parts, fmt.Sprintf("%d API-Requests gespeichert", res.RequestsAdded))
		}
	}

	var msg string
	if res.DryRun {
		if len(parts) == 0 {
			msg = "Trockenlauf (Vorschau): Keine Änderungen anzuwenden."
		} else {
			msg = "Trockenlauf (Vorschau): " + strings.Join(parts, ", ") + "."
		}
	} else {
		if len(parts) == 0 {
			msg = "Team-Blueprint verarbeitet: Keine neuen Änderungen übernommen."
		} else {
			msg = "Team-Blueprint importiert: " + strings.Join(parts, ", ") + "."
		}
	}
	if len(res.Warnings) > 0 {
		msg += fmt.Sprintf(" (%d Hinweis(e))", len(res.Warnings))
	}
	return msg
}

func portableRelativePath(rootPath, targetPath string) string {
	target := strings.TrimSpace(targetPath)
	if target == "" {
		return "."
	}
	cleanTarget := filepath.Clean(target)

	root := strings.TrimSpace(rootPath)
	if root != "" {
		cleanRoot := filepath.Clean(root)
		resolvedTarget := cleanTarget
		if !filepath.IsAbs(resolvedTarget) {
			resolvedTarget = filepath.Join(cleanRoot, resolvedTarget)
		}
		if rel, err := filepath.Rel(cleanRoot, resolvedTarget); err == nil {
			rel = filepath.Clean(rel)
			if rel == "." {
				return "."
			}
			if !filepath.IsAbs(rel) && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return filepath.ToSlash(rel)
			}
		}
	} else if !filepath.IsAbs(cleanTarget) {
		if cleanTarget == "." {
			return "."
		}
		if cleanTarget != ".." && !strings.HasPrefix(cleanTarget, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(cleanTarget)
		}
	}

	base := filepath.Base(cleanTarget)
	if base == "" || base == "." || base == ".." || base == string(filepath.Separator) || base == "/" {
		return "."
	}
	return base
}

func resolveSafeWorkingDir(wsPath, workingDir string) (string, error) {
	root := strings.TrimSpace(wsPath)
	if root == "" {
		return "", errors.New("Workspace-Pfad fehlt")
	}
	absRoot, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return "", fmt.Errorf("ungültiger Workspace-Pfad: %w", err)
	}
	if config.IsProtectedClaudePath(absRoot) {
		return "", config.ErrProtectedPath
	}

	raw := strings.TrimSpace(workingDir)
	if raw == "" || raw == "." {
		return absRoot, nil
	}

	normalizedSlash := strings.ReplaceAll(raw, "\\", "/")
	if config.IsProtectedClaudePath(normalizedSlash) {
		return "", config.ErrProtectedPath
	}

	if filepath.IsAbs(raw) || strings.HasPrefix(normalizedSlash, "/") || hasWindowsDrivePrefix(normalizedSlash) {
		return "", fmt.Errorf("absoluter Pfad %q ist nicht erlaubt (nur relative Pfade innerhalb des Workspaces)", raw)
	}

	for _, seg := range strings.Split(normalizedSlash, "/") {
		if seg == ".." {
			return "", fmt.Errorf("Pfad-Traversal %q außerhalb des Workspaces blockiert", raw)
		}
	}

	candidate := filepath.Join(absRoot, filepath.FromSlash(normalizedSlash))
	absCandidate, err := filepath.Abs(candidate)
	if err != nil {
		return "", fmt.Errorf("ungültiges Arbeitsverzeichnis %q: %w", raw, err)
	}

	rel, err := filepath.Rel(absRoot, absCandidate)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("Pfad-Traversal %q außerhalb des Workspaces blockiert", raw)
	}

	if config.IsProtectedClaudePath(rel) || config.IsProtectedClaudePath(absCandidate) {
		return "", config.ErrProtectedPath
	}

	if evalRoot, errRoot := filepath.EvalSymlinks(absRoot); errRoot == nil {
		if evalCand, errCand := filepath.EvalSymlinks(absCandidate); errCand == nil {
			evalRel, errRel := filepath.Rel(evalRoot, evalCand)
			if errRel != nil || evalRel == ".." || strings.HasPrefix(evalRel, ".."+string(filepath.Separator)) || filepath.IsAbs(evalRel) {
				return "", fmt.Errorf("Symlink-Traversal %q außerhalb des Workspaces blockiert", raw)
			}
			if config.IsProtectedClaudePath(evalRel) || config.IsProtectedClaudePath(evalCand) {
				return "", config.ErrProtectedPath
			}
		}
	}

	return absCandidate, nil
}

func hasWindowsDrivePrefix(p string) bool {
	if len(p) < 2 {
		return false
	}
	c := p[0]
	return ((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) && p[1] == ':'
}

func sanitizePolicy(p *config.PolicyConfig) config.PolicyConfig {
	var norm config.PolicyConfig
	if p == nil {
		norm = config.DefaultPolicy()
	} else {
		norm = config.NormalizePolicy(*p)
	}

	protected := make([]string, len(norm.ProtectedPaths))
	copy(protected, norm.ProtectedPaths)
	norm.ProtectedPaths = protected

	blocked := make([]string, len(norm.BlockedCommands))
	copy(blocked, norm.BlockedCommands)
	norm.BlockedCommands = blocked

	rules := make([]config.RuleItem, len(norm.CustomRules))
	for i, rule := range norm.CustomRules {
		rule.Title = redactSecrets(rule.Title)
		rule.Instruction = redactSecrets(rule.Instruction)
		rules[i] = rule
	}
	norm.CustomRules = rules

	return norm
}

func sanitizeMemoryEntry(entry memory.Entry) memory.Entry {
	cp := entry
	cp.WorkspaceID = ""
	cp.Title = redactSecrets(entry.Title)
	cp.Content = redactSecrets(entry.Content)
	cp.Source = redactSecrets(entry.Source)
	cp.Tags = redactStringSlice(entry.Tags)
	return cp
}

func sanitizeSavedRequest(req apistudio.SavedRequest) apistudio.SavedRequest {
	cp := req
	cp.Name = redactSecrets(req.Name)
	cp.Group = redactSecrets(req.Group)
	cp.URL = redactSecrets(req.URL)
	cp.Body = redactSecrets(req.Body)

	if len(req.Headers) > 0 {
		headers := make(map[string]string, len(req.Headers))
		for k, v := range req.Headers {
			if isSensitiveHeader(k) {
				headers[k] = redactedPlaceholder
			} else {
				headers[k] = redactSecrets(v)
			}
		}
		cp.Headers = headers
	} else {
		cp.Headers = nil
	}

	if len(req.Assertions) > 0 {
		assertions := make([]apistudio.AssertionSpec, len(req.Assertions))
		copy(assertions, req.Assertions)
		cp.Assertions = assertions
	} else {
		cp.Assertions = nil
	}

	return cp
}

func redactSecrets(input string) string {
	if input == "" {
		return ""
	}
	out := rePEMBlock.ReplaceAllString(input, redactedPlaceholder)
	out = rePEMUnclosed.ReplaceAllString(out, redactedPlaceholder)
	out = reGitHubToken.ReplaceAllString(out, redactedPlaceholder)
	out = reSecretKey.ReplaceAllString(out, redactedPlaceholder)
	out = reAWSAccess.ReplaceAllString(out, redactedPlaceholder)
	return out
}

func redactStringSlice(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = redactSecrets(s)
	}
	return out
}

func isSensitiveHeader(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return false
	}
	switch lower {
	case "authorization", "proxy-authorization", "cookie", "set-cookie", "x-api-key", "api-key", "x-zenit-token", "x-auth-token":
		return true
	}
	if strings.Contains(lower, "token") ||
		strings.Contains(lower, "secret") ||
		strings.Contains(lower, "api-key") ||
		strings.Contains(lower, "apikey") ||
		strings.Contains(lower, "password") ||
		strings.Contains(lower, "private-key") ||
		strings.Contains(lower, "authorization") {
		return true
	}
	return false
}

func normalizeTitle(title string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(title))), " ")
}

func isValidHTTPMethod(m string) bool {
	switch m {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return true
	default:
		return false
	}
}
