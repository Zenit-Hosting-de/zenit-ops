package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

const (
	protocolVersion = "2024-11-05"
	serverName      = "zenit-ops"
	maxScanToken    = 4 * 1024 * 1024 // 4 MiB line buffer for stdio JSON-RPC messages

	errCodeParseError     = -32700
	errCodeInvalidRequest = -32600
	errCodeMethodNotFound = -32601
	errCodeInvalidParams  = -32602
)

// ToolInfo describes a single Zenit Ops MCP tool for UI discovery and CLI info output.
type ToolInfo struct {
	Name        string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description"`
}

// Info describes how external AI coding agents can connect to the Zenit Ops MCP server.
type Info struct {
	Command       string            `json:"command"`
	Args          []string          `json:"args"`
	WorkspacePath string            `json:"workspacePath"`
	Tools         []ToolInfo        `json:"tools"`
	Snippets      map[string]string `json:"snippets"` // keys: "antigravity", "claude-code", "codex", "gemini-cli", "cursor"
}

// Options configures a native MCP stdio Server instance.
type Options struct {
	DataDir       string
	WorkspacePath string
	WorkspaceID   string
	Version       string
}

// Server implements a native MCP (Model Context Protocol) JSON-RPC 2.0 stdio server
// exposing Zenit Ops's Code Knowledge Graph, Long-Term Memory, Session Handoffs, Task Board,
// Subagent Orchestration, and live Headless Browser Automation & QA tools.
type Server struct {
	dataDir       string
	workspacePath string
	workspaceID   string
	version       string
	daemonURL     string

	memStore     *memory.Store
	handoffStore *handoff.Store
	taskStore    *tasks.Store
	browser      *browser.Manager
	localRunner  *runner.Runner
}

type toolDefinition struct {
	Info        ToolInfo
	InputSchema map[string]any
}

var toolCatalog = []toolDefinition{
	{
		Info: ToolInfo{
			Name:        "zenit_graph_query",
			Category:    "Code-Graph",
			Description: "Durchsucht den lokalen Code Knowledge Graph nach Dateien, Symbolen, Routen oder Subsystemen inkl. 1-Hop-Nachbarschaft.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "Suchbegriff (Dateiname, Symbol, Route, Subsystem oder Stichwort).",
				},
				"maxNodes": map[string]any{
					"type":        "integer",
					"description": "Maximale Anzahl zurückgegebener Knoten (Standard: 20).",
				},
			},
			"required": []string{"query"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_path",
			Category:    "Code-Graph",
			Description: "Verfolgt den kürzesten Abhängigkeits- oder Aufrufpfad zwischen zwei Knoten im Code Knowledge Graph.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"from": map[string]any{
					"type":        "string",
					"description": "Startknoten (Datei, Paket, Symbol oder Route).",
				},
				"to": map[string]any{
					"type":        "string",
					"description": "Zielknoten (Datei, Paket, Symbol oder Route).",
				},
			},
			"required": []string{"from", "to"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_explain",
			Category:    "Code-Graph",
			Description: "Erklärt einen Knoten im Code Knowledge Graph mit eingehenden und ausgehenden Kanten sowie Nachbarn.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"node": map[string]any{
					"type":        "string",
					"description": "Knoten-ID, Dateipfad, Label oder Symbolname.",
				},
			},
			"required": []string{"node"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_report",
			Category:    "Code-Graph",
			Description: "Liefert die Architektur-Übersicht des Repositories mit God Nodes, Subsystemen, Sprachen und Kennzahlen.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"refresh": map[string]any{
					"type":        "boolean",
					"description": "Optional: true erzwingt einen frischen Graph-Scan statt den vorhandenen Cache zu laden.",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_memory_search",
			Category:    "Langzeit-Speicher",
			Description: "Durchsucht den strukturierten Langzeit-Speicher (ADRs, Konventionen, Gotchas, API-Contracts) des Workspaces.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "Optionaler Suchbegriff für Volltext- und Tag-Suche.",
				},
				"type": map[string]any{
					"type":        "string",
					"description": "Optionaler Typ-Filter: adr, convention, gotcha, api_contract, infra oder snippet.",
					"enum":        []string{"adr", "convention", "gotcha", "api_contract", "infra", "snippet"},
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_memory_save",
			Category:    "Langzeit-Speicher",
			Description: "Speichert eine neue Architektur-Entscheidung (ADR), Konvention, Gotcha oder API-Contract und synchronisiert .agent/memory.md.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"type": map[string]any{
					"type":        "string",
					"description": "Kategorie des Wissens-Eintrags.",
					"enum":        []string{"adr", "convention", "gotcha", "api_contract", "infra", "snippet"},
				},
				"title": map[string]any{
					"type":        "string",
					"description": "Prägnanter Titel des Eintrags.",
				},
				"content": map[string]any{
					"type":        "string",
					"description": "Inhalt bzw. Beschreibung der Entscheidung, Konvention oder Erkenntnis.",
				},
				"tags": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Optionale Schlagwörter zur Kategorisierung.",
				},
				"pinned": map[string]any{
					"type":        "boolean",
					"description": "Optional: true pinnt den Eintrag permanent für zukünftige Prompts.",
				},
			},
			"required": []string{"type", "title", "content"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_handoff_latest",
			Category:    "Handoff",
			Description: "Liefert das aktuellste kompakte Session-Handoff als Markdown für einen nahtlosen Kontext-Einstieg.",
		},
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_tasks_list",
			Category:    "Task-Board",
			Description: "Listet Aufgaben aus dem Kanban-Task-Board des Workspaces (optional nach Status gefiltert).",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"status": map[string]any{
					"type":        "string",
					"description": "Optionaler Status-Filter: backlog, in_progress, review oder done.",
					"enum":        []string{"backlog", "in_progress", "review", "done"},
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_task_update",
			Category:    "Task-Board",
			Description: "Aktualisiert Status oder Priorität einer bestehenden Kanban-Aufgabe im Workspace.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"taskId": map[string]any{
					"type":        "string",
					"description": "Eindeutige ID der Aufgabe (z. B. task-...).",
				},
				"status": map[string]any{
					"type":        "string",
					"description": "Neuer Kanban-Status: backlog, in_progress, review oder done.",
					"enum":        []string{"backlog", "in_progress", "review", "done"},
				},
				"priority": map[string]any{
					"type":        "string",
					"description": "Neue Priorität: low, medium, high oder critical.",
					"enum":        []string{"low", "medium", "high", "critical"},
				},
			},
			"required": []string{"taskId"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_browser_navigate",
			Category:    "Browser & QA",
			Description: "Öffnet eine HTTP/HTTPS-URL im eingebauten Headless-Browser (optional mit Viewport-Größe) und liefert URL, Titel, HTTP-Status, Fehlerzähler und Ladezeit.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"url": map[string]any{
					"type":        "string",
					"description": "Ziel-URL (http:// oder https://), die im Headless-Browser geladen werden soll.",
				},
				"viewportWidth": map[string]any{
					"type":        "integer",
					"description": "Optionale Viewport-Breite in Pixeln (mindestens 100, z. B. 1440 oder 390).",
				},
				"viewportHeight": map[string]any{
					"type":        "integer",
					"description": "Optionale Viewport-Höhe in Pixeln (mindestens 100, z. B. 900 oder 844).",
				},
			},
			"required": []string{"url"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_browser_dom",
			Category:    "Browser & QA",
			Description: "Erstellt einen kompakten DOM-Snapshot der aktuell geladenen Seite mit Überschriften, interaktiven Elementen (Tag, Text, Selektor, Placeholder/Aria-Label) und Textvorschau.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"maxChars": map[string]any{
					"type":        "integer",
					"description": "Optionale maximale Zeichenanzahl für die Textvorschau (Standard: 4000).",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_browser_click",
			Category:    "Browser & QA",
			Description: "Klickt ein sichtbares Element per CSS-Selektor oder Text-Label auf der aktuellen Seite und liefert eine Beschreibung des geklickten Elements.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"selector": map[string]any{
					"type":        "string",
					"description": "CSS-Selektor oder sichtbares Text-Label des anzuklickenden Elements.",
				},
			},
			"required": []string{"selector"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_browser_type",
			Category:    "Browser & QA",
			Description: "Gibt Text in ein Eingabefeld (CSS-Selektor, Placeholder, Aria-Label, Name oder Label) ein und löst Input-/Change-Events aus.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"selector": map[string]any{
					"type":        "string",
					"description": "CSS-Selektor, Placeholder, Aria-Label, Name oder Label des Eingabefelds.",
				},
				"text": map[string]any{
					"type":        "string",
					"description": "Einzugebender Text.",
				},
				"clear": map[string]any{
					"type":        "boolean",
					"description": "Optional: Feld vor der Eingabe leeren (Standard: true).",
				},
			},
			"required": []string{"selector", "text"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_browser_eval",
			Category:    "Browser & QA",
			Description: "Wertet einen JavaScript-Ausdruck im Seitenkontext aus (inkl. Promise-Await) und gibt das Ergebnis als JSON zurück.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"expression": map[string]any{
					"type":        "string",
					"description": "Auszuführender JavaScript-Ausdruck.",
				},
			},
			"required": []string{"expression"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_browser_screenshot",
			Category:    "Browser & QA",
			Description: "Erstellt einen PNG-Screenshot der aktuellen Seite, speichert ihn lokal und gibt Dateipfad, Byte-Größe und aktuelle URL zurück.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"fullPage": map[string]any{
					"type":        "boolean",
					"description": "Optional: true erfasst die gesamte Seitenhöhe statt nur des Viewports (Standard: false).",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_browser_console",
			Category:    "Browser & QA",
			Description: "Liefert die erfassten Live-Browser-Konsolenmeldungen (inkl. JS-Exceptions) sowie HTTP-4xx/5xx- und Netzwerkfehler.",
		},
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_browser_test",
			Category:    "Browser & QA",
			Description: "Führt ein E2E-Browser-Testszenario (Preset smoke/responsive/ui oder benutzerdefinierte Schritte) aus und liefert einen strukturierten Pass/Fail-Bericht inkl. Schritt-Ergebnissen, Fehlerlogs und gespeicherten Screenshots.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"url": map[string]any{
					"type":        "string",
					"description": "Basis-URL (http:// oder https://) für den E2E-Testlauf.",
				},
				"name": map[string]any{
					"type":        "string",
					"description": "Optionaler Name des Testszenarios.",
				},
				"preset": map[string]any{
					"type":        "string",
					"description": "Optionales vordefiniertes Szenario: smoke, responsive oder ui.",
					"enum":        []string{"smoke", "responsive", "ui"},
				},
				"steps": map[string]any{
					"type":        "array",
					"description": "Optionale benutzerdefinierte Testschritte (navigate, wait, click, type, assert_text, assert_selector, assert_no_console_errors, assert_no_network_errors, screenshot, eval, viewport).",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"action": map[string]any{
								"type":        "string",
								"description": "Aktionstyp des Testschritts.",
								"enum": []string{
									"navigate",
									"wait",
									"click",
									"type",
									"assert_text",
									"assert_selector",
									"assert_no_console_errors",
									"assert_no_network_errors",
									"screenshot",
									"eval",
									"viewport",
								},
							},
							"target": map[string]any{
								"type":        "string",
								"description": "Ziel-URL, CSS-Selektor, JS-Ausdruck oder Text je nach Aktion.",
							},
							"value": map[string]any{
								"type":        "string",
								"description": "Eingabewert, erwarteter Text, Viewport-Größe (z. B. 1440x900) oder Option (z. B. full).",
							},
							"timeoutMs": map[string]any{
								"type":        "integer",
								"description": "Optionales Timeout bzw. Wartezeit in Millisekunden.",
							},
						},
						"required": []string{"action"},
					},
				},
			},
			"required": []string{"url"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_env_analyze",
			Category:    "KI-Umgebung",
			Description: "Analysiert den Workspace-Stack (Frameworks, Sprachen, Datenbanken, Dev-Server) und liefert passende MCP-Server-Empfehlungen, .agent/-Regeln und Subagent-Personas als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"projectHint": map[string]any{
					"type":        "string",
					"description": "Optionale Freitext-Beschreibung des Projekts oder Ziel-Stacks (z. B. \"Angular Frontend mit Go API und PostgreSQL\").",
				},
				"selectedStacks": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Optionale explizite Stack-IDs (z. B. [\"angular\", \"go\", \"postgres\"]).",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_env_status",
			Category:    "KI-Umgebung",
			Description: "Prüft den aktuellen AI-Readiness-Status des Workspaces (Score/Note, konfigurierte MCP-Client-Dateien, .agent/-Regeln & Subagents sowie konkrete Empfehlungen) als JSON.",
		},
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_migrate_agent",
			Category:    "KI-Umgebung",
			Description: "Migrates legacy workspace agent folders (.agents/, .agentsignore, and optionally .claude/ & CLAUDE.md read-only) non-destructively into the canonical vendor-neutral .agent/ layout.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"dry_run": map[string]any{
					"type":        "boolean",
					"description": "Optional: true führt eine Vorschau ohne Dateisystem-Änderungen aus (Standard: false).",
				},
				"include_claude": map[string]any{
					"type":        "boolean",
					"description": "Optional: true importiert .claude/ & CLAUDE.md lesend und nicht-destruktiv in .agent/ (Standard: true).",
				},
				"remove_empty_legacy": map[string]any{
					"type":        "boolean",
					"description": "Optional: true bereinigt leere Legacy-.agents/-Ordner und .agentsignore nach erfolgreicher Migration (Standard: true).",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_service_list",
			Category:    "DevStack",
			Description: "Erkennt lokale Dev-Services im Workspace, prüft offene Ports sowie optionale Health-URLs und liefert Services & Port-Status als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"checkHealth": map[string]any{
					"type":        "boolean",
					"description": "Optional: true prüft zusätzlich die Health-URL erreichbarer Services per HTTP GET (Standard: true).",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_service_logs",
			Category:    "DevStack",
			Description: "Prüft den Live-Status eines lokalen Dev-Services oder einer Health-URL (Port-Check, HTTP-Status, Latenz & Diagnose-Infos) als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"serviceId": map[string]any{
					"type":        "string",
					"description": "Optionale Service-ID aus zenit_service_list.",
				},
				"healthUrl": map[string]any{
					"type":        "string",
					"description": "Optionale HTTP/HTTPS Health-URL für einen direkten Live-Health-Check.",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_worktree_list",
			Category:    "Git-Worktrees",
			Description: "Listet alle Git-Worktrees des Workspaces inklusive Branch, Dirty-Anzahl, Ahead/Behind und letztem Commit als JSON.",
		},
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_worktree_create",
			Category:    "Git-Worktrees",
			Description: "Erstellt ein neues isoliertes Git-Worktree-Sandbox-Verzeichnis und liefert die Worktree-Infos als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name": map[string]any{
					"type":        "string",
					"description": "Name/Slug für das neue Worktree (z. B. feature-auth oder agent-qa).",
				},
				"branch": map[string]any{
					"type":        "string",
					"description": "Optionaler Branch-Name (Standard: agent/<name>).",
				},
				"baseRef": map[string]any{
					"type":        "string",
					"description": "Optionale Basis-Ref/Branch/Commit (Standard: HEAD).",
				},
				"existing": map[string]any{
					"type":        "boolean",
					"description": "Optional: true checkt einen bestehenden Branch aus statt einen neuen anzulegen.",
				},
			},
			"required": []string{"name"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_env_check",
			Category:    "Secret-Hygiene",
			Description: "Prüft .env-Drift, benötigte MCP-Umgebungsvariablen, .gitignore-Schutz und potenzielle Secret-Leaks im Workspace (100% maskiert, niemals Klartext-Secrets).",
		},
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_api_routes",
			Category:    "API-Studio",
			Description: "Erkennt HTTP-API-Routen statisch im Workspace (Go net/http, Gin, Echo, Chi, Express, NestJS, FastAPI, Flask, OpenAPI) und liefert Basis-URL-Hinweis sowie gefilterte Routen als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"method": map[string]any{
					"type":        "string",
					"description": "Optionaler HTTP-Methoden-Filter (z. B. GET, POST, PUT, PATCH, DELETE).",
				},
				"filter": map[string]any{
					"type":        "string",
					"description": "Optionaler Pfad-Teilstring-Filter (Groß-/Kleinschreibung ignoriert, z. B. /api/users).",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_api_request",
			Category:    "API-Studio",
			Description: "Führt einen lokalen HTTP-API-Request gegen localhost/127.0.0.1 (strikter localOnly-SSRF-Schutz) inkl. optionaler Assertions aus und liefert Status, Latenz, Header, Body-Vorschau und Assertion-Ergebnisse als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"method": map[string]any{
					"type":        "string",
					"description": "HTTP-Methode: GET, POST, PUT, PATCH, DELETE, HEAD oder OPTIONS (Standard: GET).",
					"enum":        []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"},
				},
				"url": map[string]any{
					"type":        "string",
					"description": "Lokale Ziel-URL (nur http(s)://127.0.0.1, localhost oder ::1 erlaubt).",
				},
				"headers": map[string]any{
					"type":                 "object",
					"additionalProperties": map[string]any{"type": "string"},
					"description":          "Optionale HTTP-Request-Header als Schlüssel-Wert-Objekt.",
				},
				"body": map[string]any{
					"type":        "string",
					"description": "Optionaler Request-Body (z. B. JSON-Payload).",
				},
				"assertions": map[string]any{
					"type":        "array",
					"description": "Optionale automatische Antwort-Prüfungen (status_eq, status_2xx, body_contains, json_field_eq, latency_lt_ms, header_exists).",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"type": map[string]any{
								"type":        "string",
								"description": "Assertion-Typ.",
								"enum":        []string{"status_eq", "status_2xx", "body_contains", "json_field_eq", "latency_lt_ms", "header_exists"},
							},
							"target": map[string]any{
								"type":        "string",
								"description": "Optionales Ziel (JSON-Dot-Pfad für json_field_eq oder Header-Name für header_exists).",
							},
							"expected": map[string]any{
								"type":        "string",
								"description": "Erwarteter Wert oder Schwellenwert.",
							},
						},
						"required": []string{"type"},
					},
				},
			},
			"required": []string{"url"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_browser_audit",
			Category:    "Browser-QA",
			Description: "Führt ein Lighthouse-inspiriertes Live-Audit (Barrierefreiheit/A11y, Performance & DOM-Hygiene) im Headless-Browser aus und liefert Scores, Note (A–F), Metriken sowie konkrete Findings inkl. CSS-Selektoren als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"url": map[string]any{
					"type":        "string",
					"description": "Optionale Ziel-URL (http:// oder https://); wenn leer, wird die aktuell geladene Seite auditiert.",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_impact",
			Category:    "Code-Graph",
			Description: "Berechnet den Blast-Radius für Änderungen an einer oder mehreren Dateien, Symbolen oder Routen (Risiko-Score, direkte/transitive Abhängigkeiten, betroffene Routen, Tests, Co-Changes und empfohlene Test-Befehle) als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"targets": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Liste der Zieldateien, Knoten-IDs, Symbole oder Routen für die Impact-Analyse.",
				},
				"maxHops": map[string]any{
					"type":        "integer",
					"description": "Optionale maximale Hop-Tiefe für transitive Abhängigkeiten (1–5, Standard: 3).",
				},
			},
			"required": []string{"targets"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_diff_impact",
			Category:    "Code-Graph",
			Description: "Analysiert den Live-Pre-Commit-Blast-Radius aller uncommitteten Git-Änderungen im Workspace inkl. Risiko-Bewertung, betroffener Routen, Tests und empfohlener Verifikationsbefehle als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"maxHops": map[string]any{
					"type":        "integer",
					"description": "Optionale maximale Hop-Tiefe für transitive Abhängigkeiten (1–5, Standard: 3).",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_context_pack",
			Category:    "Code-Graph",
			Description: "Erstellt ein token-budgetiertes, graph-geranktes Kontext-Paket (Dateien, Code-Ausschnitte, Token-Ersparnis %, Routen, Tests, Co-Change-Warnungen & Prompt-Markdown) für eine konkrete KI-Aufgabe.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task": map[string]any{
					"type":        "string",
					"description": "Aufgabenbeschreibung oder Suchfokus für das intelligente Context-Packing.",
				},
				"focusFiles": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Optionale Fokus-Dateien, die stark priorisiert in das Kontext-Bündel aufgenommen werden.",
				},
				"maxTokens": map[string]any{
					"type":        "integer",
					"description": "Optionales Token-Budget (500–32000, Standard: 4000).",
				},
				"maxFiles": map[string]any{
					"type":        "integer",
					"description": "Optionale maximale Anzahl gepackter Dateien (1–40, Standard: 12).",
				},
				"includeSnippets": map[string]any{
					"type":        "boolean",
					"description": "Optional: true bindet relevante Code-Ausschnitte direkt ein (Standard: false).",
				},
				"includeTests": map[string]any{
					"type":        "boolean",
					"description": "Optional: true bezieht zugehörige Test-Dateien ein (Standard: false).",
				},
			},
			"required": []string{"task"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_analytics",
			Category:    "Code-Graph",
			Description: "Liefert Architektur-Analytik (Health-Score 0–100 & Note A–F, Tarjan-Zyklen, Top-PageRank-Hubs, Subsystem-Instabilität/Kopplung, Findings sowie optional ungenutzte Orphans) als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"includeOrphans": map[string]any{
					"type":        "boolean",
					"description": "Optional: true gibt zusätzlich die Liste potenziell ungenutzter Dateien (Orphans) aus (Standard: false).",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_symbol",
			Category:    "Code-Graph",
			Description: "Sucht exakte Symbol-Definitionen (Datei:Zeile, Typ, Export-Status) inkl. Owner-Knoten, Aufrufern (Callers), Aufgerufenen (Callees) und zugehörigen Tests im Code-Graph-Index.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"symbol": map[string]any{
					"type":        "string",
					"description": "Symbolname (Funktion, Methode, Struct, Interface, Klasse, Komponente, Service oder Route).",
				},
			},
			"required": []string{"symbol"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_hotspots",
			Category:    "Code-Graph",
			Description: "Analysiert Git-Churn-Hotspots (Änderungshäufigkeit × Architektur-Zentralität) und temporale Co-Change-Paare aus der lokalen Git-Historie als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"limit": map[string]any{
					"type":        "integer",
					"description": "Optionale maximale Anzahl zurückgegebener Hotspots und Co-Change-Paare.",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_subgraph",
			Category:    "Code-Graph",
			Description: "Extrahiert einen fokussierten k-Hop-Abhängigkeits-Subgraph (Callers, Callees oder beides) um einen oder mehrere Startknoten inkl. Entry-Points, Leaf-Nodes und Mermaid-Diagramm als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"seeds": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Liste der Startknoten (Dateipfade, Knoten-IDs, Pakete, Symbole oder Routen).",
				},
				"direction": map[string]any{
					"type":        "string",
					"description": "Optionale Traversierungsrichtung: both (Standard), callers oder callees.",
					"enum":        []string{"both", "callers", "callees"},
				},
				"maxHops": map[string]any{
					"type":        "integer",
					"description": "Optionale maximale Hop-Tiefe (1–4, Standard: 2).",
				},
				"maxNodes": map[string]any{
					"type":        "integer",
					"description": "Optionale maximale Knotenzahl im Subgraph (5–120, Standard: 40).",
				},
				"relations": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Optionaler Kanten-Relationen-Filter (z. B. [\"IMPORTS\", \"CALLS\"]).",
				},
			},
			"required": []string{"seeds"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_arch_check",
			Category:    "Code-Graph",
			Description: "Prüft deklarative Architektur-Regeln (.agent/arch-rules.json oder Smart Defaults) gegen den Code-Graph und liefert Compliance-Score (0–100), Note (A–F), Pass/Fail-Status, Verstöße sowie optional die Regeldefinitionen als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"includeRules": map[string]any{
					"type":        "boolean",
					"description": "Optional: true gibt zusätzlich die vollständige Liste der geprüften Architektur-Regeln zurück (Standard: false).",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_communities",
			Category:    "Code-Graph",
			Description: "Erkennt emergente Architektur-Communities per deterministischer gewichteter Label-Propagation inkl. Modularität Q, Kohäsion, Brücken-Knoten und potenziell falsch platzierten Dateien als JSON.",
		},
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_history",
			Category:    "Code-Graph",
			Description: "Zeichnet den aktuellen Architektur-Checkpoint auf und liefert die zeitliche Architektur-Historie (.zenit-graph/history.jsonl) inkl. neuestem Stand und Delta-Trend (Health, Zyklen, Knoten/Kanten, neue Hubs) als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"limit": map[string]any{
					"type":        "integer",
					"description": "Optionale maximale Anzahl zurückgegebener Checkpoints (Standard: 30, max. 100).",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_export",
			Category:    "Code-Graph",
			Description: "Exportiert den Code Knowledge Graph (oder einen Fokus-/Subsystem-Ausschnitt) als Mermaid-Flowchart, Graphviz-DOT-Digraph oder kompakten Markdown-Architecture-Digest als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"format": map[string]any{
					"type":        "string",
					"description": "Optionales Export-Format: mermaid (Standard), dot oder markdown.",
					"enum":        []string{"mermaid", "dot", "markdown"},
				},
				"focus": map[string]any{
					"type":        "string",
					"description": "Optionaler Fokus-Knoten (Datei, Paket, Symbol oder Route) für einen k-Hop-Export.",
				},
				"subsystem": map[string]any{
					"type":        "string",
					"description": "Optionaler Subsystem-Filter (z. B. internal/mcp oder frontend).",
				},
				"maxHops": map[string]any{
					"type":        "integer",
					"description": "Optionale maximale Hop-Tiefe bei Fokus-Export (1–4, Standard: 2).",
				},
				"maxNodes": map[string]any{
					"type":        "integer",
					"description": "Optionale maximale Knotenzahl im Export (5–150, Standard: 50).",
				},
				"clusterBy": map[string]any{
					"type":        "string",
					"description": "Optionale Gruppierung: subsystem (Standard), community oder none.",
					"enum":        []string{"subsystem", "community", "none"},
				},
				"relations": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Optionaler Kanten-Relationen-Filter (z. B. [\"IMPORTS\", \"CALLS\"]).",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_gql",
			Category:    "Code-Graph",
			Description: "Führt eine strukturierte Graph-Query-Language-Abfrage (GQL v4, z. B. kind:file !has:TESTS degree:>4 sort:pagerank limit:20) aus und liefert Treffer, induzierte Kanten, Laufzeit (µs) sowie alle 8 GQL-Presets als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "Optionale GQL-Abfrage (z. B. \"kind:file complexity:>20 sort:complexity limit:15\"). Leer liefert Top-Knoten nach PageRank plus alle Presets.",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_contracts",
			Category:    "Code-Graph",
			Description: "Erkennt API-Contract-Drift zwischen Frontend-Aufrufen (TS/JS fetch/http) und Backend-HTTP-Routen inkl. gematchter Contracts, defekter Frontend-Aufrufe, ungenutzter Backend-Routen, Coverage (%) und Note (A–F) als JSON.",
		},
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_plan",
			Category:    "Code-Graph",
			Description: "Erstellt einen deterministischen, abhängigkeitsgeordneten Implementierungs- & Verifikationsplan (Schritte nach Phasen, Risiko-Score, betroffene Routen & Tests, Co-Change-Checkliste und PlanMarkdown) direkt aus dem Code Knowledge Graph.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task": map[string]any{
					"type":        "string",
					"description": "Beschreibung der geplanten Aufgabe oder Änderung.",
				},
				"focusFiles": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Optionale Fokus-Dateien, die vorrangig in den Ausführungsplan einbezogen werden.",
				},
				"maxSteps": map[string]any{
					"type":        "integer",
					"description": "Optionale maximale Anzahl von Plan-Schritten (3–20, Standard: 10).",
				},
			},
			"required": []string{"task"},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_alerts",
			Category:    "Code-Graph",
			Description: "Führt einen vereinheitlichten Background-Intelligence-Sweep aus und liefert proaktive Architektur-Warnungen (Zyklen, Contract-Drift, ungetestete Hotspots, Guardrail-Verstöße) sowie Health-, Guard- und Contract-Scores als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"refresh": map[string]any{
					"type":        "boolean",
					"description": "Optional: true erzwingt vor dem Sweep einen frischen Graph-Rebuild (Standard: false).",
				},
			},
		},
	},
	{
		Info: ToolInfo{
			Name:        "zenit_graph_callchain",
			Category:    "Code-Graph",
			Description: "Verfolgt bis zu N kürzeste und alternative Call-Chains zwischen zwei Dateien, Symbolen oder Routen im Code Knowledge Graph inkl. Mermaid-Diagramm als JSON.",
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"from": map[string]any{
					"type":        "string",
					"description": "Startknoten (Datei, Symbol, Paket oder Route).",
				},
				"to": map[string]any{
					"type":        "string",
					"description": "Zielknoten (Datei, Symbol, Paket oder Route).",
				},
				"maxPaths": map[string]any{
					"type":        "integer",
					"description": "Optionale maximale Anzahl alternativer Pfade (1–5, Standard: 3).",
				},
				"maxHops": map[string]any{
					"type":        "integer",
					"description": "Optionale maximale Hop-Tiefe pro Pfad (1–10, Standard: 6).",
				},
			},
			"required": []string{"from", "to"},
		},
	},
}

func init() {
	toolCatalog = append(toolCatalog, graphV5Tools()...)
	toolCatalog = append(toolCatalog, subagentTools()...)
	toolCatalog = append(toolCatalog, forgeTools()...)
	toolCatalog = append(toolCatalog, forgeSyncTools()...)
	toolCatalog = append(toolCatalog, gitClientTools()...)
}

// Catalog returns metadata for all 68 native Zenit Ops MCP tools.
func Catalog() []ToolInfo {
	out := make([]ToolInfo, len(toolCatalog))
	for i, def := range toolCatalog {
		out[i] = def.Info
	}
	return out
}

// BuildInfo builds copy-paste-ready MCP client connection info and configuration snippets
// for Antigravity, Claude Code, Codex, Gemini CLI, and Cursor.
func BuildInfo(binaryPath, workspacePath string) Info {
	cmd := strings.TrimSpace(binaryPath)
	if cmd == "" {
		cmd = serverName
	}

	wsPath := strings.TrimSpace(workspacePath)
	if wsPath != "" {
		wsPath = filepath.Clean(wsPath)
	}

	args := []string{"mcp"}
	if wsPath != "" {
		args = append(args, "--workspace", wsPath)
	}

	jsonSnippet := buildJSONServersSnippet(cmd, args)
	claudeCLI := buildClaudeCLICommand(cmd, args)
	codexTOML := buildCodexTOMLSnippet(cmd, args)

	snippets := map[string]string{
		"antigravity": jsonSnippet,
		"claude-code": fmt.Sprintf("# CLI:\n%s\n\n# JSON (.mcp.json):\n%s", claudeCLI, jsonSnippet),
		"codex":       codexTOML,
		"gemini-cli":  jsonSnippet,
		"cursor":      jsonSnippet,
	}

	return Info{
		Command:       cmd,
		Args:          args,
		WorkspacePath: wsPath,
		Tools:         Catalog(),
		Snippets:      snippets,
	}
}

func buildJSONServersSnippet(cmd string, args []string) string {
	payload := struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}{
		MCPServers: map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		}{
			serverName: {
				Command: cmd,
				Args:    args,
			},
		},
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func buildClaudeCLICommand(cmd string, args []string) string {
	parts := make([]string, 0, 6+len(args))
	parts = append(parts, "claude", "mcp", "add", serverName, "--", shellQuoteArg(cmd))
	for _, a := range args {
		parts = append(parts, shellQuoteArg(a))
	}
	return strings.Join(parts, " ")
}

func buildCodexTOMLSnippet(cmd string, args []string) string {
	quotedArgs := make([]string, len(args))
	for i, a := range args {
		quotedArgs[i] = strconv.Quote(a)
	}
	var sb strings.Builder
	sb.WriteString("[mcp_servers.zenit-ops]\n")
	fmt.Fprintf(&sb, "command = %s\n", strconv.Quote(cmd))
	fmt.Fprintf(&sb, "args = [%s]", strings.Join(quotedArgs, ", "))
	return sb.String()
}

func shellQuoteArg(s string) string {
	if s == "" {
		return `""`
	}
	needsQuote := false
	for _, r := range s {
		if unicode.IsSpace(r) || strings.ContainsRune(`"'$`+"`\\&|;<>()*?![]{}", r) {
			needsQuote = true
			break
		}
	}
	if !needsQuote {
		return s
	}
	return strconv.Quote(s)
}

// NewServer initializes a native MCP Server connected to Zenit Ops's local stores.
func NewServer(opts Options) (*Server, error) {
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		defDir, err := config.DefaultDataDir()
		if err != nil {
			return nil, fmt.Errorf("resolve default data dir: %w", err)
		}
		dataDir = defDir
	}
	dataDir = filepath.Clean(expandHomePath(dataDir))

	wsPath := strings.TrimSpace(opts.WorkspacePath)
	if wsPath != "" {
		expanded := expandHomePath(wsPath)
		if abs, err := filepath.Abs(expanded); err == nil {
			wsPath = filepath.Clean(abs)
		} else {
			wsPath = filepath.Clean(expanded)
		}
		if isProtectedPath(wsPath) {
			return nil, config.ErrProtectedPath
		}
	}

	wsID := strings.TrimSpace(opts.WorkspaceID)
	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		return nil, fmt.Errorf("open config store: %w", err)
	}

	if wsID == "" && wsPath != "" {
		wsID = matchWorkspaceIDByPath(cfgStore, wsPath)
	}
	if wsID != "" && wsPath == "" {
		if ws, ok := cfgStore.GetWorkspace(wsID); ok && strings.TrimSpace(ws.Path) != "" {
			candidate := filepath.Clean(ws.Path)
			if !isProtectedPath(candidate) {
				wsPath = candidate
			}
		}
	}
	if wsPath == "" {
		if cwd, cwdErr := os.Getwd(); cwdErr == nil && !isProtectedPath(cwd) {
			wsPath = filepath.Clean(cwd)
			if wsID == "" {
				wsID = matchWorkspaceIDByPath(cfgStore, wsPath)
			}
		}
	}
	if wsID == "" {
		wsID = fallbackWorkspaceID(wsPath)
	}

	memStore, err := memory.NewStore(dataDir)
	if err != nil {
		return nil, fmt.Errorf("open memory store: %w", err)
	}
	handoffStore, err := handoff.NewStore(dataDir)
	if err != nil {
		return nil, fmt.Errorf("open handoff store: %w", err)
	}
	taskStore, err := tasks.NewStore(dataDir)
	if err != nil {
		return nil, fmt.Errorf("open task store: %w", err)
	}

	ver := strings.TrimSpace(opts.Version)
	if ver == "" {
		ver = "dev"
	}

	return &Server{
		dataDir:       dataDir,
		workspacePath: wsPath,
		workspaceID:   wsID,
		version:       ver,
		memStore:      memStore,
		handoffStore:  handoffStore,
		taskStore:     taskStore,
		browser:       browser.NewManager(dataDir),
	}, nil
}

// Close releases resources held by the MCP server, including any lazily-launched headless browser.
func (s *Server) Close() error {
	if s == nil || s.browser == nil {
		return nil
	}
	return s.browser.Close()
}

// WorkspaceID returns the resolved workspace identifier used for store queries.
func (s *Server) WorkspaceID() string {
	return s.workspaceID
}

// WorkspacePath returns the resolved workspace root path.
func (s *Server) WorkspacePath() string {
	return s.workspacePath
}

// --- JSON-RPC 2.0 / MCP Wire Types ---

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type initializeResult struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    serverCapabilities `json:"capabilities"`
	ServerInfo      serverInfo         `json:"serverInfo"`
}

type serverCapabilities struct {
	Tools struct{} `json:"tools"`
}

type serverInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type toolsListResult struct {
	Tools []mcpTool `json:"tools"`
}

type callToolParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type callToolResult struct {
	Content []toolContent `json:"content"`
	IsError bool          `json:"isError"`
}

// ServeStdio reads newline-delimited JSON-RPC 2.0 requests from r and writes single-line
// JSON-RPC 2.0 responses to w until r reaches EOF or ctx is canceled.
func (s *Server) ServeStdio(ctx context.Context, r io.Reader, w io.Writer) error {
	if r == nil {
		return errors.New("input reader is required")
	}
	if w == nil {
		return errors.New("output writer is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if s.browser != nil {
		defer func() {
			_ = s.browser.Close()
		}()
	}

	type scanResult struct {
		line string
		err  error
		eof  bool
	}

	lines := make(chan scanResult, 1)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 0, 64*1024), maxScanToken)
		for scanner.Scan() {
			lines <- scanResult{line: scanner.Text()}
		}
		if err := scanner.Err(); err != nil {
			lines <- scanResult{err: err}
			return
		}
		lines <- scanResult{eof: true}
	}()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case item, ok := <-lines:
			if !ok || item.eof {
				return nil
			}
			if item.err != nil {
				return fmt.Errorf("read stdio: %w", item.err)
			}
			trimmed := strings.TrimSpace(item.line)
			if trimmed == "" {
				continue
			}

			resp := s.handleRawMessage(ctx, []byte(trimmed))
			if resp == nil {
				continue
			}
			if err := writeRPCResponse(w, resp); err != nil {
				return fmt.Errorf("write stdio response: %w", err)
			}
		}
	}
}

func writeRPCResponse(w io.Writer, resp *rpcResponse) error {
	raw, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	_, err = w.Write(raw)
	return err
}

func (s *Server) handleRawMessage(ctx context.Context, raw []byte) *rpcResponse {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error: &rpcError{
				Code:    errCodeParseError,
				Message: fmt.Sprintf("Parse error: %v", err),
			},
		}
	}

	isNotification := isMissingID(req.ID)
	method := strings.TrimSpace(req.Method)
	if method == "" {
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Error: &rpcError{
				Code:    errCodeInvalidRequest,
				Message: "Invalid Request: method is required",
			},
		}
	}

	switch method {
	case "initialize":
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Result: initializeResult{
				ProtocolVersion: protocolVersion,
				Capabilities:    serverCapabilities{},
				ServerInfo: serverInfo{
					Name:    serverName,
					Version: s.version,
				},
			},
		}

	case "notifications/initialized", "initialized":
		// MCP client notification after initialize; never reply when no id is present.
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Result:  struct{}{},
		}

	case "ping":
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Result:  struct{}{},
		}

	case "tools/list":
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Result:  s.buildToolsList(),
		}

	case "tools/call":
		if isNotification {
			return nil
		}
		var params callToolParams
		if len(bytes.TrimSpace(req.Params)) == 0 {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      normalizeID(req.ID),
				Error: &rpcError{
					Code:    errCodeInvalidParams,
					Message: "Invalid params: tool name is required",
				},
			}
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      normalizeID(req.ID),
				Error: &rpcError{
					Code:    errCodeInvalidParams,
					Message: fmt.Sprintf("Invalid params: %v", err),
				},
			}
		}
		if strings.TrimSpace(params.Name) == "" {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      normalizeID(req.ID),
				Error: &rpcError{
					Code:    errCodeInvalidParams,
					Message: "Invalid params: tool name is required",
				},
			}
		}
		result := s.dispatchTool(ctx, strings.TrimSpace(params.Name), params.Arguments)
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Result:  result,
		}

	default:
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      normalizeID(req.ID),
			Error: &rpcError{
				Code:    errCodeMethodNotFound,
				Message: fmt.Sprintf("Method not found: %s", method),
			},
		}
	}
}

func (s *Server) buildToolsList() toolsListResult {
	tools := make([]mcpTool, len(toolCatalog))
	for i, def := range toolCatalog {
		tools[i] = mcpTool{
			Name:        def.Info.Name,
			Description: def.Info.Description,
			InputSchema: def.InputSchema,
		}
	}
	return toolsListResult{Tools: tools}
}

func (s *Server) dispatchTool(ctx context.Context, name string, rawArgs json.RawMessage) callToolResult {
	switch name {
	case "zenit_graph_query":
		return s.toolGraphQuery(rawArgs)
	case "zenit_graph_path":
		return s.toolGraphPath(rawArgs)
	case "zenit_graph_explain":
		return s.toolGraphExplain(rawArgs)
	case "zenit_graph_report":
		return s.toolGraphReport(rawArgs)
	case "zenit_memory_search":
		return s.toolMemorySearch(rawArgs)
	case "zenit_memory_save":
		return s.toolMemorySave(rawArgs)
	case "zenit_handoff_latest":
		return s.toolHandoffLatest()
	case "zenit_tasks_list":
		return s.toolTasksList(rawArgs)
	case "zenit_task_update":
		return s.toolTaskUpdate(rawArgs)
	case "zenit_browser_navigate":
		return s.toolBrowserNavigate(ctx, rawArgs)
	case "zenit_browser_dom":
		return s.toolBrowserDOM(ctx, rawArgs)
	case "zenit_browser_click":
		return s.toolBrowserClick(ctx, rawArgs)
	case "zenit_browser_type":
		return s.toolBrowserType(ctx, rawArgs)
	case "zenit_browser_eval":
		return s.toolBrowserEval(ctx, rawArgs)
	case "zenit_browser_screenshot":
		return s.toolBrowserScreenshot(ctx, rawArgs)
	case "zenit_browser_console":
		return s.toolBrowserConsole(rawArgs)
	case "zenit_browser_test":
		return s.toolBrowserTest(ctx, rawArgs)
	case "zenit_env_analyze":
		return s.toolEnvAnalyze(rawArgs)
	case "zenit_env_status":
		return s.toolEnvStatus(rawArgs)
	case "zenit_migrate_agent":
		return s.toolMigrateAgent(rawArgs)
	case "zenit_service_list":
		return s.toolServiceList(ctx, rawArgs)
	case "zenit_service_logs":
		return s.toolServiceLogs(ctx, rawArgs)
	case "zenit_worktree_list":
		return s.toolWorktreeList(ctx, rawArgs)
	case "zenit_worktree_create":
		return s.toolWorktreeCreate(ctx, rawArgs)
	case "zenit_env_check":
		return s.toolEnvCheck(rawArgs)
	case "zenit_api_routes":
		return s.toolAPIRoutes(rawArgs)
	case "zenit_api_request":
		return s.toolAPIRequest(ctx, rawArgs)
	case "zenit_browser_audit":
		return s.toolBrowserAudit(ctx, rawArgs)
	case "zenit_graph_impact":
		return s.toolGraphImpact(rawArgs)
	case "zenit_graph_diff_impact":
		return s.toolGraphDiffImpact(rawArgs)
	case "zenit_graph_context_pack":
		return s.toolGraphContextPack(rawArgs)
	case "zenit_graph_analytics":
		return s.toolGraphAnalytics(rawArgs)
	case "zenit_graph_symbol":
		return s.toolGraphSymbol(rawArgs)
	case "zenit_graph_hotspots":
		return s.toolGraphHotspots(rawArgs)
	case "zenit_graph_subgraph":
		return s.toolGraphSubgraph(rawArgs)
	case "zenit_graph_arch_check":
		return s.toolGraphArchCheck(rawArgs)
	case "zenit_graph_communities":
		return s.toolGraphCommunities(rawArgs)
	case "zenit_graph_history":
		return s.toolGraphHistory(rawArgs)
	case "zenit_graph_export":
		return s.toolGraphExport(rawArgs)
	case "zenit_graph_gql":
		return s.toolGraphGQL(rawArgs)
	case "zenit_graph_contracts":
		return s.toolGraphContracts(rawArgs)
	case "zenit_graph_plan":
		return s.toolGraphPlan(rawArgs)
	case "zenit_graph_alerts":
		return s.toolGraphAlerts(rawArgs)
	case "zenit_graph_callchain":
		return s.toolGraphCallchain(rawArgs)
	case "zenit_graph_similar":
		return s.toolGraphSimilar(rawArgs)
	case "zenit_graph_git_diff":
		return s.toolGraphGitDiff(rawArgs)
	case "zenit_graph_refactor_preview":
		return s.toolGraphRefactorPreview(rawArgs)
	case "zenit_graph_benchmark":
		return s.toolGraphBenchmark(rawArgs)
	case "zenit_graph_brief":
		return s.toolGraphBrief(rawArgs)
	case "zenit_agents_list":
		return s.toolAgentsList()
	case "zenit_subagent_spawn":
		return s.toolSubagentSpawn(ctx, rawArgs)
	case "zenit_subagent_status":
		return s.toolSubagentStatus(ctx, rawArgs)
	case "zenit_subagent_result":
		return s.toolSubagentResult(ctx, rawArgs)
	case "zenit_subagent_cancel":
		return s.toolSubagentCancel(ctx, rawArgs)
	case "zenit_pipeline_start":
		return s.toolPipelineStart(ctx, rawArgs)
	default:
		if res, ok := s.callForgeTool(ctx, name, rawArgs); ok {
			return res
		}
		if res, ok := s.callForgeSyncTool(ctx, name, rawArgs); ok {
			return res
		}
		if res, ok := s.callGitClientTool(ctx, name, rawArgs); ok {
			return res
		}
		return toolError(fmt.Sprintf("Unbekanntes Tool: %s", name))
	}
}

// --- Tool Implementations ---

func (s *Server) toolGraphQuery(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Query    string `json:"query"`
		MaxNodes int    `json:"maxNodes"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_query: %v", err))
	}
	query := strings.TrimSpace(args.Query)
	if query == "" {
		return toolError("Parameter 'query' ist erforderlich.")
	}
	if s.workspacePath == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}

	g, err := codegraph.LoadOrBuild(s.workspacePath)
	if err != nil {
		return toolError(fmt.Sprintf("Code-Graph konnte nicht geladen werden: %v", err))
	}

	maxNodes := args.MaxNodes
	if maxNodes <= 0 {
		maxNodes = 20
	}
	res := codegraph.Query(g, query, maxNodes)
	if len(res.MatchedNodes) == 0 {
		return toolSuccess(fmt.Sprintf("Keine passenden Knoten im Code Knowledge Graph für %q gefunden (%d Knoten im Graph).", query, g.NodeCount))
	}

	var sb strings.Builder
	if strings.TrimSpace(res.ContextSnippet) != "" {
		sb.WriteString(res.ContextSnippet)
	} else {
		fmt.Fprintf(&sb, "Graph-Query %q (%d Knoten, %d Kanten):\n", res.Query, len(res.MatchedNodes), len(res.RelatedEdges))
		for _, n := range res.MatchedNodes {
			fmt.Fprintf(&sb, "- `%s` [%s | %s | deg=%d]\n", n.ID, n.Kind, n.Subsystem, n.Degree)
		}
		if len(res.RelatedEdges) > 0 {
			sb.WriteString("Kanten:\n")
			for _, e := range res.RelatedEdges {
				fmt.Fprintf(&sb, "- `%s` --%s (%s)--> `%s`\n", e.From, e.Relation, e.Confidence, e.To)
			}
		}
	}
	return toolSuccess(strings.TrimSpace(sb.String()))
}

func (s *Server) toolGraphPath(rawArgs json.RawMessage) callToolResult {
	var args struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_path: %v", err))
	}
	from := strings.TrimSpace(args.From)
	to := strings.TrimSpace(args.To)
	if from == "" || to == "" {
		return toolError("Parameter 'from' und 'to' sind erforderlich.")
	}
	if s.workspacePath == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}

	g, err := codegraph.LoadOrBuild(s.workspacePath)
	if err != nil {
		return toolError(fmt.Sprintf("Code-Graph konnte nicht geladen werden: %v", err))
	}

	res := codegraph.TracePath(g, from, to)
	if !res.Found {
		return toolSuccess(fmt.Sprintf("Kein Abhängigkeitspfad zwischen %q und %q im Code Knowledge Graph gefunden.", from, to))
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Abhängigkeitspfad: `%s` -> `%s` (%d Hop(s))\n", res.From, res.To, res.Hops)
	for i, n := range res.Nodes {
		fmt.Fprintf(&sb, "%d. `%s` [%s | Subsystem: %s | deg=%d]\n", i+1, n.ID, n.Kind, n.Subsystem, n.Degree)
		if i < len(res.Edges) {
			e := res.Edges[i]
			fmt.Fprintf(&sb, "   `%s` --%s (%s)--> `%s`\n", e.From, e.Relation, e.Confidence, e.To)
		}
	}
	return toolSuccess(strings.TrimSpace(sb.String()))
}

func (s *Server) toolGraphExplain(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Node string `json:"node"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_explain: %v", err))
	}
	nodeQuery := strings.TrimSpace(args.Node)
	if nodeQuery == "" {
		return toolError("Parameter 'node' ist erforderlich.")
	}
	if s.workspacePath == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}

	g, err := codegraph.LoadOrBuild(s.workspacePath)
	if err != nil {
		return toolError(fmt.Sprintf("Code-Graph konnte nicht geladen werden: %v", err))
	}

	exp, ok := codegraph.Explain(g, nodeQuery)
	if !ok {
		return toolError(fmt.Sprintf("Knoten %q wurde im Code Knowledge Graph nicht gefunden.", nodeQuery))
	}

	var sb strings.Builder
	n := exp.Node
	fmt.Fprintf(&sb, "# Knoten: `%s`\n", n.ID)
	fmt.Fprintf(&sb, "- **Label:** %s\n", n.Label)
	fmt.Fprintf(&sb, "- **Typ:** `%s` | **Subsystem:** `%s`", n.Kind, n.Subsystem)
	if n.Language != "" {
		fmt.Fprintf(&sb, " | **Sprache:** `%s`", n.Language)
	}
	sb.WriteByte('\n')
	if n.File != "" {
		if n.Line > 0 {
			fmt.Fprintf(&sb, "- **Datei:** `%s:%d`\n", n.File, n.Line)
		} else {
			fmt.Fprintf(&sb, "- **Datei:** `%s`\n", n.File)
		}
	}
	fmt.Fprintf(&sb, "- **Grad:** in=%d, out=%d, gesamt=%d\n", n.InDegree, n.OutDegree, n.Degree)
	if len(n.Symbols) > 0 {
		limit := min(15, len(n.Symbols))
		fmt.Fprintf(&sb, "- **Symbole:** %s\n", strings.Join(n.Symbols[:limit], ", "))
	}

	sb.WriteString("\n## Eingehende Kanten\n")
	if len(exp.Incoming) == 0 {
		sb.WriteString("_Keine eingehenden Kanten._\n")
	} else {
		for _, e := range exp.Incoming {
			fmt.Fprintf(&sb, "- `%s` --%s (%s)--> `%s`\n", e.From, e.Relation, e.Confidence, e.To)
		}
	}

	sb.WriteString("\n## Ausgehende Kanten\n")
	if len(exp.Outgoing) == 0 {
		sb.WriteString("_Keine ausgehenden Kanten._\n")
	} else {
		for _, e := range exp.Outgoing {
			fmt.Fprintf(&sb, "- `%s` --%s (%s)--> `%s`\n", e.From, e.Relation, e.Confidence, e.To)
		}
	}

	sb.WriteString("\n## Direkte Nachbarn\n")
	if len(exp.Neighbors) == 0 {
		sb.WriteString("_Keine direkten Nachbarn._\n")
	} else {
		for _, nb := range exp.Neighbors {
			fmt.Fprintf(&sb, "- `%s` [%s | %s | deg=%d]\n", nb.ID, nb.Kind, nb.Subsystem, nb.Degree)
		}
	}

	return toolSuccess(strings.TrimSpace(sb.String()))
}

func (s *Server) toolGraphReport(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Refresh bool `json:"refresh"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_report: %v", err))
	}
	if s.workspacePath == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}

	var (
		g   *codegraph.CodeGraphSummary
		err error
	)
	if args.Refresh {
		g, err = codegraph.BuildGraph(s.workspacePath)
		if err == nil {
			_, _, err = codegraph.WriteArtifacts(s.workspacePath, g)
		}
	} else {
		g, err = codegraph.LoadOrBuild(s.workspacePath)
	}
	if err != nil {
		return toolError(fmt.Sprintf("Code-Graph-Bericht konnte nicht erstellt werden: %v", err))
	}

	var sb strings.Builder
	sb.WriteString("# Code Knowledge Graph Report\n\n")
	fmt.Fprintf(&sb, "- **Workspace:** `%s` (`%s`)\n", s.workspaceID, g.RootPath)
	fmt.Fprintf(&sb, "- **Dateien:** %d | **Knoten:** %d | **Kanten:** %d | **Subsysteme:** %d\n",
		g.FileCount, g.NodeCount, g.EdgeCount, g.SubsystemCount)
	if g.EstimatedTokenSavings != "" {
		fmt.Fprintf(&sb, "- **Geschätzte Token-Ersparnis:** %s\n", g.EstimatedTokenSavings)
	}
	if !g.GeneratedAt.IsZero() {
		fmt.Fprintf(&sb, "- **Stand:** `%s`\n", g.GeneratedAt.UTC().Format(time.RFC3339))
	}

	if len(g.Languages) > 0 {
		langs := make([]string, 0, len(g.Languages))
		for l := range g.Languages {
			langs = append(langs, l)
		}
		sort.Slice(langs, func(i, j int) bool {
			if g.Languages[langs[i]] != g.Languages[langs[j]] {
				return g.Languages[langs[i]] > g.Languages[langs[j]]
			}
			return langs[i] < langs[j]
		})
		parts := make([]string, 0, len(langs))
		for _, l := range langs {
			parts = append(parts, fmt.Sprintf("%s (%d)", l, g.Languages[l]))
		}
		fmt.Fprintf(&sb, "- **Sprachen:** %s\n", strings.Join(parts, ", "))
	}

	sb.WriteString("\n## God Nodes (Zentrale Architektur-Hubs)\n")
	if len(g.GodNodes) == 0 {
		sb.WriteString("_Keine God Nodes vorhanden._\n")
	} else {
		for i, n := range g.GodNodes {
			if len(n.Symbols) > 0 {
				limit := min(5, len(n.Symbols))
				fmt.Fprintf(&sb, "%d. `%s` [%s | %s | in=%d out=%d deg=%d] — Symbole: %s\n",
					i+1, n.ID, n.Kind, n.Subsystem, n.InDegree, n.OutDegree, n.Degree, strings.Join(n.Symbols[:limit], ", "))
			} else {
				fmt.Fprintf(&sb, "%d. `%s` [%s | %s | in=%d out=%d deg=%d]\n",
					i+1, n.ID, n.Kind, n.Subsystem, n.InDegree, n.OutDegree, n.Degree)
			}
		}
	}

	sb.WriteString("\n## Subsysteme\n")
	if len(g.Subsystems) == 0 {
		sb.WriteString("_Keine Subsysteme vorhanden._\n")
	} else {
		for _, sub := range g.Subsystems {
			if len(sub.TopNodes) > 0 {
				limit := min(3, len(sub.TopNodes))
				fmt.Fprintf(&sb, "- `%s`: %d Knoten, %d Kanten (Top: %s)\n",
					sub.Name, sub.NodeCount, sub.EdgeCount, strings.Join(sub.TopNodes[:limit], ", "))
			} else {
				fmt.Fprintf(&sb, "- `%s`: %d Knoten, %d Kanten\n", sub.Name, sub.NodeCount, sub.EdgeCount)
			}
		}
	}

	return toolSuccess(strings.TrimSpace(sb.String()))
}

func (s *Server) toolMemorySearch(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Query string `json:"query"`
		Type  string `json:"type"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_memory_search: %v", err))
	}

	filterType := strings.ToLower(strings.TrimSpace(args.Type))
	if filterType != "" && !memory.ValidEntryType(memory.EntryType(filterType)) {
		return toolError(fmt.Sprintf("Ungültiger Memory-Typ %q (erlaubt: adr, convention, gotcha, api_contract, infra, snippet).", args.Type))
	}

	entries := s.memStore.Search(s.workspaceID, args.Query, filterType)
	if len(entries) == 0 {
		return toolSuccess(fmt.Sprintf("Keine Einträge im Langzeit-Speicher für Workspace `%s` gefunden.", s.workspaceID))
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "# Langzeit-Speicher (%d Treffer)\n", len(entries))
	for _, e := range entries {
		pinMarker := ""
		if e.Pinned {
			pinMarker = " [PINNED]"
		}
		fmt.Fprintf(&sb, "\n## [%s]%s %s (`%s`)\n", strings.ToUpper(string(e.Type)), pinMarker, e.Title, e.ID)
		if len(e.Tags) > 0 {
			fmt.Fprintf(&sb, "- **Tags:** %s\n", strings.Join(e.Tags, ", "))
		}
		if !e.UpdatedAt.IsZero() {
			fmt.Fprintf(&sb, "- **Aktualisiert:** `%s`\n", e.UpdatedAt.UTC().Format(time.RFC3339))
		}
		sb.WriteString(e.Content)
		sb.WriteByte('\n')
	}

	return toolSuccess(strings.TrimSpace(sb.String()))
}

func (s *Server) toolMemorySave(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Type    string   `json:"type"`
		Title   string   `json:"title"`
		Content string   `json:"content"`
		Tags    []string `json:"tags"`
		Pinned  bool     `json:"pinned"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_memory_save: %v", err))
	}

	rawType := strings.ToLower(strings.TrimSpace(args.Type))
	if rawType == "" {
		return toolError("Parameter 'type' ist erforderlich (adr, convention, gotcha, api_contract, infra, snippet).")
	}
	entryType := memory.EntryType(rawType)
	if !memory.ValidEntryType(entryType) {
		return toolError(fmt.Sprintf("Ungültiger Memory-Typ %q (erlaubt: adr, convention, gotcha, api_contract, infra, snippet).", args.Type))
	}

	title := strings.TrimSpace(args.Title)
	if title == "" {
		return toolError("Parameter 'title' ist erforderlich.")
	}
	content := strings.TrimSpace(args.Content)
	if content == "" {
		return toolError("Parameter 'content' ist erforderlich.")
	}

	created, err := s.memStore.Create(s.workspaceID, memory.Entry{
		Type:    entryType,
		Title:   title,
		Content: content,
		Tags:    args.Tags,
		Pinned:  args.Pinned,
		Source:  "mcp",
	})
	if err != nil {
		return toolError(fmt.Sprintf("Memory-Eintrag konnte nicht gespeichert werden: %v", err))
	}

	syncedPath := ""
	if s.workspacePath != "" && !isProtectedPath(s.workspacePath) {
		if err := s.memStore.SyncToMarkdown(s.workspaceID, s.workspacePath); err != nil {
			return toolError(fmt.Sprintf("Eintrag gespeichert (%s), aber Sync nach .agent/memory.md fehlgeschlagen: %v", created.ID, err))
		}
		syncedPath = config.MemoryFilePath(s.workspacePath)
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Langzeit-Speicher aktualisiert:\n")
	fmt.Fprintf(&sb, "- **ID:** `%s`\n", created.ID)
	fmt.Fprintf(&sb, "- **Typ:** `%s`\n", created.Type)
	fmt.Fprintf(&sb, "- **Titel:** %s\n", created.Title)
	fmt.Fprintf(&sb, "- **Pinned:** %t\n", created.Pinned)
	if len(created.Tags) > 0 {
		fmt.Fprintf(&sb, "- **Tags:** %s\n", strings.Join(created.Tags, ", "))
	}
	if syncedPath != "" {
		fmt.Fprintf(&sb, "- **Synchronisiert:** `%s`\n", syncedPath)
	}
	return toolSuccess(strings.TrimSpace(sb.String()))
}

func (s *Server) toolHandoffLatest() callToolResult {
	if rec, ok := s.handoffStore.Latest(s.workspaceID); ok {
		if strings.TrimSpace(rec.Markdown) != "" {
			return toolSuccess(strings.TrimSpace(rec.Markdown))
		}
		if strings.TrimSpace(rec.ResumePrompt) != "" {
			return toolSuccess(strings.TrimSpace(rec.ResumePrompt))
		}
		return toolSuccess(fmt.Sprintf("# Session-Handoff: %s\n\n%s", rec.Title, rec.Summary))
	}

	// Fallback: check <workspacePath>/.agent/HANDOFF.md (with graceful legacy .agents/HANDOFF.md fallback)
	if s.workspacePath != "" && !isProtectedPath(s.workspacePath) {
		for _, handoffPath := range []string{
			filepath.Join(s.workspacePath, ".agent", "HANDOFF.md"),
			filepath.Join(s.workspacePath, ".agents", "HANDOFF.md"),
		} {
			if isProtectedPath(handoffPath) {
				continue
			}
			if raw, err := os.ReadFile(handoffPath); err == nil {
				if content := strings.TrimSpace(string(raw)); content != "" {
					return toolSuccess(content)
				}
			}
		}
	}

	return toolSuccess(fmt.Sprintf("Kein Session-Handoff für Workspace `%s` vorhanden.", s.workspaceID))
}

func (s *Server) toolTasksList(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Status string `json:"status"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_tasks_list: %v", err))
	}

	filterStatus := strings.ToLower(strings.TrimSpace(args.Status))
	if filterStatus != "" && !isValidTaskStatus(filterStatus) {
		return toolError(fmt.Sprintf("Ungültiger Task-Status %q (erlaubt: backlog, in_progress, review, done).", args.Status))
	}

	all := s.taskStore.List(s.workspaceID)
	filtered := make([]tasks.Task, 0, len(all))
	for _, t := range all {
		if filterStatus != "" && string(t.Status) != filterStatus {
			continue
		}
		filtered = append(filtered, t)
	}

	if len(filtered) == 0 {
		if filterStatus != "" {
			return toolSuccess(fmt.Sprintf("Keine Aufgaben mit Status `%s` im Workspace `%s` gefunden.", filterStatus, s.workspaceID))
		}
		return toolSuccess(fmt.Sprintf("Keine Aufgaben im Task-Board für Workspace `%s` vorhanden.", s.workspaceID))
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "# Kanban-Task-Board (%d Aufgabe(n))\n", len(filtered))
	for _, t := range filtered {
		fmt.Fprintf(&sb, "\n- **`%s`** [%s | %s] **%s**", t.ID, t.Status, t.Priority, t.Title)
		if t.TargetLayer != "" {
			fmt.Fprintf(&sb, " (Layer: `%s`)", t.TargetLayer)
		}
		sb.WriteByte('\n')
		if len(t.Tags) > 0 {
			fmt.Fprintf(&sb, "  Tags: %s\n", strings.Join(t.Tags, ", "))
		}
		if strings.TrimSpace(t.Description) != "" {
			fmt.Fprintf(&sb, "  %s\n", strings.TrimSpace(t.Description))
		}
	}
	return toolSuccess(strings.TrimSpace(sb.String()))
}

func (s *Server) toolTaskUpdate(rawArgs json.RawMessage) callToolResult {
	var args struct {
		TaskID   string `json:"taskId"`
		Status   string `json:"status"`
		Priority string `json:"priority"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_task_update: %v", err))
	}

	taskID := strings.TrimSpace(args.TaskID)
	if taskID == "" {
		return toolError("Parameter 'taskId' ist erforderlich.")
	}

	var patch tasks.TaskPatch
	hasChange := false

	if stRaw := strings.ToLower(strings.TrimSpace(args.Status)); stRaw != "" {
		st := tasks.Status(stRaw)
		patch.Status = &st
		hasChange = true
	}
	if prRaw := strings.ToLower(strings.TrimSpace(args.Priority)); prRaw != "" {
		pr := tasks.Priority(prRaw)
		patch.Priority = &pr
		hasChange = true
	}
	if !hasChange {
		return toolError("Mindestens 'status' oder 'priority' muss angegeben werden.")
	}

	updated, err := s.taskStore.Update(s.workspaceID, taskID, patch)
	if err != nil {
		return toolError(fmt.Sprintf("Aufgabe konnte nicht aktualisiert werden: %v", err))
	}

	var sb strings.Builder
	sb.WriteString("Aufgabe aktualisiert:\n")
	fmt.Fprintf(&sb, "- **ID:** `%s`\n", updated.ID)
	fmt.Fprintf(&sb, "- **Titel:** %s\n", updated.Title)
	fmt.Fprintf(&sb, "- **Status:** `%s`\n", updated.Status)
	fmt.Fprintf(&sb, "- **Priorität:** `%s`\n", updated.Priority)
	fmt.Fprintf(&sb, "- **Aktualisiert:** `%s`\n", updated.UpdatedAt.UTC().Format(time.RFC3339))
	return toolSuccess(strings.TrimSpace(sb.String()))
}

// --- Browser & QA Tool Implementations ---

func (s *Server) toolBrowserNavigate(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		URL            string `json:"url"`
		ViewportWidth  int    `json:"viewportWidth"`
		ViewportHeight int    `json:"viewportHeight"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_navigate: %v", err))
	}

	targetURL := strings.TrimSpace(args.URL)
	if targetURL == "" {
		return toolError("Parameter 'url' ist erforderlich.")
	}
	if s.browser == nil {
		return toolError("Browser-Manager ist nicht initialisiert.")
	}
	if args.ViewportWidth < 0 || args.ViewportHeight < 0 {
		return toolError("Parameter 'viewportWidth' und 'viewportHeight' müssen positiv sein.")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	if args.ViewportWidth > 0 || args.ViewportHeight > 0 {
		st := s.browser.Status()
		w, h := args.ViewportWidth, args.ViewportHeight
		if w == 0 {
			w = st.ViewportWidth
			if w <= 0 {
				w = 1440
			}
		}
		if h == 0 {
			h = st.ViewportHeight
			if h <= 0 {
				h = 900
			}
		}
		if err := s.browser.SetViewport(ctx, w, h); err != nil {
			return toolError(fmt.Sprintf("Viewport konnte nicht gesetzt werden: %v", err))
		}
	}

	res, err := s.browser.Navigate(ctx, targetURL)
	if err != nil {
		return toolError(fmt.Sprintf("Navigation fehlgeschlagen: %v", err))
	}
	return toolSuccessJSON(res)
}

func (s *Server) toolBrowserDOM(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		MaxChars int `json:"maxChars"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_dom: %v", err))
	}
	if args.MaxChars < 0 {
		return toolError("Parameter 'maxChars' darf nicht negativ sein.")
	}
	if s.browser == nil {
		return toolError("Browser-Manager ist nicht initialisiert.")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	snap, err := s.browser.DOMSnapshot(ctx, args.MaxChars)
	if err != nil {
		return toolError(fmt.Sprintf("DOM-Snapshot fehlgeschlagen: %v", err))
	}
	return toolSuccessJSON(snap)
}

func (s *Server) toolBrowserClick(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Selector string `json:"selector"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_click: %v", err))
	}

	selector := strings.TrimSpace(args.Selector)
	if selector == "" {
		return toolError("Parameter 'selector' ist erforderlich.")
	}
	if s.browser == nil {
		return toolError("Browser-Manager ist nicht initialisiert.")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	desc, err := s.browser.Click(ctx, selector)
	if err != nil {
		return toolError(fmt.Sprintf("Klick fehlgeschlagen: %v", err))
	}
	st := s.browser.Status()
	return toolSuccessJSON(map[string]any{
		"clicked": desc,
		"url":     st.CurrentURL,
		"title":   st.Title,
	})
}

func (s *Server) toolBrowserType(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Selector string  `json:"selector"`
		Text     *string `json:"text"`
		Clear    *bool   `json:"clear"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_type: %v", err))
	}

	selector := strings.TrimSpace(args.Selector)
	if selector == "" {
		return toolError("Parameter 'selector' ist erforderlich.")
	}
	if args.Text == nil {
		return toolError("Parameter 'text' ist erforderlich.")
	}
	if s.browser == nil {
		return toolError("Browser-Manager ist nicht initialisiert.")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	clearFirst := true
	if args.Clear != nil {
		clearFirst = *args.Clear
	}

	if err := s.browser.Type(ctx, selector, *args.Text, clearFirst); err != nil {
		return toolError(fmt.Sprintf("Texteingabe fehlgeschlagen: %v", err))
	}
	return toolSuccessJSON(map[string]any{
		"ok":       true,
		"selector": selector,
		"text":     *args.Text,
		"clear":    clearFirst,
	})
}

func (s *Server) toolBrowserEval(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Expression string `json:"expression"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_eval: %v", err))
	}

	expr := strings.TrimSpace(args.Expression)
	if expr == "" {
		return toolError("Parameter 'expression' ist erforderlich.")
	}
	if s.browser == nil {
		return toolError("Browser-Manager ist nicht initialisiert.")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	val, err := s.browser.Eval(ctx, expr)
	if err != nil {
		return toolError(fmt.Sprintf("JavaScript-Auswertung fehlgeschlagen: %v", err))
	}
	return toolSuccessJSON(val)
}

func (s *Server) toolBrowserScreenshot(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		FullPage bool `json:"fullPage"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_screenshot: %v", err))
	}
	if s.browser == nil {
		return toolError("Browser-Manager ist nicht initialisiert.")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	pngBytes, savedPath, dataURL, err := s.browser.Screenshot(ctx, args.FullPage)
	if err != nil {
		return toolError(fmt.Sprintf("Screenshot fehlgeschlagen: %v", err))
	}
	st := s.browser.Status()
	payload := map[string]any{
		"path":           savedPath,
		"bytes":          len(pngBytes),
		"url":            st.CurrentURL,
		"title":          st.Title,
		"fullPage":       args.FullPage,
		"viewportWidth":  st.ViewportWidth,
		"viewportHeight": st.ViewportHeight,
	}
	if savedPath == "" && len(dataURL) > 0 && len(dataURL) <= 8192 {
		payload["dataUrl"] = dataURL
	}
	return toolSuccessJSON(payload)
}

func (s *Server) toolBrowserConsole(rawArgs json.RawMessage) callToolResult {
	var args struct{}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_console: %v", err))
	}
	if s.browser == nil {
		return toolError("Browser-Manager ist nicht initialisiert.")
	}

	logs := s.browser.ConsoleLogs()
	netErrs := s.browser.NetworkErrors()
	consoleErrs := 0
	for _, entry := range logs {
		if entry.Level == "error" {
			consoleErrs++
		}
	}
	st := s.browser.Status()
	return toolSuccessJSON(map[string]any{
		"url":               st.CurrentURL,
		"consoleCount":      len(logs),
		"consoleErrorCount": consoleErrs,
		"networkErrorCount": len(netErrs),
		"consoleLogs":       logs,
		"networkErrors":     netErrs,
	})
}

type browserTestStepReport struct {
	Index         int    `json:"index"`
	Action        string `json:"action"`
	Target        string `json:"target,omitempty"`
	Value         string `json:"value,omitempty"`
	Passed        bool   `json:"passed"`
	Message       string `json:"message"`
	DurationMs    int64  `json:"durationMs"`
	HasScreenshot bool   `json:"hasScreenshot,omitempty"`
}

type browserTestReport struct {
	ID                  string                  `json:"id"`
	WorkspaceID         string                  `json:"workspaceId"`
	ScenarioName        string                  `json:"scenarioName"`
	BaseURL             string                  `json:"baseUrl"`
	Passed              bool                    `json:"passed"`
	TotalSteps          int                     `json:"totalSteps"`
	PassedSteps         int                     `json:"passedSteps"`
	FailedSteps         int                     `json:"failedSteps"`
	DurationSec         float64                 `json:"durationSec"`
	Steps               []browserTestStepReport `json:"steps"`
	ConsoleErrors       []browser.ConsoleEntry  `json:"consoleErrors"`
	NetworkErrors       []browser.NetworkError  `json:"networkErrors"`
	SavedScreenshots    []string                `json:"savedScreenshots"`
	FinalScreenshotPath string                  `json:"finalScreenshotPath,omitempty"`
	CreatedAt           time.Time               `json:"createdAt"`
}

func (s *Server) toolBrowserTest(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		URL    string             `json:"url"`
		Name   string             `json:"name"`
		Preset string             `json:"preset"`
		Steps  []browser.TestStep `json:"steps"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_browser_test: %v", err))
	}

	targetURL := strings.TrimSpace(args.URL)
	if targetURL == "" {
		return toolError("Parameter 'url' ist erforderlich.")
	}
	if s.browser == nil {
		return toolError("Browser-Manager ist nicht initialisiert.")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	preset := strings.ToLower(strings.TrimSpace(args.Preset))
	if preset != "" && len(args.Steps) > 0 {
		return toolError("Bitte entweder 'preset' oder benutzerdefinierte 'steps' angeben, nicht beides.")
	}

	var scenario browser.TestScenario
	if len(args.Steps) > 0 {
		name := strings.TrimSpace(args.Name)
		if name == "" {
			name = "Custom Browser E2E Test"
		}
		scenario = browser.TestScenario{
			Name:    name,
			BaseURL: targetURL,
			Steps:   args.Steps,
		}
	} else {
		if preset == "" {
			preset = "smoke"
		}
		sc, ok := resolvePresetScenario(targetURL, preset)
		if !ok {
			return toolError(fmt.Sprintf("Unbekanntes Browser-Test-Preset %q (erlaubt: smoke, responsive, ui).", args.Preset))
		}
		if customName := strings.TrimSpace(args.Name); customName != "" {
			sc.Name = customName
		}
		scenario = sc
	}

	screenshotsDir := ""
	if s.dataDir != "" {
		screenshotsDir = filepath.Join(s.dataDir, "screenshots")
	}
	beforeShots := listScreenshotFiles(screenshotsDir)

	runRes, err := s.browser.RunTest(ctx, s.workspaceID, scenario)
	if err != nil {
		return toolError(fmt.Sprintf("Browser-Test konnte nicht ausgeführt werden: %v", err))
	}

	savedShots := newScreenshotPaths(screenshotsDir, beforeShots)
	finalShotPath := ""
	if len(savedShots) > 0 {
		finalShotPath = savedShots[len(savedShots)-1]
	}

	steps := make([]browserTestStepReport, len(runRes.Steps))
	for i, st := range runRes.Steps {
		steps[i] = browserTestStepReport{
			Index:         st.Index,
			Action:        st.Action,
			Target:        st.Target,
			Value:         st.Value,
			Passed:        st.Passed,
			Message:       st.Message,
			DurationMs:    st.DurationMs,
			HasScreenshot: st.ScreenshotDataURL != "",
		}
	}

	consoleErrs := runRes.ConsoleErrors
	if consoleErrs == nil {
		consoleErrs = []browser.ConsoleEntry{}
	}
	netErrs := runRes.NetworkErrors
	if netErrs == nil {
		netErrs = []browser.NetworkError{}
	}

	report := browserTestReport{
		ID:                  runRes.ID,
		WorkspaceID:         runRes.WorkspaceID,
		ScenarioName:        runRes.ScenarioName,
		BaseURL:             runRes.BaseURL,
		Passed:              runRes.Passed,
		TotalSteps:          runRes.TotalSteps,
		PassedSteps:         runRes.PassedSteps,
		FailedSteps:         runRes.FailedSteps,
		DurationSec:         runRes.DurationSec,
		Steps:               steps,
		ConsoleErrors:       consoleErrs,
		NetworkErrors:       netErrs,
		SavedScreenshots:    savedShots,
		FinalScreenshotPath: finalShotPath,
		CreatedAt:           runRes.CreatedAt,
	}
	return toolSuccessJSON(report)
}

func resolvePresetScenario(baseURL, preset string) (browser.TestScenario, bool) {
	var wantID string
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "smoke", "smoke-zero-error":
		wantID = "smoke-zero-error"
	case "responsive", "responsive-desktop-mobile":
		wantID = "responsive-desktop-mobile"
	case "ui", "interactive-ui-health":
		wantID = "interactive-ui-health"
	default:
		return browser.TestScenario{}, false
	}

	for _, sc := range browser.PresetScenarios(baseURL) {
		if sc.ID == wantID {
			return sc, true
		}
	}
	return browser.TestScenario{}, false
}

func listScreenshotFiles(dir string) map[string]struct{} {
	existing := make(map[string]struct{})
	if dir == "" {
		return existing
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return existing
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			existing[entry.Name()] = struct{}{}
		}
	}
	return existing
}

func newScreenshotPaths(dir string, before map[string]struct{}) []string {
	if dir == "" {
		return []string{}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []string{}
	}
	names := make([]string, 0)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".png") {
			continue
		}
		if _, existed := before[name]; !existed {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	paths := make([]string, len(names))
	for i, name := range names {
		paths[i] = filepath.Join(dir, name)
	}
	return paths
}

// --- Helpers ---

func toolSuccess(text string) callToolResult {
	return callToolResult{
		Content: []toolContent{{Type: "text", Text: text}},
		IsError: false,
	}
}

func toolSuccessJSON(v any) callToolResult {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return toolError(fmt.Sprintf("JSON-Kodierung fehlgeschlagen: %v", err))
	}
	return toolSuccess(string(raw))
}

func toolError(message string) callToolResult {
	return callToolResult{
		Content: []toolContent{{Type: "text", Text: message}},
		IsError: true,
	}
}

func decodeToolArgs(raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	return json.Unmarshal(trimmed, dst)
}

func isMissingID(id json.RawMessage) bool {
	trimmed := bytes.TrimSpace(id)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

func normalizeID(id json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(id)
	if len(trimmed) == 0 {
		return json.RawMessage("null")
	}
	cp := make(json.RawMessage, len(trimmed))
	copy(cp, trimmed)
	return cp
}

func isValidTaskStatus(st string) bool {
	switch tasks.Status(st) {
	case tasks.StatusBacklog, tasks.StatusInProgress, tasks.StatusReview, tasks.StatusDone:
		return true
	default:
		return false
	}
}

func matchWorkspaceIDByPath(cfgStore *config.Store, cleanPath string) string {
	if cfgStore == nil || cleanPath == "" {
		return ""
	}
	for _, ws := range cfgStore.ListWorkspaces() {
		if filepath.Clean(ws.Path) == cleanPath {
			return ws.ID
		}
		for _, layer := range ws.Layers {
			lp := strings.TrimSpace(layer.Path)
			if lp == "" {
				continue
			}
			if !filepath.IsAbs(lp) {
				lp = filepath.Join(ws.Path, lp)
			}
			if filepath.Clean(lp) == cleanPath {
				return ws.ID
			}
		}
	}
	return ""
}

func fallbackWorkspaceID(workspacePath string) string {
	clean := filepath.Clean(strings.TrimSpace(workspacePath))
	base := filepath.Base(clean)
	if clean == "" || clean == "." || base == "" || base == "." || base == ".." || base == string(filepath.Separator) {
		return "local-workspace"
	}
	var sb strings.Builder
	for _, r := range strings.TrimSpace(base) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('-')
		}
	}
	slug := strings.Trim(sb.String(), "-_.")
	if slug == "" {
		return "local-workspace"
	}
	return "local-" + slug
}

func isProtectedPath(p string) bool {
	return config.IsProtectedPath(p)
}

func expandHomePath(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}
