package gitops

import (
	"strconv"
	"strings"
)

type parsedPorcelainV2 struct {
	Branch     string
	HeadOID    string
	HeadShort  string
	Unborn     bool
	Detached   bool
	Upstream   string
	Ahead      int
	Behind     int
	Staged     []FileChange
	Unstaged   []FileChange
	Untracked  []FileChange
	Conflicted []FileChange
	Files      []FileChange
	ShortLines []string
}

// parsePorcelainV2Z parses the NUL-delimited output of:
//
//	git -c core.quotepath=false status --porcelain=v2 --branch -uall -z
func parsePorcelainV2Z(raw string) parsedPorcelainV2 {
	res := parsedPorcelainV2{
		Staged:     []FileChange{},
		Unstaged:   []FileChange{},
		Untracked:  []FileChange{},
		Conflicted: []FileChange{},
		Files:      []FileChange{},
	}
	if raw == "" {
		return res
	}

	tokens := strings.Split(raw, "\x00")
	for i := 0; i < len(tokens); i++ {
		rec := tokens[i]
		if rec == "" {
			continue
		}

		switch {
		case strings.HasPrefix(rec, "# "):
			parsePorcelainV2Header(rec, &res)

		case strings.HasPrefix(rec, "1 "):
			// 1 <XY> <sub> <mH> <mI> <mW> <hH> <hI> <path>
			parts := strings.SplitN(rec, " ", 9)
			if len(parts) < 9 || len(parts[1]) < 2 {
				continue
			}
			xy := parts[1]
			x := normalizeV2XY(xy[0])
			y := normalizeV2XY(xy[1])
			path := parts[8]
			fc := FileChange{
				Status:         strings.TrimSpace(x + y),
				Path:           path,
				IndexStatus:    x,
				WorktreeStatus: y,
				Staged:         x != " ",
				Unstaged:       y != " ",
			}
			if fc.Staged {
				res.Staged = append(res.Staged, fc)
			}
			if fc.Unstaged {
				res.Unstaged = append(res.Unstaged, fc)
			}
			res.Files = append(res.Files, fc)
			res.ShortLines = append(res.ShortLines, x+y+" "+path)

		case strings.HasPrefix(rec, "2 "):
			// 2 <XY> <sub> <mH> <mI> <mW> <hH> <hI> <X><score> <path>\0<origPath>\0
			parts := strings.SplitN(rec, " ", 10)
			if len(parts) < 10 || len(parts[1]) < 2 {
				continue
			}
			xy := parts[1]
			x := normalizeV2XY(xy[0])
			y := normalizeV2XY(xy[1])
			path := parts[9]
			origPath := ""
			if i+1 < len(tokens) {
				i++
				origPath = tokens[i]
			}
			fc := FileChange{
				Status:         strings.TrimSpace(x + y),
				Path:           path,
				OldPath:        origPath,
				IndexStatus:    x,
				WorktreeStatus: y,
				Staged:         x != " ",
				Unstaged:       y != " ",
			}
			if fc.Staged {
				res.Staged = append(res.Staged, fc)
			}
			if fc.Unstaged {
				res.Unstaged = append(res.Unstaged, fc)
			}
			res.Files = append(res.Files, fc)
			if origPath != "" {
				res.ShortLines = append(res.ShortLines, x+y+" "+origPath+" -> "+path)
			} else {
				res.ShortLines = append(res.ShortLines, x+y+" "+path)
			}

		case strings.HasPrefix(rec, "u "):
			// u <XY> <sub> <m1> <m2> <m3> <mW> <h1> <h2> <h3> <path>
			parts := strings.SplitN(rec, " ", 11)
			if len(parts) < 11 || len(parts[1]) < 2 {
				continue
			}
			xy := parts[1]
			x := normalizeV2XY(xy[0])
			y := normalizeV2XY(xy[1])
			path := parts[10]
			fc := FileChange{
				Status:         strings.TrimSpace(x + y),
				Path:           path,
				IndexStatus:    x,
				WorktreeStatus: y,
				Conflicted:     true,
			}
			res.Conflicted = append(res.Conflicted, fc)
			res.Files = append(res.Files, fc)
			res.ShortLines = append(res.ShortLines, x+y+" "+path)

		case strings.HasPrefix(rec, "? "):
			path := rec[2:]
			fc := FileChange{
				Status:         "??",
				Path:           path,
				IndexStatus:    "?",
				WorktreeStatus: "?",
				Untracked:      true,
			}
			res.Untracked = append(res.Untracked, fc)
			res.Files = append(res.Files, fc)
			res.ShortLines = append(res.ShortLines, "?? "+path)

		case strings.HasPrefix(rec, "! "):
			// Ignored file entry; intentionally skipped.
		}
	}

	return res
}

func parsePorcelainV2Header(rec string, res *parsedPorcelainV2) {
	switch {
	case strings.HasPrefix(rec, "# branch.oid "):
		oid := strings.TrimSpace(strings.TrimPrefix(rec, "# branch.oid "))
		if oid == "(initial)" {
			res.Unborn = true
		} else if oid != "" {
			res.HeadOID = oid
			if len(oid) >= 7 {
				res.HeadShort = oid[:7]
			} else {
				res.HeadShort = oid
			}
		}
	case strings.HasPrefix(rec, "# branch.head "):
		head := strings.TrimSpace(strings.TrimPrefix(rec, "# branch.head "))
		if head == "(detached)" {
			res.Detached = true
			res.Branch = "HEAD"
		} else {
			res.Branch = head
		}
	case strings.HasPrefix(rec, "# branch.upstream "):
		res.Upstream = strings.TrimSpace(strings.TrimPrefix(rec, "# branch.upstream "))
	case strings.HasPrefix(rec, "# branch.ab "):
		ab := strings.Fields(strings.TrimPrefix(rec, "# branch.ab "))
		if len(ab) >= 2 {
			if a, err := strconv.Atoi(strings.TrimPrefix(ab[0], "+")); err == nil {
				res.Ahead = a
			}
			if b, err := strconv.Atoi(strings.TrimPrefix(ab[1], "-")); err == nil {
				res.Behind = b
			}
		}
	}
}

func normalizeV2XY(b byte) string {
	if b == '.' {
		return " "
	}
	return string(b)
}
