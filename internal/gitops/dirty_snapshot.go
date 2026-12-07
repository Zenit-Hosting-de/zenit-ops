package gitops

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// SnapshotDirtyFiles maps each changed path in dir to its git status; nil outside a git repo.
func SnapshotDirtyFiles(dir string) map[string]string {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	st := Status(ctx, dir)
	if !st.IsGitRepo {
		return nil
	}
	out := make(map[string]string, len(st.ChangedFiles))
	for _, ch := range st.ChangedFiles {
		out[ch.Path] = ch.Status
	}
	return out
}

// IsEphemeralReadOnlyPath reports scratch/tooling paths a read-only agent may touch without a violation.
func IsEphemeralReadOnlyPath(raw string) bool {
	p := strings.ToLower(filepath.ToSlash(strings.TrimSpace(raw)))
	p = strings.TrimPrefix(p, "./")
	if p == "" {
		return true
	}
	base := filepath.Base(p)
	switch base {
	case "handoff.md", "contracts.md", ".ds_store", "thumbs.db":
		return true
	}
	for _, ext := range []string{".log", ".tmp", ".jsonl", ".pid", ".bak"} {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}
	for _, prefix := range []string{
		".zenit-graph/", ".agent/", ".claude/", ".cursor/", ".angular/", ".cache/",
		"state/", "logs/", "bin/", "obj/", "dist/", "coverage/", "testresults/", "node_modules/",
	} {
		if strings.HasPrefix(p, prefix) || strings.Contains(p, "/"+prefix) {
			return true
		}
	}
	return false
}

// DiffDirtySnapshots returns the sorted non-ephemeral paths that are new or changed status in after.
func DiffDirtySnapshots(before, after map[string]string) []string {
	var changed []string
	for p, st := range after {
		if IsEphemeralReadOnlyPath(p) {
			continue
		}
		if prev, ok := before[p]; !ok || prev != st {
			changed = append(changed, p)
		}
	}
	sort.Strings(changed)
	return changed
}
