package server

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLoadAPIStudioDotEnvPreviewVarsIgnoresDeviceSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no /dev/zero")
	}
	ws := t.TempDir()
	if err := os.Symlink("/dev/zero", filepath.Join(ws, ".env")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ws, ".env.local"), []byte("API_HOST=localhost\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	vars := loadAPIStudioDotEnvPreviewVars(ws)
	if vars["API_HOST"] != "localhost" {
		t.Fatalf("regular .env.local not read: %v", vars)
	}
}
