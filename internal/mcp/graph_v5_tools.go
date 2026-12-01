package mcp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
)

const (
	graphV5DefaultMinSimilarity = 0.50
	graphV5DefaultSimilarLimit  = 15
	graphV5DefaultDiffBaseRef   = "HEAD~1"
	graphV5DefaultBriefTokens   = 800
)

func graphV5Tools() []toolDefinition {
	return []toolDefinition{
		{
			Info: ToolInfo{
				Name:        "zenit_graph_similar",
				Category:    "Code-Graph",
				Description: "Semantische & strukturelle Code-Ähnlichkeit (TF-IDF + 5-Gramm-Token-Shingles, 0 LLM-Calls). Übergib 'file' für ähnliche Dateien ODER setze 'duplicates: true' (bzw. lass 'file' leer), um das Repository nach Near-Duplicate-/Copy-Paste-Code-Paaren zu scannen.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"file": map[string]any{
						"type":        "string",
						"description": "Optionale Zieldatei für die Ähnlichkeitssuche (z. B. internal/mcp/server.go). Wenn leer oder duplicates=true, werden Near-Duplicate-Paare im gesamten Repository gesucht.",
					},
					"duplicates": map[string]any{
						"type":        "boolean",
						"description": "Optional: true scannt das Repository nach Near-Duplicate-/Copy-Paste-Paaren (Standard: false, automatisch aktiv wenn 'file' leer ist).",
					},
					"min_similarity": map[string]any{
						"type":        "number",
						"description": "Optionaler minimaler Ähnlichkeits-Schwellenwert für die Duplikaterkennung (0.0–1.0, Standard: 0.50).",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Optionale maximale Anzahl zurückgegebener Treffer oder Duplikat-Paare (Standard: 15).",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_graph_git_diff",
				Category:    "Code-Graph",
				Description: "Struktureller Git-Architektur-Diff, der den aktuellen Workspace gegen eine beliebige Git-Referenz (HEAD~1, main, Tag, Commit) ohne Veränderung des Working-Trees vergleicht — meldet hinzugefügte/entfernte Symbole, Komplexitäts-Delta, neue/gelöste Zyklen, API-Routen-Änderungen und Risiko-Score.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"base_ref": map[string]any{
						"type":        "string",
						"description": "Optionale Git-Basis-Referenz für den Architektur-Vergleich (z. B. HEAD~1, main, Tag oder Commit-SHA; Standard: HEAD~1).",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_graph_refactor_preview",
				Category:    "Code-Graph",
				Description: "Repository-weite Symbol-Referenzkarte, Blast-Radius-Analyse, Namenskonflikt-Prüfung und Dry-Run-Umbenennungsvorschau vor dem Refactoring einer Funktion, eines Typs oder einer Komponente (verändert keine Dateien).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"symbol": map[string]any{
						"type":        "string",
						"description": "Name des zu analysierenden oder umzubenennenden Symbols (Funktion, Methode, Struct, Interface, Klasse oder Komponente).",
					},
					"new_name": map[string]any{
						"type":        "string",
						"description": "Optionaler neuer Zielname für Namenskonflikt-Prüfung und zeilenweise Dry-Run-Umbenennungsvorschau.",
					},
				},
				"required": []string{"symbol"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_graph_benchmark",
				Category:    "Code-Graph",
				Description: "Führt einen Live-End-to-End-Performance-Benchmark der Graph-Engine aus und misst Cold-Build-ms, Warm-Incremental-Cache-Build-ms, Speedup-Faktor, Cache-Hit-Rate, Sub-Millisekunden-µs-Abfragelatenzen (Index, BM25, GQL, Impact BFS, Context Pack), Ähnlichkeits-ms, Speicherverbrauch und Performance-Note (S/A/B/C).",
			},
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_graph_brief",
				Category:    "Code-Graph",
				Description: "Generates a dense, token-budgeted architectural orientation brief (~500-800 tokens, zero LLM calls) covering Health Grade, God Nodes, Subsystems, API Contracts, Guardrails, and Active Warnings — ideal as the very first call in any AI coding session.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"max_tokens": map[string]any{
						"type":        "integer",
						"description": "Optionales Token-Budget für den Agent-Brief (Standard: 800).",
					},
					"write_file": map[string]any{
						"type":        "boolean",
						"description": "Optional: true schreibt zusätzlich .zenit-graph/agent-brief.md in den Workspace (Standard: false).",
					},
				},
			},
		},
	}
}

func (s *Server) toolGraphSimilar(rawArgs json.RawMessage) callToolResult {
	var args struct {
		File             string  `json:"file"`
		Duplicates       bool    `json:"duplicates"`
		MinSimilarity    float64 `json:"min_similarity"`
		MinSimilarityAlt float64 `json:"minSimilarity"`
		Limit            int     `json:"limit"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_similar: %v", err))
	}

	minSim := args.MinSimilarity
	if minSim == 0 && args.MinSimilarityAlt != 0 {
		minSim = args.MinSimilarityAlt
	}
	if minSim < 0 || minSim > 1 {
		return toolError("Parameter 'min_similarity' muss zwischen 0 und 1 liegen.")
	}
	if minSim == 0 {
		minSim = graphV5DefaultMinSimilarity
	}
	if args.Limit < 0 {
		return toolError("Parameter 'limit' darf nicht negativ sein.")
	}
	limit := args.Limit
	if limit == 0 {
		limit = graphV5DefaultSimilarLimit
	}

	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	file := strings.TrimSpace(args.File)
	if file != "" && !args.Duplicates {
		report := codegraph.FindSimilarFiles(g, s.workspacePath, file, limit)
		if report.Matches == nil {
			report.Matches = []codegraph.SimilarFileMatch{}
		}
		for i := range report.Matches {
			if report.Matches[i].SharedTokens == nil {
				report.Matches[i].SharedTokens = []string{}
			}
		}
		return toolSuccessJSON(report)
	}

	report := codegraph.DetectDuplicates(g, s.workspacePath, minSim, limit)
	if report.Pairs == nil {
		report.Pairs = []codegraph.DuplicatePair{}
	}
	for i := range report.Pairs {
		if report.Pairs[i].SharedTokens == nil {
			report.Pairs[i].SharedTokens = []string{}
		}
	}
	return toolSuccessJSON(report)
}

func (s *Server) toolGraphGitDiff(rawArgs json.RawMessage) callToolResult {
	var args struct {
		BaseRef    string `json:"base_ref"`
		BaseRefAlt string `json:"baseRef"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_git_diff: %v", err))
	}

	baseRef := strings.TrimSpace(args.BaseRef)
	if baseRef == "" {
		baseRef = strings.TrimSpace(args.BaseRefAlt)
	}
	if baseRef == "" {
		baseRef = graphV5DefaultDiffBaseRef
	}

	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	report, err := codegraph.ComputeGitArchDiff(g, s.workspacePath, baseRef)
	if err != nil {
		return toolError(fmt.Sprintf("Git-Architektur-Diff fehlgeschlagen: %v", err))
	}
	if report.NewRoutes == nil {
		report.NewRoutes = []string{}
	}
	if report.RemovedRoutes == nil {
		report.RemovedRoutes = []string{}
	}
	if report.FileDeltas == nil {
		report.FileDeltas = []codegraph.ArchDiffFileDelta{}
	}
	for i := range report.FileDeltas {
		if report.FileDeltas[i].AddedSymbols == nil {
			report.FileDeltas[i].AddedSymbols = []string{}
		}
		if report.FileDeltas[i].RemovedSymbols == nil {
			report.FileDeltas[i].RemovedSymbols = []string{}
		}
		if report.FileDeltas[i].AddedImports == nil {
			report.FileDeltas[i].AddedImports = []string{}
		}
		if report.FileDeltas[i].RemovedImports == nil {
			report.FileDeltas[i].RemovedImports = []string{}
		}
	}
	return toolSuccessJSON(report)
}

func (s *Server) toolGraphRefactorPreview(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Symbol     string `json:"symbol"`
		NewName    string `json:"new_name"`
		NewNameAlt string `json:"newName"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_refactor_preview: %v", err))
	}

	symbol := strings.TrimSpace(args.Symbol)
	if symbol == "" {
		return toolError("Parameter 'symbol' ist erforderlich.")
	}
	newName := strings.TrimSpace(args.NewName)
	if newName == "" {
		newName = strings.TrimSpace(args.NewNameAlt)
	}

	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	preview := codegraph.PreviewSymbolRefactor(g, nil, s.workspacePath, symbol, newName)
	if preview.Occurrences == nil {
		preview.Occurrences = []codegraph.SymbolOccurrence{}
	}
	if preview.BlastRadiusFiles == nil {
		preview.BlastRadiusFiles = []string{}
	}
	if preview.RecommendedTests == nil {
		preview.RecommendedTests = []string{}
	}
	return toolSuccessJSON(preview)
}

func (s *Server) toolGraphBenchmark(rawArgs json.RawMessage) callToolResult {
	var args struct{}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_benchmark: %v", err))
	}

	if err := s.validateGraphWorkspace(); err != nil {
		return toolError(err.Error())
	}

	report, err := codegraph.BenchmarkEngine(s.workspacePath)
	if err != nil {
		return toolError(fmt.Sprintf("Graph-Engine-Benchmark fehlgeschlagen: %v", err))
	}
	return toolSuccessJSON(report)
}

func (s *Server) toolGraphBrief(rawArgs json.RawMessage) callToolResult {
	var args struct {
		MaxTokens    int  `json:"max_tokens"`
		MaxTokensAlt int  `json:"maxTokens"`
		WriteFile    bool `json:"write_file"`
		WriteFileAlt bool `json:"writeFile"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_brief: %v", err))
	}

	maxTokens := args.MaxTokens
	if maxTokens == 0 && args.MaxTokensAlt != 0 {
		maxTokens = args.MaxTokensAlt
	}
	if maxTokens < 0 {
		return toolError("Parameter 'max_tokens' darf nicht negativ sein.")
	}
	if maxTokens == 0 {
		maxTokens = graphV5DefaultBriefTokens
	}
	writeFile := args.WriteFile || args.WriteFileAlt

	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	idx := codegraph.BuildIndex(g)
	report := codegraph.GenerateAgentBrief(g, idx, s.workspacePath, maxTokens)
	if report.TopGodNodes == nil {
		report.TopGodNodes = []string{}
	}
	if report.KeySubsystems == nil {
		report.KeySubsystems = []string{}
	}
	if report.ActiveWarnings == nil {
		report.ActiveWarnings = []string{}
	}

	if writeFile {
		writtenPath, err := codegraph.WriteAgentBriefFile(s.workspacePath, report)
		if err != nil {
			return toolError(fmt.Sprintf("Agent-Brief konnte nicht geschrieben werden: %v", err))
		}
		report.WrittenPath = writtenPath
	}

	return toolSuccessJSON(report)
}
