package codegraph

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	cacheFileName      = "cache.json"
	cacheSchemaVersion = 2
)

type cachedFileEntry struct {
	RelPath         string      `json:"relPath"`
	Size            int64       `json:"size"`
	ModTimeUnixNano int64       `json:"modTimeUnixNano"`
	SHA256          string      `json:"sha256"`
	Parsed          *parsedFile `json:"parsed"`
}

type parseCache struct {
	Version int                        `json:"version"`
	Entries map[string]cachedFileEntry `json:"entries"`
}

func newParseCache() *parseCache {
	return &parseCache{
		Version: cacheSchemaVersion,
		Entries: make(map[string]cachedFileEntry),
	}
}

// loadParseCache loads the incremental parse cache from <rootPath>/.zenit-graph/cache.json.
// Returns an empty cache gracefully on missing, unreadable, corrupt, or version-mismatched files.
// Never touches .claude/ or CLAUDE.md paths.
func loadParseCache(rootPath string) *parseCache {
	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" || config.IsProtectedClaudePath(cleanRoot) {
		return newParseCache()
	}

	target := filepath.Join(cleanRoot, graphDirName, cacheFileName)
	if config.IsProtectedClaudePath(target) {
		return newParseCache()
	}

	raw, err := os.ReadFile(target)
	if err != nil || len(raw) == 0 {
		return newParseCache()
	}

	var c parseCache
	if err := json.Unmarshal(raw, &c); err != nil {
		return newParseCache()
	}
	if c.Version != cacheSchemaVersion {
		return newParseCache()
	}
	if c.Entries == nil {
		c.Entries = make(map[string]cachedFileEntry)
	}
	return &c
}

// saveParseCache persists the incremental parse cache atomically to <rootPath>/.zenit-graph/cache.json.
// Respects config.IsProtectedClaudePath and never writes inside protected Claude directories.
func saveParseCache(rootPath string, c *parseCache) error {
	if c == nil {
		return nil
	}
	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" || config.IsProtectedClaudePath(cleanRoot) {
		return config.ErrProtectedPath
	}

	dir := filepath.Join(cleanRoot, graphDirName)
	target := filepath.Join(dir, cacheFileName)
	if config.IsProtectedClaudePath(dir) || config.IsProtectedClaudePath(target) {
		return config.ErrProtectedPath
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	out := parseCache{
		Version: cacheSchemaVersion,
		Entries: c.Entries,
	}
	if out.Entries == nil {
		out.Entries = make(map[string]cachedFileEntry)
	}

	data, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return writeFileAtomic(target, data, 0o644)
}

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// isCacheFastPathHit returns true if size and modification time match an already parsed entry,
// allowing an instant cache hit without reading the file's bytes from disk.
func isCacheFastPathHit(entry cachedFileEntry, size int64, modTimeUnixNano int64) bool {
	return entry.Parsed != nil &&
		entry.Size == size &&
		entry.ModTimeUnixNano == modTimeUnixNano
}

// checkCacheContentHash computes the SHA-256 digest of raw bytes and returns (hash, true)
// if the cached entry matches the exact content hash even when mtime changed.
func checkCacheContentHash(entry cachedFileEntry, raw []byte) (string, bool) {
	hash := sha256Hex(raw)
	matched := entry.Parsed != nil && entry.SHA256 != "" && entry.SHA256 == hash
	return hash, matched
}
