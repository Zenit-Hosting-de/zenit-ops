package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPIDLifecycleAndLinuxAutostart(t *testing.T) {
	dataDir := t.TempDir()
	if err := WritePID(dataDir, os.Getpid()); err != nil {
		t.Fatalf("WritePID: %v", err)
	}
	pid, err := ReadPID(dataDir)
	if err != nil || pid != os.Getpid() {
		t.Fatalf("ReadPID got %d, err %v", pid, err)
	}

	st := GetStatus(dataDir, 3333)
	if !st.Running || st.PID != os.Getpid() {
		t.Fatalf("expected running status for current PID, got %+v", st)
	}

	ClearPID(dataDir, os.Getpid())
	if _, err := ReadPID(dataDir); err == nil {
		t.Fatal("expected PID file to be removed")
	}

	// Test autostart install & uninstall isolated via XDG_CONFIG_HOME
	tmpCfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpCfg)

	unitPath, err := InstallAutostart("/usr/local/bin/zenit-ops", "0.0.0.0", 3333)
	if err != nil {
		t.Fatalf("InstallAutostart: %v", err)
	}
	raw, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatalf("expected autostart file at %s: %v", unitPath, err)
	}
	if !strings.Contains(string(raw), "--headless") || !strings.Contains(string(raw), "3333") {
		t.Fatalf("unexpected autostart unit content:\n%s", string(raw))
	}

	st2 := GetStatus(dataDir, 3333)
	if !st2.AutostartEnabled || !strings.HasPrefix(st2.AutostartPath, filepath.Clean(tmpCfg)) {
		t.Fatalf("expected AutostartEnabled=true, got %+v", st2)
	}

	if err := UninstallAutostart(); err != nil {
		t.Fatalf("UninstallAutostart: %v", err)
	}
	st3 := GetStatus(dataDir, 3333)
	if st3.AutostartEnabled {
		t.Fatal("expected AutostartEnabled=false after uninstall")
	}
}
