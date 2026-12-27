package mcp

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
			Description: "Prüft den Live-Status eines lokalen Dev-Services oder einer lokalen Health-URL (Port-Check, HTTP-Status, Latenz, echte Daemon-/Datei-Logs & Diagnose-Infos) als JSON.",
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
					"description": "Optionale lokale HTTP/HTTPS Health-URL (localhost/127.0.0.1/::1) für einen direkten Live-Health-Check.",
				},
				"limit": map[string]any{
					"type":        "integer",
					"description": "Optionale maximale Anzahl zurückgegebener Log-Zeilen aus Daemon oder Log-Dateien (Standard: 100, max. 500).",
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
	toolCatalog = append(toolCatalog, wave2Tools()...)
	toolCatalog = append(toolCatalog, autopilotTools()...)
	toolCatalog = append(toolCatalog, environmentTools()...)
	toolCatalog = append(toolCatalog, k8sTools()...)
	toolCatalog = append(toolCatalog, selfDevTools()...)
}
