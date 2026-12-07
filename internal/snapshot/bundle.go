package snapshot

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/apistudio"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
)

const (
	redactedPlaceholder = "[REDACTED]"
	maxBundleItems      = 1000
)

var (
	rePEMBlock          = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	rePEMUnclosed       = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*`)
	reGitHubToken       = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9_-]{4,}|github_pat_[A-Za-z0-9_-]{8,})\b`)
	reGitLabToken       = regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{8,}\b`)
	reSlackToken        = regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{8,}\b`)
	reSecretKey         = regexp.MustCompile(`\b(?:sk|rk)[-_](?:proj-|ant-|live-|test-)?[A-Za-z0-9_-]{6,}\b`)
	reAWSAccess         = regexp.MustCompile(`\bAKIA[0-9A-Z]{8,}\b`)
	reGCPAPIKey         = regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)
	reJWT               = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`)
	reCredentialedDBURL = regexp.MustCompile(`(?i)\b((?:postgres(?:ql)?|mysql|mariadb|mongodb(?:\+srv)?|redis|rediss|amqp|amqps)://)([^/\s:@]+:[^/\s@]+)@`)
	reURLQuerySecret    = regexp.MustCompile(`(?i)([?&](?:api[_-]?key|apikey|x-api-key|token|access[_-]?token|auth[_-]?token|refresh[_-]?token|id[_-]?token|secret|client[_-]?secret|password|passwd|pwd|private[_-]?key|sig|signature)=)([^&#\s"'` + "`" + `<>]+)`)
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
		contractFile := strings.TrimSpace(layer.ContractFile)
		if config.IsProtectedPath(contractFile) {
			contractFile = ""
		}
		var triggers []string
		if len(layer.Triggers) > 0 {
			triggers = make([]string, 0, len(layer.Triggers))
			for _, t := range layer.Triggers {
				if trimmed := strings.TrimSpace(t); trimmed != "" {
					triggers = append(triggers, trimmed)
				}
			}
		}
		layers = append(layers, PortableLayer{
			ID:            layer.ID,
			Name:          layer.Name,
			Role:          layer.Role,
			RelativePath:  portableRelativePath(ws.Path, layer.Path),
			Provider:      layer.Provider,
			Model:         layer.Model,
			Effort:        layer.Effort,
			DefaultBranch: strings.TrimSpace(layer.AutoBranchPrefix),
			PostHook:      redactSecrets(strings.TrimSpace(layer.PostHook)),
			ContractFile:  contractFile,
			Triggers:      triggers,
			UseWorktree:   layer.UseWorktree,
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
				HealthURL:  redactSecrets(rt.Spec.HealthURL),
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
		"Geschützte System- und Secret-Pfade (.git/, .env, .access_token, Private Keys) werden strikt ausgeschlossen und niemals verändert.",
		"Erkannte Secret-Muster (ghp_, glpat-, xox*, sk-/rk-, AKIA, AIza, JWT, DB-Zugangsdaten, URL-Query-Secrets, Private Keys) wurden automatisch auf [REDACTED] geschwärzt.",
	}

	return WorkspaceBundle{
		SchemaVersion:  BundleSchemaVersion,
		ExportedAt:     time.Now().UTC(),
		SourceVersion:  strings.TrimSpace(sourceVersion),
		WorkspaceName:  ws.Name,
		Group:          ws.Group,
		Description:    redactSecrets(ws.Description),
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
	// Each memory/service/request item rewrites its whole store file, so an unbounded list costs quadratic I/O.
	b := req.Bundle
	for _, s := range []struct {
		name string
		n    int
	}{{"layers", len(b.Layers)}, {"pinnedMemory", len(b.PinnedMemory)}, {"customServices", len(b.CustomServices)}, {"savedRequests", len(b.SavedRequests)}} {
		if s.n > maxBundleItems {
			return res, fmt.Errorf("Team-Blueprint zu groß: Abschnitt %q hat %d Einträge, höchstens %d erlaubt", s.name, s.n, maxBundleItems)
		}
	}

	// 1. Policy import
	if req.ImportPolicy {
		if cfgStore == nil {
			res.Warnings = append(res.Warnings, "Policy konnte nicht importiert werden: Config-Store nicht verfügbar.")
		} else {
			res.Warnings = append(res.Warnings, policyActivationWarnings(cfgStore, ws.ID, req.Bundle.Policy)...)
			if !req.DryRun {
				if _, err := cfgStore.SetPolicy(ws.ID, req.Bundle.Policy); err != nil {
					return res, fmt.Errorf("Policy importieren: %w", err)
				}
			}
			res.PolicyUpdated = true
		}
	}

	// 1b. Workspace metadata round-trip (Group, Description, DefaultProv)
	bundleGroup := strings.TrimSpace(req.Bundle.Group)
	bundleDesc := strings.TrimSpace(redactSecrets(req.Bundle.Description))
	bundleDefProv := strings.TrimSpace(req.Bundle.DefaultProv)
	hasMetadata := bundleGroup != "" || bundleDesc != "" || bundleDefProv != ""
	if hasMetadata && (req.ImportMetadata || req.ImportPolicy || req.ImportLayers) {
		if cfgStore == nil {
			if req.ImportMetadata {
				res.Warnings = append(res.Warnings, "Workspace-Metadaten konnten nicht importiert werden: Config-Store nicht verfügbar.")
			}
		} else {
			if !req.DryRun {
				if bundleGroup != "" || bundleDefProv != "" {
					if _, err := cfgStore.UpdateWorkspace(ws.ID, "", bundleGroup, bundleDefProv); err != nil {
						return res, fmt.Errorf("Workspace-Metadaten importieren: %w", err)
					}
				}
				if bundleDesc != "" {
					descCopy := bundleDesc
					if _, err := cfgStore.UpdateWorkspaceMeta(ws.ID, config.ProjectMetaPatch{
						Description: &descCopy,
					}); err != nil {
						return res, fmt.Errorf("Workspace-Beschreibung importieren: %w", err)
					}
				}
			}
			res.MetadataUpdated = true
		}
	}

	// 1c. Multi-repo layer topology import (opt-in via ImportLayers to preserve backward compatibility)
	if req.ImportLayers {
		if cfgStore == nil {
			res.Warnings = append(res.Warnings, "Layer konnten nicht importiert werden: Config-Store nicht verfügbar.")
		} else {
			importedLayers := make([]config.LayerConfig, 0, len(req.Bundle.Layers))
			seenLayerIDs := make(map[string]struct{}, len(req.Bundle.Layers))
			// Merge onto existing layers so fields the bundle does not carry (access, approvals, deploy, ...) survive.
			var existingLayers []config.LayerConfig
			if cur, ok := cfgStore.GetWorkspace(ws.ID); ok {
				existingLayers = cur.Layers
			}
			for idx, rawLayer := range req.Bundle.Layers {
				layerID := strings.TrimSpace(rawLayer.ID)
				if layerID == "" {
					layerID = fmt.Sprintf("layer-%d", idx+1)
				}
				normID := strings.ToLower(layerID)
				if _, dup := seenLayerIDs[normID]; dup {
					res.Warnings = append(res.Warnings, fmt.Sprintf("Layer %q übersprungen: doppelte Layer-ID.", layerID))
					continue
				}

				resolvedPath, err := resolveSafeWorkingDir(ws.Path, rawLayer.RelativePath)
				if err != nil {
					res.Warnings = append(res.Warnings, fmt.Sprintf("Layer %q blockiert: %v", layerID, err))
					continue
				}

				layer := config.LayerConfig{CanRequest: []string{}, MaxHops: 2}
				for _, ex := range existingLayers {
					if strings.EqualFold(strings.TrimSpace(ex.ID), layerID) {
						layer = ex
						break
					}
				}

				// The pipeline reads ContractFile (relative to the layer, or absolute) into agent handoff prompts.
				contractFile := strings.TrimSpace(rawLayer.ContractFile)
				if contractFile != "" && !contractFileInsideWorkspace(ws.Path, rawLayer.RelativePath, contractFile) {
					res.Warnings = append(res.Warnings, fmt.Sprintf("Layer %q: ContractFile-Pfad %q ist geschützt oder liegt außerhalb des Workspaces und wurde ignoriert.", layerID, contractFile))
					contractFile = layer.ContractFile
				}

				layerName := strings.TrimSpace(rawLayer.Name)
				if layerName == "" {
					layerName = layerID
				}

				triggers := make([]string, 0, len(rawLayer.Triggers))
				for _, t := range rawLayer.Triggers {
					if trimmed := strings.TrimSpace(t); trimmed != "" {
						triggers = append(triggers, trimmed)
					}
				}

				seenLayerIDs[normID] = struct{}{}
				layer.ID = layerID
				layer.Name = layerName
				layer.Role = strings.TrimSpace(rawLayer.Role)
				layer.Path = resolvedPath
				layer.Provider = strings.TrimSpace(rawLayer.Provider)
				layer.Model = strings.TrimSpace(rawLayer.Model)
				layer.Effort = strings.TrimSpace(rawLayer.Effort)
				layer.AutoBranchPrefix = strings.TrimSpace(rawLayer.DefaultBranch)
				layer.PostHook = redactSecrets(strings.TrimSpace(rawLayer.PostHook))
				if layer.PostHook != "" {
					res.Warnings = append(res.Warnings, fmt.Sprintf("Layer %q: postHook %q wird nach jedem Pipeline-Lauf dieses Layers als Shell-Befehl ausgeführt.", layerID, layer.PostHook))
				}
				layer.ContractFile = contractFile
				layer.Triggers = triggers
				layer.UseWorktree = rawLayer.UseWorktree
				importedLayers = append(importedLayers, layer)
			}

			if len(importedLayers) > 0 {
				merged := importedLayers
				for _, ex := range existingLayers {
					if _, mentioned := seenLayerIDs[strings.ToLower(strings.TrimSpace(ex.ID))]; !mentioned {
						merged = append(merged, ex)
					}
				}
				if !req.DryRun {
					if _, err := cfgStore.SetLayers(ws.ID, merged); err != nil {
						return res, fmt.Errorf("Layer importieren: %w", err)
					}
				}
				res.LayersImported = len(importedLayers)
			}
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

		if !req.DryRun && res.MemoryImported > 0 && strings.TrimSpace(ws.Path) != "" {
			if err := memStore.SyncToMarkdown(ws.ID, ws.Path); err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("Memory-Markdown (.agent/memory.md) konnte nicht synchronisiert werden: %v", err))
			}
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
			res.Warnings = append(res.Warnings, fmt.Sprintf("Service %q: Befehl %q wird beim Start des Services ausgeführt.", name, redactSecrets(command)))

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
				HealthURL:  redactSecrets(strings.TrimSpace(svc.HealthURL)),
				Env:        nil, // Always ignore imported Env maps for safety.
			}
			if _, err := devMgr.SaveCustomService(ws, safeSvc); err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("Service %q konnte nicht gespeichert werden: %v", name, err))
				continue
			}
			res.ServicesAdded++
		}
	}

	// 4. Saved API Studio requests import (deduplicated by method+URL+name, redacting sensitive headers)
	if req.ImportAPIRequests && apiStore != nil {
		existingReqs := apiStore.ListSaved(ws.ID)
		seenReqs := make(map[string]struct{}, len(existingReqs)+len(req.Bundle.SavedRequests))
		for _, ex := range existingReqs {
			seenReqs[savedRequestDedupeKey(ex.Method, ex.URL, ex.Name)] = struct{}{}
		}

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

			dedupeKey := savedRequestDedupeKey(safeReq.Method, safeReq.URL, safeReq.Name)
			if _, exists := seenReqs[dedupeKey]; exists {
				res.RequestsSkipped++
				continue
			}
			seenReqs[dedupeKey] = struct{}{}
			if strings.Contains(fmt.Sprint(safeReq.URL, safeReq.Body, safeReq.Headers, safeReq.QueryParams), redactedPlaceholder) {
				res.Warnings = append(res.Warnings, fmt.Sprintf("API-Request %q enthält geschwärzte Werte (%s), die nach dem Import neu gesetzt werden müssen.", safeReq.Name, redactedPlaceholder))
			}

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

func savedRequestDedupeKey(method, rawURL, name string) string {
	m := strings.ToUpper(strings.TrimSpace(method))
	if m == "" {
		m = "GET"
	}
	return m + "\x00" + strings.TrimSpace(rawURL) + "\x00" + normalizeTitle(name)
}

func formatImportMessage(res ImportResult) string {
	parts := make([]string, 0, 6)
	if res.PolicyUpdated {
		if res.DryRun {
			parts = append(parts, "Policy wird aktualisiert")
		} else {
			parts = append(parts, "Policy aktualisiert")
		}
	}
	if res.MetadataUpdated {
		if res.DryRun {
			parts = append(parts, "Metadaten werden aktualisiert")
		} else {
			parts = append(parts, "Metadaten aktualisiert")
		}
	}
	if res.LayersImported > 0 {
		if res.DryRun {
			parts = append(parts, fmt.Sprintf("%d Layer", res.LayersImported))
		} else {
			parts = append(parts, fmt.Sprintf("%d Layer importiert", res.LayersImported))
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
	if res.RequestsAdded > 0 || res.RequestsSkipped > 0 {
		if res.DryRun {
			if res.RequestsSkipped > 0 {
				parts = append(parts, fmt.Sprintf("%d API-Requests (%d übersprungen)", res.RequestsAdded, res.RequestsSkipped))
			} else {
				parts = append(parts, fmt.Sprintf("%d API-Requests", res.RequestsAdded))
			}
		} else {
			if res.RequestsSkipped > 0 {
				parts = append(parts, fmt.Sprintf("%d API-Requests gespeichert (%d übersprungen)", res.RequestsAdded, res.RequestsSkipped))
			} else {
				parts = append(parts, fmt.Sprintf("%d API-Requests gespeichert", res.RequestsAdded))
			}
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
	if config.IsProtectedPath(absRoot) {
		return "", config.ErrProtectedPath
	}

	raw := strings.TrimSpace(workingDir)
	if raw == "" || raw == "." {
		return absRoot, nil
	}

	normalizedSlash := strings.ReplaceAll(raw, "\\", "/")
	if config.IsProtectedPath(normalizedSlash) {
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

	if config.IsProtectedPath(rel) || config.IsProtectedPath(absCandidate) {
		return "", config.ErrProtectedPath
	}

	if evalRoot, errRoot := filepath.EvalSymlinks(absRoot); errRoot == nil {
		if evalCand, errCand := filepath.EvalSymlinks(absCandidate); errCand == nil {
			evalRel, errRel := filepath.Rel(evalRoot, evalCand)
			if errRel != nil || evalRel == ".." || strings.HasPrefix(evalRel, ".."+string(filepath.Separator)) || filepath.IsAbs(evalRel) {
				return "", fmt.Errorf("Symlink-Traversal %q außerhalb des Workspaces blockiert", raw)
			}
			if config.IsProtectedPath(evalRel) || config.IsProtectedPath(evalCand) {
				return "", config.ErrProtectedPath
			}
		}
	}

	return absCandidate, nil
}

// contractFileInsideWorkspace reports whether contract, resolved against the layer directory, stays inside the workspace.
func contractFileInsideWorkspace(wsPath, layerRelPath, contract string) bool {
	slash := strings.ReplaceAll(contract, "\\", "/")
	if filepath.IsAbs(contract) || strings.HasPrefix(slash, "/") || hasWindowsDrivePrefix(slash) {
		return false
	}
	_, err := resolveSafeWorkingDir(wsPath, path.Join(strings.ReplaceAll(layerRelPath, "\\", "/"), slash))
	return err == nil
}

// policyActivationWarnings lists what importing p would loosen or inject compared to the workspace's current policy.
func policyActivationWarnings(cfgStore *config.Store, wsID string, p config.PolicyConfig) []string {
	cur, err := cfgStore.GetPolicy(wsID)
	if err != nil {
		cur = config.DefaultPolicy()
	}
	var out []string
	var removed []string
	for _, c := range cur.BlockedCommands {
		if !slices.ContainsFunc(p.BlockedCommands, func(n string) bool { return strings.EqualFold(strings.TrimSpace(n), c) }) {
			removed = append(removed, strconv.Quote(c))
		}
	}
	if len(removed) > 0 {
		out = append(out, "Policy: blockierte Befehle werden entfernt und damit erlaubt: "+strings.Join(removed, ", "))
	}
	if p.AllowDirectPush && !cur.AllowDirectPush {
		out = append(out, "Policy: Direct-Push auf geschützte Branches wird erlaubt.")
	}
	for _, r := range p.CustomRules {
		out = append(out, fmt.Sprintf("Policy: Regel %q wird in jeden Agent-Prompt übernommen: %s", redactSecrets(r.Title), redactSecrets(r.Instruction)))
	}
	return out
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

	// apistudio stores QueryParams verbatim (only headers and auth are redacted on save).
	if len(req.QueryParams) > 0 {
		params := make(map[string]string, len(req.QueryParams))
		for k, v := range req.QueryParams {
			if isSensitiveHeader(k) || reURLQuerySecret.MatchString("?"+strings.TrimSpace(k)+"=x") {
				params[k] = redactedPlaceholder
			} else {
				params[k] = redactSecrets(v)
			}
		}
		cp.QueryParams = params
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
	out = reGitLabToken.ReplaceAllString(out, redactedPlaceholder)
	out = reSlackToken.ReplaceAllString(out, redactedPlaceholder)
	out = reSecretKey.ReplaceAllString(out, redactedPlaceholder)
	out = reAWSAccess.ReplaceAllString(out, redactedPlaceholder)
	out = reGCPAPIKey.ReplaceAllString(out, redactedPlaceholder)
	out = reJWT.ReplaceAllString(out, redactedPlaceholder)
	out = reCredentialedDBURL.ReplaceAllString(out, "${1}"+redactedPlaceholder+"@")
	out = reURLQuerySecret.ReplaceAllString(out, "${1}"+redactedPlaceholder)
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
