package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// maxMemoryPromptChars caps the rendered project memory block injected into prompts.
	maxMemoryPromptChars = 2500

	memoryTemplateHeader = "# Projekt-Gedächtnis (Zenit Ops)\n\n" +
		"_Kuratierte Architektur-Entscheidungen, Konventionen und wiederkehrende Erkenntnisse dieses Workspaces._\n\n" +
		"## Einträge\n"
)

var memoryMu sync.Mutex

// WorkspaceMemory represents the curated per-workspace memory stored in .agent/memory.md.
type WorkspaceMemory struct {
	WorkspaceID string `json:"workspaceId"`
	Path        string `json:"path"`
	Content     string `json:"content"`
	Exists      bool   `json:"exists"`
}

// MemoryFilePath returns the canonical project memory file path (<workspacePath>/.agent/memory.md).
func MemoryFilePath(workspacePath string) string {
	clean := strings.TrimSpace(workspacePath)
	if clean == "" {
		return ""
	}
	return filepath.Join(clean, AgentDirName, "memory.md")
}

// ReadMemory reads <workspacePath>/.agent/memory.md, automatically migrating legacy .agents/ if present.
func ReadMemory(workspaceID, workspacePath string) WorkspaceMemory {
	path := MemoryFilePath(workspacePath)
	mem := WorkspaceMemory{
		WorkspaceID: workspaceID,
		Path:        path,
		Content:     "",
		Exists:      false,
	}
	if path == "" || IsProtectedPath(workspacePath) || IsProtectedPath(path) {
		return mem
	}
	ensureLegacyAgentsDirMigrated(workspacePath)
	raw, err := os.ReadFile(path)
	if err != nil {
		return mem
	}
	mem.Content = string(raw)
	mem.Exists = true
	return mem
}

// WriteMemory writes <workspacePath>/.agent/memory.md atomically, creating .agent/ if missing.
func WriteMemory(workspaceID, workspacePath, content string) (WorkspaceMemory, error) {
	path, err := validateMemoryTarget(workspacePath)
	if err != nil {
		return WorkspaceMemory{}, err
	}

	memoryMu.Lock()
	defer memoryMu.Unlock()

	ensureLegacyAgentsDirMigrated(workspacePath)

	if err := writeMemoryFileAtomic(path, content); err != nil {
		return WorkspaceMemory{}, err
	}
	return WorkspaceMemory{
		WorkspaceID: workspaceID,
		Path:        path,
		Content:     content,
		Exists:      true,
	}, nil
}

// AppendMemoryEntry appends a dated bullet entry to <workspacePath>/.agent/memory.md,
// initializing a template header if the file does not yet exist or is empty.
func AppendMemoryEntry(workspaceID, workspacePath, category, entry string) (WorkspaceMemory, error) {
	path, err := validateMemoryTarget(workspacePath)
	if err != nil {
		return WorkspaceMemory{}, err
	}

	cleanEntry := sanitizeMemoryEntry(entry)
	if cleanEntry == "" {
		return WorkspaceMemory{}, errors.New("Memory-Eintrag darf nicht leer sein")
	}

	cleanCategory := sanitizeMemoryCategory(category)

	memoryMu.Lock()
	defer memoryMu.Unlock()

	ensureLegacyAgentsDirMigrated(workspacePath)

	var existing string
	if raw, readErr := os.ReadFile(path); readErr == nil {
		existing = string(raw)
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return WorkspaceMemory{}, readErr
	}

	var sb strings.Builder
	if strings.TrimSpace(existing) == "" {
		sb.WriteString(memoryTemplateHeader)
	} else {
		sb.WriteString(existing)
		if !strings.HasSuffix(existing, "\n") {
			sb.WriteString("\n")
		}
	}

	dateStamp := time.Now().Format("2006-01-02")
	fmt.Fprintf(&sb, "- [%s] **[%s]** %s\n", dateStamp, cleanCategory, cleanEntry)

	updated := sb.String()
	if err := writeMemoryFileAtomic(path, updated); err != nil {
		return WorkspaceMemory{}, err
	}
	return WorkspaceMemory{
		WorkspaceID: workspaceID,
		Path:        path,
		Content:     updated,
		Exists:      true,
	}, nil
}

// RenderMemoryPromptBlock returns a compact prompt block for .agent/memory.md capped at 2500 characters,
// or an empty string if the memory file does not exist or has no content.
func RenderMemoryPromptBlock(workspacePath string) string {
	mem := ReadMemory("", workspacePath)
	body := strings.TrimSpace(mem.Content)
	if !mem.Exists || body == "" {
		return ""
	}

	const header = "## Projekt-Gedächtnis (.agent/memory.md)\n"
	const suffix = "\n"
	const ellipsis = "\n... (gekürzt)\n"

	full := header + body + suffix
	if utf8.RuneCountInString(full) <= maxMemoryPromptChars {
		return full
	}

	budget := maxMemoryPromptChars - utf8.RuneCountInString(header) - utf8.RuneCountInString(ellipsis)
	if budget <= 0 {
		return truncateRunes(header, maxMemoryPromptChars)
	}
	truncatedBody := strings.TrimRight(truncateRunes(body, budget), " \t\r\n")
	return header + truncatedBody + ellipsis
}

func validateMemoryTarget(workspacePath string) (string, error) {
	clean := strings.TrimSpace(workspacePath)
	if clean == "" {
		return "", errors.New("workspace path is required")
	}
	path := MemoryFilePath(clean)
	if IsProtectedPath(clean) || IsProtectedPath(path) {
		return "", ErrProtectedPath
	}
	return path, nil
}

func writeMemoryFileAtomic(path, content string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create %s dir: %w", AgentDirName, err)
	}

	tmp, err := os.CreateTemp(dir, ".memory-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp memory file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp memory file: %w", err)
	}
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp memory file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp memory file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename memory file: %w", err)
	}
	cleanup = false
	return nil
}

func sanitizeMemoryCategory(category string) string {
	c := strings.TrimSpace(category)
	c = strings.ReplaceAll(c, "\r\n", " ")
	c = strings.ReplaceAll(c, "\n", " ")
	c = strings.Trim(c, "[]")
	c = strings.TrimSpace(c)
	if c == "" {
		return "Notiz"
	}
	return c
}

func sanitizeMemoryEntry(entry string) string {
	e := strings.ReplaceAll(entry, "\r\n", "\n")
	e = strings.ReplaceAll(e, "\n", " ")
	return strings.TrimSpace(e)
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	count := 0
	for idx := range s {
		if count == max {
			return s[:idx]
		}
		count++
	}
	return s
}
