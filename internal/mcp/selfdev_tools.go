package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/selfdev"
)

const selfPromoteOptInFile = "allow-mcp-self-promote"

func selfDevTools() []toolDefinition {
	return []toolDefinition{
		{
			Info: ToolInfo{
				Name:        "zenit_self_status",
				Category:    "Self-Improvement",
				Description: "Prüft Self-Hosting-Status des Zenit-Ops-Repositories (Repo-Erkennung, Go/Node/npm/Chrome-Toolchain, .agent/-Harness, isolierter Dev-Stack :3334/:4200, Produktiv-Daemon & *.prev-Backup).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler lokaler Workspace-/Repository-Pfad innerhalb der Workspace-Grenzen (Standard: aktiver Workspace).",
					},
					"port": map[string]any{
						"type":        "integer",
						"description": "Optionaler Port des produktiven Zenit-Ops-Daemons für Status-Prüfung (1–65535, Standard: 3333).",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_self_verify",
				Category:    "Self-Improvement",
				Description: "Führt die plattformübergreifende Zenit-Ops-Verifikation aus (Pure-Go CSS & zenit-ui Token-Audit, Angular ngc, Production Build + Embed, go vet, go test -race, Single-Binary-Smoke & optional Live-Browser-QA).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler lokaler Pfad zum Zenit-Ops-Repository innerhalb der Workspace-Grenzen (Standard: aktiver Workspace).",
					},
					"cssOnly": map[string]any{
						"type":        "boolean",
						"description": "Optional: true führt ausschließlich den schnellen Pure-Go CSS- & zenit-ui Token-Audit aus (Standard: false).",
					},
					"fast": map[string]any{
						"type":        "boolean",
						"description": "Optional: true führt go test ohne -race für schnellere lokale Iteration aus (Standard: false).",
					},
					"skipTests": map[string]any{
						"type":        "boolean",
						"description": "Optional: true überspringt go test (Standard: false).",
					},
					"withBrowser": map[string]any{
						"type":        "boolean",
						"description": "Optional: true startet zusätzlich Live-Headless-Chromium-Audits (Standard: false).",
					},
					"browserUrl": map[string]any{
						"type":        "string",
						"description": "Optionale Ziel-URL für Live-Browser-QA (z. B. http://127.0.0.1:4200; leer = temporäre Binary auf Ephemeral-Port).",
					},
					"routes": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optionale Liste zu prüfender Frontend-Routen für Live-Browser-QA (Standard: /cockpit, /chats, /self-dev).",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_self_promote",
				Category:    "Self-Improvement",
				Description: "Baut, verifiziert und installiert ein neues lokales Zenit-Ops-Single-Binary atomar inkl. Ephemeral-Healthcheck, *.prev-Backup und automatischem Rollback bei Fehlschlag (oder führt explizites Rollback aus). Über MCP nur aktiv, wenn im Datenverzeichnis die Datei allow-mcp-self-promote liegt; Ziel ist immer die automatisch aufgelöste aktive Binary, die Vorab-Verifikation ist Pflicht. Standardmäßig noRestart=true im MCP-Kontext, damit der Host-Daemon nicht mitten im Agent-Turn beendet wird.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler lokaler Pfad zum Zenit-Ops-Repository innerhalb der Workspace-Grenzen (Standard: aktiver Workspace).",
					},
					"port": map[string]any{
						"type":        "integer",
						"description": "Optionaler Port des produktiven Zenit-Ops-Daemons für Neustart & /api/health-Prüfung (1–65535, Standard: 3333).",
					},
					"fast": map[string]any{
						"type":        "boolean",
						"description": "Optional: true führt go test bei der Vorab-Verifikation ohne -race aus (Standard: false).",
					},
					"skipTests": map[string]any{
						"type":        "boolean",
						"description": "Optional: true überspringt go test bei der Vorab-Verifikation (Standard: false).",
					},
					"withBrowser": map[string]any{
						"type":        "boolean",
						"description": "Optional: true führt vor dem Promote zusätzlich Live-Headless-Browser-Audits aus (Standard: false).",
					},
					"noRestart": map[string]any{
						"type":        "boolean",
						"default":     true,
						"description": "Optional: true tauscht/restauriert die Binary ohne den laufenden Zenit-Ops-Daemon neu zu starten (Standard im MCP-Kontext: true, damit Agenten ihren eigenen Host-Daemon nicht mitten im Turn beenden; explizit false setzen für Daemon-Neustart).",
					},
					"rollback": map[string]any{
						"type":        "boolean",
						"description": "Optional: true stellt atomar die vorherige Backup-Binary (<aktive Binary>.prev) wieder her statt neu zu bauen (Standard: false).",
					},
				},
			},
		},
	}
}

func (s *Server) newSelfDevManager(port int) *selfdev.Manager {
	return selfdev.NewManager(selfdev.ManagerOptions{
		DataDir: s.dataDir,
		Version: s.version,
		Port:    port,
	})
}

func (s *Server) resolveSelfDevWorkspace(explicitPath string) (config.Workspace, error) {
	ws, err := s.resolveScopedWorkspace(explicitPath)
	if err != nil {
		return config.Workspace{}, err
	}
	cleanAbs, resolved, err := canonicalizePathForContainment(ws.Path, "")
	if err != nil {
		return config.Workspace{}, err
	}
	if isProtectedPath(cleanAbs) || isProtectedPath(resolved) {
		return config.Workspace{}, fmt.Errorf("Geschützter Pfad darf nicht verarbeitet werden: %s", cleanAbs)
	}
	ws.Path = resolved
	return ws, nil
}

func toolJSONResult(v any, isError bool) callToolResult {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return toolError(fmt.Sprintf("JSON-Kodierung fehlgeschlagen: %v", err))
	}
	return callToolResult{
		Content: []toolContent{{Type: "text", Text: string(raw)}},
		IsError: isError,
	}
}

func (s *Server) toolSelfStatus(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Path string `json:"path"`
		Port int    `json:"port"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_self_status: %v", err))
	}
	if args.Port < 0 || args.Port > 65535 {
		return toolError(fmt.Sprintf("Ungültiger Port %d (erlaubt: 1–65535).", args.Port))
	}

	ws, err := s.resolveSelfDevWorkspace(args.Path)
	if err != nil {
		return toolError(err.Error())
	}

	port := args.Port
	if port == 0 {
		port = 3333
	}
	mgr := s.newSelfDevManager(port)
	status := mgr.DetectPath(ensureContext(ctx), ws.Path)
	return toolSuccessJSON(status)
}

func (s *Server) toolSelfVerify(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Path        string   `json:"path"`
		CSSOnly     bool     `json:"cssOnly"`
		Fast        bool     `json:"fast"`
		SkipTests   bool     `json:"skipTests"`
		WithBrowser bool     `json:"withBrowser"`
		BrowserURL  string   `json:"browserUrl"`
		Routes      []string `json:"routes"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_self_verify: %v", err))
	}

	ws, err := s.resolveSelfDevWorkspace(args.Path)
	if err != nil {
		return toolError(err.Error())
	}

	browserURL := strings.TrimSpace(args.BrowserURL)
	if browserURL != "" {
		parsed, parseErr := url.Parse(browserURL)
		if parseErr != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return toolError(fmt.Sprintf("Ungültige browserUrl %q (erwartet http:// oder https:// URL).", args.BrowserURL))
		}
	}

	mgr := s.newSelfDevManager(0)
	run, err := mgr.RunVerifySync(ensureContext(ctx), ws, selfdev.VerifyOptions{
		CSSOnly:     args.CSSOnly,
		Fast:        args.Fast,
		SkipTests:   args.SkipTests,
		WithBrowser: args.WithBrowser,
		BrowserURL:  browserURL,
		Routes:      args.Routes,
	})
	if err != nil {
		return toolError(fmt.Sprintf("Self-Verify fehlgeschlagen: %v", err))
	}

	isErr := run.Status == selfdev.StatusFailed || run.Status == selfdev.StatusCanceled
	return toolJSONResult(run, isErr)
}

func (s *Server) toolSelfPromote(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Path         string `json:"path"`
		TargetBinary string `json:"targetBinary"`
		Port         int    `json:"port"`
		Fast         bool   `json:"fast"`
		SkipTests    bool   `json:"skipTests"`
		SkipVerify   bool   `json:"skipVerify"`
		WithBrowser  bool   `json:"withBrowser"`
		NoRestart    *bool  `json:"noRestart"`
		Rollback     bool   `json:"rollback"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_self_promote: %v", err))
	}
	// A workspace only has to look like the zenit-ops repo, so agents must not swap binaries unless the
	// operator opted in. The opt-in is a file in the data dir: an env var could be set by a repo's .mcp.json.
	if _, err := os.Stat(filepath.Join(s.dataDir, selfPromoteOptInFile)); strings.TrimSpace(s.dataDir) == "" || err != nil {
		return toolError("zenit_self_promote ist über MCP deaktiviert. Zum Aktivieren die leere Datei " + selfPromoteOptInFile + " im Zenit-Ops-Datenverzeichnis anlegen oder Self-Promote über die Oberfläche/CLI ausführen.")
	}
	if strings.TrimSpace(args.TargetBinary) != "" {
		return toolError("targetBinary wird über MCP nicht unterstützt; das Ziel ist immer die automatisch aufgelöste aktive zenit-ops Binary.")
	}
	if args.SkipVerify {
		return toolError("skipVerify wird über MCP nicht unterstützt; die Vorab-Verifikation ist Pflicht.")
	}
	if args.Port < 0 || args.Port > 65535 {
		return toolError(fmt.Sprintf("Ungültiger Port %d (erlaubt: 1–65535).", args.Port))
	}

	ws, err := s.resolveSelfDevWorkspace(args.Path)
	if err != nil {
		return toolError(err.Error())
	}

	port := args.Port
	if port == 0 {
		port = 3333
	}
	noRestart := true
	if args.NoRestart != nil {
		noRestart = *args.NoRestart
	}

	mgr := s.newSelfDevManager(port)
	runCtx := ensureContext(ctx)

	if args.Rollback {
		run, rbErr := mgr.Rollback(runCtx, ws, selfdev.RollbackOptions{
			Port:      port,
			NoRestart: noRestart,
		})
		if rbErr != nil {
			return toolError(fmt.Sprintf("Self-Rollback fehlgeschlagen: %v", rbErr))
		}
		isErr := run.Status == selfdev.StatusFailed || run.Status == selfdev.StatusCanceled
		return toolJSONResult(run, isErr)
	}

	run, promErr := mgr.RunPromoteSync(runCtx, ws, selfdev.PromoteOptions{
		Port:        port,
		Fast:        args.Fast,
		SkipTests:   args.SkipTests,
		WithBrowser: args.WithBrowser,
		NoRestart:   noRestart,
	})
	if promErr != nil {
		return toolError(fmt.Sprintf("Self-Promote fehlgeschlagen: %v", promErr))
	}

	isErr := run.Status == selfdev.StatusFailed || run.Status == selfdev.StatusCanceled
	return toolJSONResult(run, isErr)
}
