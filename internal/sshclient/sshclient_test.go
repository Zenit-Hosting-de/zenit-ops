package sshclient

import (
	"os"
	"strings"
	"testing"
)

func TestSSHHostPersistenceKeyOnly(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	h, err := store.Add(Host{
		Name:    "Prod Node 01",
		Host:    "10.0.10.5",
		Port:    2222,
		User:    "deploy",
		KeyPath: "~/.ssh/id_ed25519",
	})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if h.ID == "" || h.Port != 2222 {
		t.Fatalf("unexpected host: %+v", h)
	}

	raw, err := os.ReadFile(store.filePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(raw)), "password") {
		t.Fatalf("hosts.json must never contain password fields: %s", string(raw))
	}

	// Reload
	store2, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(store2.List()) != 1 || store2.List()[0].Name != "Prod Node 01" {
		t.Fatalf("expected persisted host on reload, got %+v", store2.List())
	}
}
