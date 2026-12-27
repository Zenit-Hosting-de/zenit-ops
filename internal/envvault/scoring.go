package envvault

import (
	"fmt"
	"sort"
)

// --- Scoring, sorting & German recommendations ---

func computeHealthScore(missingCount, emptyCount int, gitIgnoreSafe bool, findings []SecretFinding) int {
	score := 100

	missingPenalty := missingCount * 10
	if missingPenalty > 40 {
		missingPenalty = 40
	}
	score -= missingPenalty

	emptyPenalty := emptyCount * 5
	if emptyPenalty > 20 {
		emptyPenalty = 20
	}
	score -= emptyPenalty

	if !gitIgnoreSafe {
		score -= 25
	}

	for _, f := range findings {
		if f.Severity == "high" {
			score -= 30
		} else if f.Severity == "medium" {
			score -= 10
		}
	}

	if score < 0 {
		return 0
	}
	if score > 100 {
		return 100
	}
	return score
}

func statusSortOrder(status string) int {
	switch status {
	case "missing":
		return 0
	case "empty":
		return 1
	case "process_only":
		return 2
	case "present":
		return 3
	case "extra":
		return 4
	default:
		return 5
	}
}

func sortVariables(vars []EnvVarEntry) {
	sort.Slice(vars, func(i, j int) bool {
		si, sj := statusSortOrder(vars[i].Status), statusSortOrder(vars[j].Status)
		if si != sj {
			return si < sj
		}
		if vars[i].LayerName != vars[j].LayerName {
			return vars[i].LayerName < vars[j].LayerName
		}
		return vars[i].Key < vars[j].Key
	})
}

func buildRecommendations(report VaultReport, processOnlyCount int, anyTrackedLocalEnv bool, suggestExample bool) []string {
	recs := []string{}

	if len(report.SecretFindings) > 0 {
		recs = append(recs, fmt.Sprintf(
			"Kritisch: %d potenzielle(r) Secret-Fund(e) in Repository-Dateien erkannt – betroffene Schlüssel rotieren und in lokale .env-Dateien auslagern.",
			len(report.SecretFindings),
		))
	}

	if !report.GitIgnoreSafe {
		if anyTrackedLocalEnv {
			recs = append(recs, "Achtung: Mindestens eine lokale .env-Datei wird von Git verfolgt – mit 'git rm --cached .env' aus dem Index entfernen und in .gitignore schützen.")
		} else {
			recs = append(recs, "Sicherheit: '.env' und '.env.local' in .gitignore eintragen, damit lokale Secrets niemals versehentlich committed werden.")
		}
	}

	if report.MissingCount > 0 {
		recs = append(recs, fmt.Sprintf(
			"%d fehlende Umgebungsvariable(n) erkannt – mit EnvVault Sync sicher in die lokale .env übernehmen.",
			report.MissingCount,
		))
	}

	if report.EmptyCount > 0 {
		recs = append(recs, fmt.Sprintf(
			"%d Umgebungsvariable(n) in der lokalen .env sind noch leer – Werte im EnvVault oder lokal ergänzen.",
			report.EmptyCount,
		))
	}

	if processOnlyCount > 0 {
		recs = append(recs, fmt.Sprintf(
			"%d Variable(n) sind nur im Prozess-Environment gesetzt – für reproduzierbare lokale Starts optional in .env hinterlegen.",
			processOnlyCount,
		))
	}

	if suggestExample {
		recs = append(recs, "Tipp: Eine .env.example (ohne echte Secrets) anlegen, damit Teammitglieder und Agenten alle benötigten Variablen kennen.")
	}

	if len(recs) == 0 {
		recs = append(recs, "EnvVault ist gesund: Alle erkannten Variablen sind konfiguriert, .gitignore schützt lokale .env-Dateien und es wurden keine geleakten Secrets gefunden.")
	}

	return recs
}
