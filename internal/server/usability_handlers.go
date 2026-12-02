package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

// WorkflowTemplate defines a reusable developer playbook prompt for common daily tasks.
type WorkflowTemplate struct {
	ID                string `json:"id"`
	Title             string `json:"title"`
	Category          string `json:"category"` // feature, debug, review, refactor, architecture, handoff
	Mode              string `json:"mode"`
	RecommendedModel  string `json:"recommendedModel,omitempty"`
	RecommendedEffort string `json:"recommendedEffort,omitempty"`
	Description       string `json:"description"`
	Prompt            string `json:"prompt"`
}

func (s *Server) handlePreviewContext(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		Prompt  string                `json:"prompt"`
		Mode    string                `json:"mode"`
		LayerID string                `json:"layerId"`
		Context runner.ContextOptions `json:"context"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	layerID := strings.TrimSpace(body.LayerID)
	scopedWS := ws
	if layerID != "" {
		layer, found := findLayer(ws, layerID)
		if !found {
			writeErr(w, http.StatusNotFound, fmt.Sprintf("layer %q not found", layerID))
			return
		}
		scopedWS.Path = resolveWorkspaceLayerPath(ws.Path, layer.Path)
		layerID = layer.ID
	}

	breakdown := s.deps.Runner.PreviewContext(scopedWS, body.Mode, body.Prompt, layerID, body.Context)
	writeJSON(w, http.StatusOK, breakdown)
}

func (s *Server) handleAuditWorkspaceAll(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	report := codegraph.AuditWorkspace(ws)
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleOptimizeWorkspaceAll(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		InstallGitHook bool `json:"installGitHook"`
		RebuildGraph   bool `json:"rebuildGraph"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	report, err := codegraph.OptimizeWorkspace(ws, codegraph.OptimizeOptions{
		InstallGitHook: body.InstallGitHook,
		RebuildGraph:   body.RebuildGraph,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	summary := strings.TrimSpace(report.Message)
	if summary == "" {
		summary = fmt.Sprintf(
			"Multi-Repo-Optimierung abgeschlossen (%s): %d Repos, Readiness %d%% → %d%% (%s), %d erstellt, %d aktualisiert.",
			ws.Name,
			len(report.Results),
			report.AverageScoreBefore,
			report.AverageScoreAfter,
			report.GradeAfter,
			report.TotalCreated,
			report.TotalUpdated,
		)
	}
	if s.deps.Bus != nil {
		s.deps.Bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    "zenit-ops",
			AgentName:   "repo-optimizer",
			Type:        bus.EventTask,
			Message:     summary,
			Data:        map[string]any{"report": report},
		})
	}

	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleWorkflowTemplates(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"templates": defaultWorkflowTemplates(),
	})
}

func defaultWorkflowTemplates() []WorkflowTemplate {
	return []WorkflowTemplate{
		{
			ID:                "feature-plan",
			Title:             "Feature strukturiert planen & umsetzen",
			Category:          "feature",
			Mode:              "round",
			RecommendedModel:  "gemini-4-neon",
			RecommendedEffort: "high",
			Description:       "Erstellt zuerst einen fokussierten Umsetzungsplan anhand von Code-Graph & Contracts, implementiert sauber und verifiziert mit Tests.",
			Prompt: `Lies zuerst .zenit-graph/GRAPH_REPORT.md (falls vorhanden), CONTRACTS.md und HANDOFF.md, um den bestehenden Architektur-Kontext ohne unnötige Dateisuche zu erfassen.

Aufgabe / Feature:
<Beschreibe hier das gewünschte Feature und die Akzeptanzkriterien>

Vorgehen:
1. Formuliere einen kurzen, konkreten Umsetzungsplan (betroffene Dateien, API-/Typ-Contracts, Edge-Cases).
2. Implementiere das Feature minimal-invasiv und konsistent zum bestehenden Code-Stil.
3. Schreibe bzw. ergänze gezielte Unit-/Integrationstests für den Happy-Path und relevante Fehlerfälle.
4. Führe Build und Tests aus und behebe alle Fehler/Warnungen.
5. Aktualisiere HANDOFF.md (und CONTRACTS.md bei Schnittstellenänderungen) und liefere eine kompakte Zusammenfassung mit geänderten Dateien und Testergebnis.`,
		},
		{
			ID:                "bug-rootcause",
			Title:             "Bug Root-Cause finden & mit Regressionstest fixen",
			Category:          "debug",
			Mode:              "round",
			RecommendedModel:  "gemini-4-neon",
			RecommendedEffort: "high",
			Description:       "Analysiert die eigentliche Fehlerursache statt Symptome zu kaschieren, sichert den Fix mit einem Regressionstest ab und prüft die Test-Suite.",
			Prompt: `Analysiere folgenden Bug systematisch bis zur Root-Cause (kein Symptom-Workaround):

Fehlerbild / Reproduktion:
<Beschreibe hier das Fehlverhalten, Fehlermeldungen oder betroffene Endpoints/Komponenten>

Vorgehen:
1. Nutze .zenit-graph/GRAPH_REPORT.md (falls vorhanden) und gezielte Code-Inspektion, um den exakten Fehlerpfad einzugrenzen.
2. Erkläre kurz die identifizierte Root-Cause inklusive Datei- und Zeilenreferenzen.
3. Erstelle zuerst einen automatisierten Regressionstest, der den Bug zuverlässig reproduziert.
4. Implementiere den kleinstmöglichen, sauberen Fix ohne unbeabsichtigte Nebeneffekte.
5. Führe den Regressionstest sowie die betroffene Test-Suite (inkl. Race-Detector wo sinnvoll) aus und berichte das Ergebnis.`,
		},
		{
			ID:                "refactor-safe",
			Title:             "Sauberes Refactoring inkl. Tests",
			Category:          "refactor",
			Mode:              "round",
			RecommendedModel:  "gemini-4-hydrogen",
			RecommendedEffort: "high",
			Description:       "Verbessert Struktur, Lesbarkeit und Wartbarkeit verhaltenserhaltend mit grüner Test-Baseline vor und nach dem Umbau.",
			Prompt: `Führe ein gezieltes, verhaltenserhaltendes Refactoring im folgenden Bereich durch:

Zielbereich & Verbesserungsziel:
<Nenne hier Datei(en), Paket(e) oder Modul und das konkrete Refactoring-Ziel>

Vorgehen:
1. Prüfe zuerst, ob die bestehenden Tests grün sind (Baseline sichern).
2. Halte externe APIs, JSON-Contracts und bestehende Semantik strikt stabil.
3. Zerlege komplexe Logik in klar benannte, gut testbare Einheiten, entferne Duplikate und halte den Diff fokussiert (keine unnötigen Formatierungs- oder Fremdänderungen).
4. Ergänze fehlende Tests für kritische Pfade, die durch das Refactoring berührt werden.
5. Führe Build, Linter/Vet und alle relevanten Tests aus und fasse die strukturellen Verbesserungen knapp zusammen.`,
		},
		{
			ID:                "api-contract-sync",
			Title:             "API-Contract & Typen zwischen Backend/Frontend prüfen",
			Category:          "architecture",
			Mode:              "chat",
			RecommendedModel:  "gemini-4-neon",
			RecommendedEffort: "high",
			Description:       "Gleicht HTTP-Routen, Go-JSON-Structs, TypeScript-Interfaces und CONTRACTS.md auf Drift, Typfehler und fehlende Felder ab (Read-Only).",
			Prompt: `Prüfe die Konsistenz zwischen Backend-API, Frontend-Typen/Services und CONTRACTS.md (ohne Dateien zu verändern):

Fokusbereich (optional leer lassen für vollständigen Check):
<Optional: Endpoint, Feature oder Layer angeben>

Prüfpunkte:
1. Stimmen HTTP-Methoden, Pfade, Query-Parameter und Statuscodes zwischen Server-Handlern und Frontend-API-Client überein?
2. Stimmen alle JSON-Feldnamen, Optionalität (omitempty vs. ?), Enum-Werte und verschachtelte Typen zwischen Go-Structs und TypeScript-Modellen exakt überein?
3. Ist CONTRACTS.md aktuell oder fehlen neu eingeführte Endpunkte/Payloads?
4. Gibt es potenzielle Null-/Undefined-Fallen (z. B. Go nil-Slices vs. erwartete JSON-Arrays)?

Ausgabeformat:
- Kompakte Befundtabelle (Schweregrad | Bereich | Backend | Frontend | Konkreter Fix-Vorschlag)
- Priorisierte Checkliste der notwendigen Anpassungen.`,
		},
		{
			ID:                "code-review-verify",
			Title:             "Code-Review, Security- & Qualitäts-Check",
			Category:          "review",
			Mode:              "verifier",
			RecommendedModel:  "gemini-4-neon",
			RecommendedEffort: "high",
			Description:       "Prüft git diff, Build, Tests, Security, Concurrency und Policy-Einhaltung und liefert ein klares PASS/FAIL-Urteil.",
			Prompt: `Führe als Verifier ein strenges Code-Review der aktuellen Änderungen durch:

Prüfschritte:
1. Analysiere git status und git diff vollständig (keine ungeprüften Dateien oder Debug-Reste).
2. Prüfe Korrektheit, Edge-Cases, Fehlerbehandlung, Concurrency/Race-Conditions und Ressourcen-Leaks.
3. Prüfe Security-Aspekte: Input-Validierung, Path-Traversal, Command-Injection, Auth/Permissions, sensible Daten in Logs.
4. Prüfe Einhaltung von CONTRACTS.md, AGENTS.md, .agent/ und geschützten Pfaden (.git/, .env, Secrets unberührt).
5. Führe Build und Tests (inkl. -race / Frontend-Build soweit vorhanden) aus.

Liefere am Ende ein klares Urteil:
- Status: PASS oder FAIL
- Findings sortiert nach Schweregrad (Blocker / Hoch / Mittel / Hinweis) mit Datei + Zeilennummer
- Konkrete Fix-Hinweise für jeden Blocker.`,
		},
		{
			ID:                "arch-explain",
			Title:             "Architektur & Code-Graph zusammenfassen",
			Category:          "architecture",
			Mode:              "chat",
			RecommendedModel:  "gemini-4-hydrogen",
			RecommendedEffort: "medium",
			Description:       "Erstellt eine kompakte Architektur-Übersicht aus dem Code Knowledge Graph, God Nodes und zentralen Einstiegspunkten (Read-Only).",
			Prompt: `Erstelle eine klare, praxisnahe Architektur-Zusammenfassung dieses Repositories (Read-Only, keine Dateien ändern):

Vorgehen:
1. Lies zuerst .zenit-graph/GRAPH_REPORT.md (falls vorhanden) sowie README.md / CONTRACTS.md / AGENTS.md.
2. Beschreibe die Haupt-Subsysteme und ihre Verantwortlichkeiten.
3. Liste die zentralen God Nodes / Architektur-Hubs mit ihren wichtigsten Abhängigkeiten auf.
4. Skizziere den typischen Request- bzw. Datenfluss (End-to-End von Einstiegspunkt bis Persistenz/EventBus).
5. Nenne die wichtigsten Einstiegspunkte für neue Entwickler sowie bekannte Stolpersteine oder geschützte Konventionen.

Halte die Antwort strukturiert, prägnant und mit konkreten Dateipfaden belegt.`,
		},
	}
}
