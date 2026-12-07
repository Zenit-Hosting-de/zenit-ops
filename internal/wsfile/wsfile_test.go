package wsfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCleanID(t *testing.T) {
	for _, bad := range []string{"", " ", ".", "..", "a/b", `a\b`, "../x", " .. "} {
		if _, ok := CleanID(bad); ok {
			t.Errorf("CleanID(%q) accepted", bad)
		}
	}
	if id, ok := CleanID(" ws-1_a.b "); !ok || id != "ws-1_a.b" {
		t.Errorf("CleanID valid id = %q, %v", id, ok)
	}
}

func TestStampAndLock(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ws.json")
	if !Stat(p).Equal(Stamp{}) {
		t.Fatal("missing file should equal zero stamp")
	}
	if err := os.WriteFile(p, []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if Stat(p).Equal(Stamp{}) || !Stat(p).Equal(Stat(p)) {
		t.Fatal("existing file stamp mismatch")
	}
	unlock, err := AcquireLock(p+".lock", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AcquireLock(p+".lock", 20e6, 0); err == nil {
		t.Fatal("second lock should time out")
	}
	unlock()
	if _, err := os.Stat(p + ".lock"); !os.IsNotExist(err) {
		t.Fatal("unlock should remove lockfile")
	}
}

func TestStampDetectsSameSizeRewriteWithSameMtime(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ws.json")
	if err := os.WriteFile(p, []byte(`[{"a":1}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	before := Stat(p)
	if err := os.WriteFile(p, []byte(`[{"b":2}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if before.Equal(Stat(p)) {
		t.Fatal("same-size rewrite with restored mtime not detected")
	}
}
