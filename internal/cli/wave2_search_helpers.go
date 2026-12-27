package cli

import (
	"fmt"
	"io"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codeindex"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func resolveSearchTargetsForCLI(ws config.Workspace) []codeindex.RepoTarget {
	if len(ws.Layers) == 0 {
		name := strings.TrimSpace(ws.Name)
		if name == "" {
			name = "main"
		}
		return []codeindex.RepoTarget{
			{
				LayerID:   "main",
				LayerName: name,
				RepoPath:  ws.Path,
			},
		}
	}

	seen := make(map[string]bool, len(ws.Layers))
	targets := make([]codeindex.RepoTarget, 0, len(ws.Layers))
	for _, l := range ws.Layers {
		resolved := config.ResolveLayerPath(ws.Path, l.Path, l.Role)
		if resolved == "" {
			continue
		}
		clean := filepath.Clean(resolved)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		name := strings.TrimSpace(l.Name)
		if name == "" {
			name = l.ID
		}
		targets = append(targets, codeindex.RepoTarget{
			LayerID:   l.ID,
			LayerName: name,
			RepoPath:  clean,
		})
	}
	if len(targets) == 0 {
		return []codeindex.RepoTarget{
			{
				LayerID:   "main",
				LayerName: fallbackDash(ws.Name),
				RepoPath:  ws.Path,
			},
		}
	}
	return targets
}

func filterCLITodos(items []codeindex.TodoItem, query, pathGlob string, useRegex, caseSensitive bool) ([]codeindex.TodoItem, error) {
	if strings.TrimSpace(query) == "" && strings.TrimSpace(pathGlob) == "" {
		if items == nil {
			return []codeindex.TodoItem{}, nil
		}
		return items, nil
	}

	var re *regexp.Regexp
	q := strings.TrimSpace(query)
	if q != "" && useRegex {
		pat := q
		if !caseSensitive && !strings.HasPrefix(pat, "(?i)") {
			pat = "(?i)" + pat
		}
		var err error
		re, err = regexp.Compile(pat)
		if err != nil {
			return nil, fmt.Errorf("ungültiger Regex %q: %w", query, err)
		}
	}

	glob := strings.TrimSpace(strings.ReplaceAll(pathGlob, "\\", "/"))
	glob = strings.TrimPrefix(strings.TrimPrefix(glob, "./"), "/")
	var globRe *regexp.Regexp
	globHasSlash := strings.Contains(glob, "/")
	if glob != "" {
		globRe = compileCLIGlobRegex(glob)
	}

	qLower := strings.ToLower(q)
	out := make([]codeindex.TodoItem, 0, len(items))
	for _, item := range items {
		if globRe != nil {
			rel := filepath.ToSlash(item.File)
			matched := false
			if globHasSlash {
				matched = globRe.MatchString(rel)
			} else {
				matched = globRe.MatchString(path.Base(rel)) || globRe.MatchString(rel)
			}
			if !matched {
				continue
			}
		}
		if q != "" {
			haystack := item.Kind + " " + item.File + " " + item.Text
			if re != nil {
				if !re.MatchString(haystack) {
					continue
				}
			} else if caseSensitive {
				if !strings.Contains(haystack, q) {
					continue
				}
			} else {
				if !strings.Contains(strings.ToLower(haystack), qLower) {
					continue
				}
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func compileCLIGlobRegex(glob string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(glob); i++ {
		c := glob[i]
		switch c {
		case '*':
			if i+1 < len(glob) && glob[i+1] == '*' {
				if i+2 < len(glob) && glob[i+2] == '/' {
					b.WriteString("(?:.*/)?")
					i += 2
				} else {
					b.WriteString(".*")
					i++
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil
	}
	return re
}

func printSearchMatchesReport(stdout io.Writer, absPath string, multiLayer bool, query, pathGlob string, useRegex, caseSensitive bool, matches []codeindex.SearchMatch) {
	fmt.Fprintf(stdout, "Zenit Ops Code-Suche: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	var opts []string
	if useRegex {
		opts = append(opts, "regex")
	}
	if caseSensitive {
		opts = append(opts, "case-sensitive")
	}
	if pathGlob != "" {
		opts = append(opts, "glob="+pathGlob)
	}
	optSuffix := ""
	if len(opts) > 0 {
		optSuffix = " (" + strings.Join(opts, ", ") + ")"
	}
	fmt.Fprintf(stdout, "  Suche:    %q%s\n", query, optSuffix)
	fmt.Fprintf(stdout, "  Treffer:  %d\n", len(matches))

	if len(matches) == 0 {
		fmt.Fprintln(stdout, "\n  Keine Treffer gefunden.")
		return
	}

	fmt.Fprintln(stdout)
	for _, m := range matches {
		prefix := ""
		if multiLayer && m.LayerName != "" {
			prefix = "[" + m.LayerName + "] "
		}
		for idx, before := range m.Before {
			ln := m.Line - len(m.Before) + idx
			fmt.Fprintf(stdout, "  %s%s:%d- %s\n", prefix, m.File, ln, before)
		}
		fmt.Fprintf(stdout, "  %s%s:%d: %s\n", prefix, m.File, m.Line, m.Text)
		for idx, after := range m.After {
			ln := m.Line + idx + 1
			fmt.Fprintf(stdout, "  %s%s:%d- %s\n", prefix, m.File, ln, after)
		}
	}
}

func printSearchTodosReport(stdout io.Writer, absPath string, multiLayer bool, query, pathGlob string, todos []codeindex.TodoItem) {
	fmt.Fprintf(stdout, "Zenit Ops TODO/FIXME-Scanner: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	counts := map[string]int{}
	for _, t := range todos {
		counts[strings.ToUpper(t.Kind)]++
	}
	fmt.Fprintf(stdout, "  Gefunden: %d (TODO: %d | FIXME: %d | HACK: %d | BUG: %d)\n",
		len(todos), counts["TODO"], counts["FIXME"], counts["HACK"], counts["BUG"])
	if query != "" || pathGlob != "" {
		fmt.Fprintf(stdout, "  Filter:   query=%q glob=%q\n", query, pathGlob)
	}

	if len(todos) == 0 {
		fmt.Fprintln(stdout, "\n  Keine TODO/FIXME/HACK/BUG-Marker gefunden.")
		return
	}

	fmt.Fprintln(stdout)
	for _, t := range todos {
		prefix := ""
		if multiLayer && t.LayerName != "" {
			prefix = "[" + t.LayerName + "] "
		}
		fmt.Fprintf(stdout, "  [%-5s] %s%s:%d — %s\n",
			strings.ToUpper(fallbackDash(t.Kind)), prefix, t.File, t.Line, t.Text)
	}
}
