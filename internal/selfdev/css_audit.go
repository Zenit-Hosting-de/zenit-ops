package selfdev

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// cssForbiddenRegex matches the exact CI & scripts/self-verify.sh forbidden CSS/material patterns.
	cssForbiddenRegex = regexp.MustCompile(`#[0-9a-fA-F]{3,8}|rgba?\(|hsla?\(|linear-gradient|radial-gradient|backdrop-filter|text-shadow|!important|@angular/material|::ng-deep`)

	// cssUndefinedTokenRegex matches undefined pseudo-tokens disallowed by scripts/self-verify.sh.
	cssUndefinedTokenRegex = regexp.MustCompile(`var\(--(border-subtle|surface-1|surface-2|font-sans|text-2xl|text-lg|text-xs)([,\s\)]|$)`)
)

// CSSViolation describes a single strict zenit-ui CSS/token rule violation.
type CSSViolation struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Rule    string `json:"rule"`
	Match   string `json:"match"`
	Snippet string `json:"snippet"`
}

// CSSAuditResult aggregates the outcome of a pure-Go CSS & zenit-ui token audit.
type CSSAuditResult struct {
	Passed       bool           `json:"passed"`
	FilesScanned int            `json:"filesScanned"`
	Violations   []CSSViolation `json:"violations"`
	Summary      string         `json:"summary"`
}

// RunCSSAudit scans frontend/src/styles.css and frontend/src/app/ (.ts, .html, .css, .scss)
// in pure Go without external grep dependencies, enforcing 1:1 parity with CI & self-verify.sh.
func RunCSSAudit(repoPath string) (CSSAuditResult, error) {
	root := strings.TrimSpace(repoPath)
	if root == "" {
		return CSSAuditResult{}, errors.New("repository path is required")
	}

	stylesPath := filepath.Join(root, "frontend", "src", "styles.css")
	appDir := filepath.Join(root, "frontend", "src", "app")

	hasStyles := fileExists(stylesPath)
	hasAppDir := dirExists(appDir)
	if !hasStyles && !hasAppDir {
		return CSSAuditResult{}, fmt.Errorf("frontend source files not found under %s", filepath.Join(root, "frontend", "src"))
	}

	result := CSSAuditResult{
		Passed:     true,
		Violations: []CSSViolation{},
	}

	if hasStyles {
		if err := scanFileForCSSViolations(root, stylesPath, &result); err != nil {
			return CSSAuditResult{}, err
		}
	}

	if hasAppDir {
		walkErr := filepath.WalkDir(appDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				name := d.Name()
				if name == "node_modules" || name == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			if !isAuditedFrontendExt(path) {
				return nil
			}
			return scanFileForCSSViolations(root, path, &result)
		})
		if walkErr != nil {
			return CSSAuditResult{}, walkErr
		}
	}

	result.Passed = len(result.Violations) == 0
	if result.Passed {
		result.Summary = fmt.Sprintf("CSS & zenit-ui Token-Audit bestanden (%d Dateien geprüft, 0 Verstöße).", result.FilesScanned)
	} else {
		result.Summary = fmt.Sprintf("CSS & zenit-ui Token-Audit fehlgeschlagen: %d Verstoß/Verstöße in %d geprüften Dateien.", len(result.Violations), result.FilesScanned)
	}
	return result, nil
}

// FormatCSSAuditOutput formats a CSSAuditResult concisely as `file:line: [rule] snippet`
// lines suitable for terminal output, WebUI logs, and AI auto-fix prompts.
func FormatCSSAuditOutput(res CSSAuditResult) string {
	var sb strings.Builder
	sb.WriteString(res.Summary)
	if len(res.Violations) == 0 {
		return sb.String()
	}
	sb.WriteString("\n")
	const maxLines = 80
	for i, v := range res.Violations {
		if i >= maxLines {
			sb.WriteString(fmt.Sprintf("... (%d weitere Verstöße ausgeblendet)\n", len(res.Violations)-maxLines))
			break
		}
		sb.WriteString(fmt.Sprintf("%s:%d: [%s] %s\n", v.File, v.Line, v.Rule, v.Snippet))
	}
	sb.WriteString("Verwende ausschließlich semantische zenit-ui-Tokens (var(--bg), var(--surface), var(--surface-raised), var(--text), var(--border), var(--accent), ...).")
	return strings.TrimRight(sb.String(), "\n")
}

func isAuditedFrontendExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ts", ".html", ".css", ".scss":
		return true
	default:
		return false
	}
}

func scanFileForCSSViolations(repoRoot, filePath string, res *CSSAuditResult) error {
	f, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("open %s: %w", filePath, err)
	}
	defer f.Close()

	res.FilesScanned++
	rel, relErr := filepath.Rel(repoRoot, filePath)
	if relErr != nil {
		rel = filePath
	}
	rel = filepath.ToSlash(rel)

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := scanner.Text()

		if mayMatchForbiddenCSS(line) {
			if m := cssForbiddenRegex.FindString(line); m != "" {
				res.Violations = append(res.Violations, CSSViolation{
					File:    rel,
					Line:    lineNum,
					Rule:    classifyForbiddenCSSRule(m),
					Match:   m,
					Snippet: trimSnippet(line, 180),
				})
			}
		}
		if strings.Contains(line, "var(--") {
			if m := cssUndefinedTokenRegex.FindString(line); m != "" {
				res.Violations = append(res.Violations, CSSViolation{
					File:    rel,
					Line:    lineNum,
					Rule:    "undefined-token",
					Match:   m,
					Snippet: trimSnippet(line, 180),
				})
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scan %s: %w", rel, err)
	}
	return nil
}

func mayMatchForbiddenCSS(line string) bool {
	return strings.IndexByte(line, '#') >= 0 ||
		strings.Contains(line, "rgb") ||
		strings.Contains(line, "hsl") ||
		strings.Contains(line, "gradient") ||
		strings.Contains(line, "backdrop-filter") ||
		strings.Contains(line, "text-shadow") ||
		strings.Contains(line, "!important") ||
		strings.Contains(line, "@angular/material") ||
		strings.Contains(line, "::ng-deep")
}

func classifyForbiddenCSSRule(match string) string {
	switch {
	case strings.HasPrefix(match, "#"):
		return "forbidden-hex-color"
	case strings.HasPrefix(match, "rgb"):
		return "forbidden-rgb-color"
	case strings.HasPrefix(match, "hsl"):
		return "forbidden-hsl-color"
	case strings.Contains(match, "gradient"):
		return "forbidden-gradient"
	case match == "backdrop-filter":
		return "forbidden-backdrop-filter"
	case match == "text-shadow":
		return "forbidden-text-shadow"
	case match == "!important":
		return "forbidden-important"
	case match == "@angular/material":
		return "forbidden-angular-material"
	case match == "::ng-deep":
		return "forbidden-ng-deep"
	default:
		return "forbidden-css"
	}
}

func trimSnippet(line string, maxRunes int) string {
	trimmed := strings.TrimSpace(line)
	runes := []rune(trimmed)
	if len(runes) <= maxRunes {
		return trimmed
	}
	return string(runes[:maxRunes-1]) + "…"
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
