package environments

import (
	"fmt"
	"strings"
	"time"
)

// BuildProdDevPreset creates a ready-to-customize 2-environment pair (Production + Dev/Test)
// linked to each other. Defaults to K8s namespaces "prod" (prod, protected, DB read-only)
// and "dev" (dev, browser-test & DB enabled).
func BuildProdDevPreset(wsID, projectName, prodNamespace, devNamespace, prodURL, devURL string) []Environment {
	projectName = strings.TrimSpace(projectName)
	if projectName == "" {
		projectName = "App"
	}
	prodNamespace = strings.TrimSpace(prodNamespace)
	if prodNamespace == "" {
		prodNamespace = "prod"
	}
	devNamespace = strings.TrimSpace(devNamespace)
	if devNamespace == "" {
		if prodNamespace == "prod" {
			devNamespace = "dev"
		} else {
			devNamespace = prodNamespace + "-dev"
		}
	}
	prodURL = strings.TrimRight(strings.TrimSpace(prodURL), "/")
	devURL = strings.TrimRight(strings.TrimSpace(devURL), "/")

	prodSlug := slugify(prodNamespace, "prod")
	devSlug := slugify(devNamespace, "dev")
	if devSlug == prodSlug {
		devSlug = prodSlug + "-dev"
	}

	now := time.Now().UTC()
	prodID := newID("env")
	devID := newID("env")

	prodHealth := ""
	prodLogin := ""
	if prodURL != "" {
		prodHealth = prodURL + "/health"
		prodLogin = prodURL + "/login"
	}
	devHealth := ""
	devLogin := ""
	if devURL != "" {
		devHealth = devURL + "/health"
		devLogin = devURL + "/login"
	}

	prodEnv := Environment{
		ID:            prodID,
		WorkspaceID:   strings.TrimSpace(wsID),
		Name:          fmt.Sprintf("%s Production", projectName),
		Slug:          prodSlug,
		Kind:          KindProd,
		Description:   fmt.Sprintf("Produktionsumgebung für %s (K8s Namespace: %s). Schreibgeschützte Datenbank-Abfragen & aktivierter Schutz.", projectName, prodNamespace),
		Protected:     true,
		KubeNamespace: prodNamespace,
		BaseURL:       prodURL,
		HealthURL:     prodHealth,
		LoginURL:      prodLogin,
		TestRoutes:    []string{"/", "/health"},
		Database: DatabaseConfig{
			Enabled:        true,
			Engine:         "postgres",
			AccessMode:     DBAccessSSHK8sExec,
			Host:           "127.0.0.1",
			Port:           5432,
			SSLMode:        "prefer",
			ReadOnly:       true,
			K8sService:     "postgres",
			K8sPodSelector: "app=postgres",
			Notes:          "Production PostgreSQL — streng Read-Only für Diagnose-Abfragen.",
		},
		Knowledge: []KnowledgeEntry{
			{
				ID:        newID("know"),
				Category:  "architecture",
				Title:     "Produktions-Leitplanken",
				Content:   fmt.Sprintf("Namespace `%s` ist geschützt. Keine destruktiven Aktionen oder Schreibabfragen ausführen; Änderungen immer zuerst in `%s` verifizieren.", prodNamespace, devNamespace),
				Tags:      []string{"prod", "safety", prodNamespace},
				Source:    "user",
				CreatedAt: now,
				UpdatedAt: now,
			},
		},
		Links: []ResourceLink{
			{
				ID:          newID("link"),
				Kind:        "environment",
				Label:       fmt.Sprintf("%s Dev / Test", projectName),
				Target:      devSlug,
				Description: fmt.Sprintf("Zugehörige Entwicklungs- und Browser-Test-Umgebung (Namespace: %s)", devNamespace),
			},
		},
		CreatedAt: now,
		UpdatedAt: now,
	}

	devEnv := Environment{
		ID:            devID,
		WorkspaceID:   strings.TrimSpace(wsID),
		Name:          fmt.Sprintf("%s Dev", projectName),
		Slug:          devSlug,
		Kind:          KindDev,
		Description:   fmt.Sprintf("Entwicklungs- & Browser-Test-Umgebung für %s (K8s Namespace: %s).", projectName, devNamespace),
		Protected:     false,
		KubeNamespace: devNamespace,
		BaseURL:       devURL,
		HealthURL:     devHealth,
		LoginURL:      devLogin,
		TestRoutes:    []string{"/", "/login", "/dashboard"},
		Database: DatabaseConfig{
			Enabled:        true,
			Engine:         "postgres",
			AccessMode:     DBAccessSSHK8sExec,
			Host:           "127.0.0.1",
			Port:           5432,
			SSLMode:        "prefer",
			ReadOnly:       true,
			K8sService:     "postgres",
			K8sPodSelector: "app=postgres",
			Notes:          "Dev PostgreSQL — über SSH-Tunnel oder K8s-Exec erreichbar.",
		},
		Knowledge: []KnowledgeEntry{
			{
				ID:        newID("know"),
				Category:  "testing",
				Title:     "Browser-Test-Kontext",
				Content:   fmt.Sprintf("Primäre Zielumgebung für automatisierte Browser-QA und Smoke-Tests (Namespace `%s`). Zugangsdaten unter Credentials hinterlegen.", devNamespace),
				Tags:      []string{"dev", "browser-qa", devNamespace},
				Source:    "user",
				CreatedAt: now,
				UpdatedAt: now,
			},
		},
		Links: []ResourceLink{
			{
				ID:          newID("link"),
				Kind:        "environment",
				Label:       fmt.Sprintf("%s Production", projectName),
				Target:      prodSlug,
				Description: fmt.Sprintf("Zugehörige Produktionsumgebung (Namespace: %s)", prodNamespace),
			},
		},
		CreatedAt: now,
		UpdatedAt: now,
	}

	return []Environment{prodEnv, devEnv}
}
