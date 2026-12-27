package envarch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

func inspectGoMod(goModPath, relMod string, acc *techAccumulator) {
	raw, err := os.ReadFile(goModPath)
	if err != nil {
		return
	}
	lines := strings.Split(string(raw), "\n")
	goVersion := ""
	type modRule struct {
		prefix   string
		id       string
		name     string
		category string
	}
	rules := []modRule{
		{"github.com/gin-gonic/gin", "gin", "Gin", "backend"},
		{"github.com/labstack/echo", "echo", "Echo", "backend"},
		{"github.com/gofiber/fiber", "fiber", "Fiber", "backend"},
		{"github.com/go-chi/chi", "chi", "Chi", "backend"},
		{"google.golang.org/grpc", "grpc", "gRPC", "backend"},
		{"github.com/jackc/pgx", "postgres", "PostgreSQL", "database"},
		{"github.com/lib/pq", "postgres", "PostgreSQL", "database"},
		{"gorm.io/driver/postgres", "postgres", "PostgreSQL", "database"},
		{"gorm.io/gorm", "gorm", "GORM", "database"},
		{"gorm.io/driver/mysql", "mysql", "MySQL", "database"},
		{"github.com/go-sql-driver/mysql", "mysql", "MySQL", "database"},
		{"gorm.io/driver/sqlite", "sqlite", "SQLite", "database"},
		{"github.com/mattn/go-sqlite3", "sqlite", "SQLite", "database"},
		{"modernc.org/sqlite", "sqlite", "SQLite", "database"},
		{"github.com/redis/go-redis", "redis", "Redis", "database"},
		{"github.com/go-redis/redis", "redis", "Redis", "database"},
		{"go.mongodb.org/mongo-driver", "mongodb", "MongoDB", "database"},
	}

	found := make(map[string]DetectedTech)
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		// Strip trailing inline comments
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "go" && goVersion == "" {
			goVersion = cleanVersion(fields[1])
			continue
		}
		modPath := ""
		modVer := ""
		if len(fields) >= 3 && fields[0] == "require" {
			modPath = fields[1]
			modVer = cleanVersion(fields[2])
		} else if len(fields) >= 2 && !strings.HasPrefix(fields[0], "module") && !strings.HasPrefix(fields[0], "replace") && !strings.HasPrefix(fields[0], "exclude") && !strings.HasPrefix(fields[0], "toolchain") {
			modPath = fields[0]
			modVer = cleanVersion(fields[1])
		}
		if modPath == "" {
			continue
		}
		for _, r := range rules {
			if strings.HasPrefix(modPath, r.prefix) {
				if _, exists := found[r.id]; !exists {
					found[r.id] = DetectedTech{
						ID:         r.id,
						Name:       r.name,
						Category:   r.category,
						Version:    modVer,
						Confidence: "high",
						Evidence:   relMod,
					}
				}
			}
		}
	}

	acc.add(DetectedTech{
		ID:         "go",
		Name:       "Go",
		Category:   "language",
		Version:    goVersion,
		Confidence: "high",
		Evidence:   relMod,
	})
	// Emit in deterministic rule order
	seen := make(map[string]bool)
	for _, r := range rules {
		if seen[r.id] {
			continue
		}
		if t, ok := found[r.id]; ok {
			seen[r.id] = true
			acc.add(t)
		}
	}
}

type compiledTechRule struct {
	re       *regexp.Regexp
	id       string
	name     string
	category string
}

var (
	pyRequiresRe = regexp.MustCompile(`(?i)requires-python\s*=\s*["']([^"']+)["']`)
	pyTechRules  = []compiledTechRule{
		{regexp.MustCompile(`(?i)\bfastapi\b`), "fastapi", "FastAPI", "backend"},
		{regexp.MustCompile(`(?i)\bdjango\b`), "django", "Django", "backend"},
		{regexp.MustCompile(`(?i)\bflask\b`), "flask", "Flask", "backend"},
		{regexp.MustCompile(`(?i)\bsqlalchemy\b`), "sqlalchemy", "SQLAlchemy", "database"},
		{regexp.MustCompile(`(?i)\b(psycopg2?-binary|psycopg2?|asyncpg)\b`), "postgres", "PostgreSQL", "database"},
		{regexp.MustCompile(`(?i)\b(pymysql|mysqlclient)\b`), "mysql", "MySQL", "database"},
		{regexp.MustCompile(`(?i)\b(pymongo|motor)\b`), "mongodb", "MongoDB", "database"},
		{regexp.MustCompile(`(?i)\b(redis|aioredis)\b`), "redis", "Redis", "database"},
		{regexp.MustCompile(`(?i)\baiosqlite\b`), "sqlite", "SQLite", "database"},
		{regexp.MustCompile(`(?i)\bpytest\b`), "pytest", "pytest", "testing"},
	}
	cargoEditionRe = regexp.MustCompile(`(?m)^\s*edition\s*=\s*"([^"]+)"`)
	rustTechRules  = []compiledTechRule{
		{regexp.MustCompile(`(?m)(^\s*axum\s*=|["']axum["'])`), "axum", "Axum", "backend"},
		{regexp.MustCompile(`(?m)(^\s*actix-web\s*=|["']actix-web["'])`), "actix-web", "Actix-web", "backend"},
		{regexp.MustCompile(`(?m)(^\s*tokio\s*=|["']tokio["'])`), "tokio", "Tokio", "backend"},
		{regexp.MustCompile(`(?m)(^\s*sqlx\s*=|["']sqlx["'])`), "sqlx", "SQLx", "database"},
		{regexp.MustCompile(`(?m)(^\s*diesel\s*=|["']diesel["'])`), "diesel", "Diesel", "database"},
		{regexp.MustCompile(`(?m)(^\s*redis\s*=|["']redis["'])`), "redis", "Redis", "database"},
	}
)

func inspectPython(dir, sub, pyProjPath, reqTxtPath string, acc *techAccumulator) inspectResult {
	var res inspectResult
	var combined strings.Builder
	evidence := ""
	pyVersion := ""

	if raw, err := os.ReadFile(pyProjPath); err == nil {
		evidence = relEvidence(sub, "pyproject.toml")
		text := string(raw)
		combined.WriteString(text)
		combined.WriteByte('\n')
		if m := pyRequiresRe.FindStringSubmatch(text); len(m) == 2 {
			pyVersion = cleanVersion(m[1])
		}
	}
	if raw, err := os.ReadFile(reqTxtPath); err == nil {
		if evidence == "" {
			evidence = relEvidence(sub, "requirements.txt")
		}
		combined.Write(raw)
		combined.WriteByte('\n')
	}

	acc.add(DetectedTech{
		ID:         "python",
		Name:       "Python",
		Category:   "language",
		Version:    pyVersion,
		Confidence: "high",
		Evidence:   evidence,
	})

	lower := strings.ToLower(combined.String())

	// Package manager detection
	switch {
	case fileExists(filepath.Join(dir, "uv.lock")) || strings.Contains(lower, "[tool.uv]"):
		res.packageManager = "uv"
		acc.add(DetectedTech{ID: "uv", Name: "uv", Category: "package_manager", Confidence: "high", Evidence: evidence})
	case fileExists(filepath.Join(dir, "poetry.lock")) || strings.Contains(lower, "[tool.poetry]"):
		res.packageManager = "poetry"
		acc.add(DetectedTech{ID: "poetry", Name: "Poetry", Category: "package_manager", Confidence: "high", Evidence: evidence})
	default:
		res.packageManager = "pip"
		acc.add(DetectedTech{ID: "pip", Name: "pip", Category: "package_manager", Confidence: "high", Evidence: evidence})
	}

	hasFastAPI := false
	hasDjango := false
	hasFlask := false
	hasPytest := false

	for _, r := range pyTechRules {
		if r.re.MatchString(lower) {
			acc.add(DetectedTech{
				ID:         r.id,
				Name:       r.name,
				Category:   r.category,
				Confidence: "high",
				Evidence:   evidence,
			})
			switch r.id {
			case "fastapi":
				hasFastAPI = true
			case "django":
				hasDjango = true
			case "flask":
				hasFlask = true
			case "pytest":
				hasPytest = true
			}
		}
	}

	switch {
	case hasFastAPI || hasDjango:
		res.backendDevURL = "http://127.0.0.1:8000"
	case hasFlask:
		res.backendDevURL = "http://127.0.0.1:5000"
	default:
		res.backendDevURL = "http://127.0.0.1:8000"
	}

	res.buildCmd = "python3 -m compileall ."
	if hasPytest {
		switch res.packageManager {
		case "uv":
			res.testCmd = "uv run pytest"
		case "poetry":
			res.testCmd = "poetry run pytest"
		default:
			res.testCmd = "pytest"
		}
	}
	if sub != "" {
		res.buildCmd = fmt.Sprintf("cd %s && %s", sub, res.buildCmd)
		if res.testCmd != "" {
			res.testCmd = fmt.Sprintf("cd %s && %s", sub, res.testCmd)
		}
	}
	return res
}

func inspectCargoToml(cargoPath, relCargo string, acc *techAccumulator) inspectResult {
	var res inspectResult
	raw, err := os.ReadFile(cargoPath)
	if err != nil {
		return res
	}
	text := string(raw)
	edition := ""
	if m := cargoEditionRe.FindStringSubmatch(text); len(m) == 2 {
		edition = m[1]
	}

	acc.add(DetectedTech{
		ID:         "rust",
		Name:       "Rust",
		Category:   "language",
		Version:    edition,
		Confidence: "high",
		Evidence:   relCargo,
	})
	acc.add(DetectedTech{
		ID:         "cargo",
		Name:       "Cargo",
		Category:   "package_manager",
		Confidence: "high",
		Evidence:   relCargo,
	})

	lower := strings.ToLower(text)
	for _, r := range rustTechRules {
		if r.re.MatchString(lower) {
			acc.add(DetectedTech{
				ID:         r.id,
				Name:       r.name,
				Category:   r.category,
				Confidence: "high",
				Evidence:   relCargo,
			})
		}
	}
	if strings.Contains(lower, `"postgres"`) && (acc.has("sqlx") || acc.has("diesel")) {
		acc.add(DetectedTech{ID: "postgres", Name: "PostgreSQL", Category: "database", Confidence: "high", Evidence: relCargo})
	}
	res.backendDevURL = "http://127.0.0.1:8080"
	return res
}

type composerJSONFile struct {
	Require    map[string]string `json:"require"`
	RequireDev map[string]string `json:"require-dev"`
}

func inspectComposerJSON(compPath, relComp string, acc *techAccumulator) inspectResult {
	var res inspectResult
	raw, err := os.ReadFile(compPath)
	if err != nil {
		return res
	}
	var comp composerJSONFile
	if err := json.Unmarshal(raw, &comp); err != nil {
		return res
	}
	phpVer := cleanVersion(comp.Require["php"])
	acc.add(DetectedTech{ID: "php", Name: "PHP", Category: "language", Version: phpVer, Confidence: "high", Evidence: relComp})
	acc.add(DetectedTech{ID: "composer", Name: "Composer", Category: "package_manager", Confidence: "high", Evidence: relComp})

	if ver, ok := comp.Require["laravel/framework"]; ok {
		acc.add(DetectedTech{ID: "laravel", Name: "Laravel", Category: "backend", Version: cleanVersion(ver), Confidence: "high", Evidence: relComp})
		res.testCmd = "php artisan test"
	}
	hasSymfony := false
	for k := range comp.Require {
		if strings.HasPrefix(k, "symfony/framework-bundle") || strings.HasPrefix(k, "symfony/http-kernel") {
			hasSymfony = true
			break
		}
	}
	if hasSymfony {
		acc.add(DetectedTech{ID: "symfony", Name: "Symfony", Category: "backend", Confidence: "high", Evidence: relComp})
	}
	if _, ok := comp.RequireDev["phpunit/phpunit"]; ok {
		acc.add(DetectedTech{ID: "phpunit", Name: "PHPUnit", Category: "testing", Confidence: "high", Evidence: relComp})
		if res.testCmd == "" {
			res.testCmd = "vendor/bin/phpunit"
		}
	}
	res.backendDevURL = "http://127.0.0.1:8000"
	return res
}

func inspectJava(dir, sub string, acc *techAccumulator) (inspectResult, bool) {
	var res inspectResult
	pomPath := filepath.Join(dir, "pom.xml")
	gradlePath := filepath.Join(dir, "build.gradle")
	gradleKtsPath := filepath.Join(dir, "build.gradle.kts")

	var content, evidence string
	switch {
	case fileExists(pomPath):
		raw, err := os.ReadFile(pomPath)
		if err != nil {
			return res, false
		}
		content = string(raw)
		evidence = relEvidence(sub, "pom.xml")
		res.packageManager = "maven"
		res.buildCmd = "mvn package -DskipTests"
		res.testCmd = "mvn test"
		acc.add(DetectedTech{ID: "maven", Name: "Maven", Category: "package_manager", Confidence: "high", Evidence: evidence})
	case fileExists(gradlePath):
		raw, err := os.ReadFile(gradlePath)
		if err != nil {
			return res, false
		}
		content = string(raw)
		evidence = relEvidence(sub, "build.gradle")
		res.packageManager = "gradle"
		res.buildCmd = "./gradlew build -x test"
		res.testCmd = "./gradlew test"
		acc.add(DetectedTech{ID: "gradle", Name: "Gradle", Category: "package_manager", Confidence: "high", Evidence: evidence})
	case fileExists(gradleKtsPath):
		raw, err := os.ReadFile(gradleKtsPath)
		if err != nil {
			return res, false
		}
		content = string(raw)
		evidence = relEvidence(sub, "build.gradle.kts")
		res.packageManager = "gradle"
		res.buildCmd = "./gradlew build -x test"
		res.testCmd = "./gradlew test"
		acc.add(DetectedTech{ID: "gradle", Name: "Gradle", Category: "package_manager", Confidence: "high", Evidence: evidence})
	default:
		return res, false
	}

	acc.add(DetectedTech{ID: "java", Name: "Java", Category: "language", Confidence: "high", Evidence: evidence})
	lower := strings.ToLower(content)
	if strings.Contains(lower, "spring-boot") || strings.Contains(lower, "org.springframework.boot") {
		acc.add(DetectedTech{ID: "spring-boot", Name: "Spring Boot", Category: "backend", Confidence: "high", Evidence: evidence})
	}
	if strings.Contains(lower, "postgresql") {
		acc.add(DetectedTech{ID: "postgres", Name: "PostgreSQL", Category: "database", Confidence: "high", Evidence: evidence})
	}
	if strings.Contains(lower, "junit") {
		acc.add(DetectedTech{ID: "junit", Name: "JUnit", Category: "testing", Confidence: "high", Evidence: evidence})
	}
	res.backendDevURL = "http://127.0.0.1:8080"
	return res, true
}

func inspectDotNet(dir, sub string, acc *techAccumulator) (inspectResult, bool) {
	var res inspectResult
	entries, err := os.ReadDir(dir)
	if err != nil {
		return res, false
	}
	var csprojFiles []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".csproj") {
			csprojFiles = append(csprojFiles, e.Name())
		}
	}
	if len(csprojFiles) == 0 {
		return res, false
	}
	sort.Strings(csprojFiles)
	evidence := relEvidence(sub, csprojFiles[0])
	acc.add(DetectedTech{ID: "csharp", Name: "C#", Category: "language", Confidence: "high", Evidence: evidence})
	acc.add(DetectedTech{ID: "dotnet", Name: ".NET", Category: "backend", Confidence: "high", Evidence: evidence})
	acc.add(DetectedTech{ID: "dotnet-cli", Name: "dotnet", Category: "package_manager", Confidence: "high", Evidence: evidence})

	if raw, err := os.ReadFile(filepath.Join(dir, csprojFiles[0])); err == nil {
		lower := strings.ToLower(string(raw))
		if strings.Contains(lower, "npgsql") {
			acc.add(DetectedTech{ID: "postgres", Name: "PostgreSQL", Category: "database", Confidence: "high", Evidence: evidence})
		}
		if strings.Contains(lower, "xunit") {
			acc.add(DetectedTech{ID: "xunit", Name: "xUnit", Category: "testing", Confidence: "high", Evidence: evidence})
		}
	}
	res.backendDevURL = "http://127.0.0.1:5000"
	return res, true
}
