package sshclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
)

func TestReadOnlyPolicyBlocksCommandRunners(t *testing.T) {
	ro := SSHGroup{Name: "RO", AccessMode: AccessReadOnly}
	for _, cmd := range []string{
		"sh -c reboot",
		"bash -c 'rm -rf /'",
		"xargs rm",
		"busybox rm -r /data",
		"env rm -rf /tmp/x",
		"env -s 'rm x'",
		"bash -v",
		"node -e 1",
		"python3 -c 1 --version",
		"nohup ls",
		"python3 -c 'import os'",
		"perl -e unlink",
		"kubectl -v 5 delete ns prod",
		"git --no-pager -p push",
		"docker --debug rm c1",
	} {
		if err := CheckGroupCommandAllowed(ro, cmd); err == nil {
			t.Errorf("read-only group MUST block %q", cmd)
		}
	}
	for _, cmd := range []string{
		"ls -la /var/log", "kubectl -v 5 get pods", "LANG=C df -h", "nice -n 5 uptime",
		"env", "node -v", "python3 -V", "python3 --version", "bash --version", "perl -v",
	} {
		if err := CheckGroupCommandAllowed(ro, cmd); err != nil {
			t.Errorf("read-only group should allow %q, got %v", cmd, err)
		}
	}
}

func TestKnownHostsRevokedRejectedAndAlgorithmsPreferred(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := ssh.NewPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
	store.knownHostsPath = filepath.Join(dir, "known_hosts")
	if err := os.WriteFile(store.knownHostsPath, []byte("10.0.0.30 "+line+"\n@revoked * "+line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h, err := store.Add(Host{Name: "n", Host: "10.0.0.30", Port: 22, User: "deploy"})
	if err != nil {
		t.Fatal(err)
	}
	if algs := preferredHostKeyAlgorithms(h, store.knownHostsPath); algs[0] != ssh.KeyAlgoECDSA256 {
		t.Fatalf("expected known_hosts key type first, got %v", algs)
	}

	h2, err := store.Add(Host{Name: "other", Host: "10.0.0.31", Port: 22, User: "deploy"})
	if err != nil {
		t.Fatal(err)
	}
	remote := &net.TCPAddr{IP: net.ParseIP("10.0.0.31"), Port: 22}
	if err := store.hostKeyCallback(h2)("10.0.0.31:22", remote, pub); err == nil {
		t.Fatal("revoked key must be rejected, not pinned via TOFU")
	}
	if got, _ := store.Get(h2.ID); got.HostKey != "" || got.HostKeyFingerprint != "" {
		t.Fatalf("revoked key must not be pinned: %+v", got)
	}
}

// newHardeningStore returns a store with a fresh managed key and no access to the real ~/.ssh or ssh-agent.
func newHardeningStore(t *testing.T) (*Store, SSHKey) {
	t.Helper()
	t.Setenv("SSH_AUTH_SOCK", "")
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.knownHostsPath = filepath.Join(dir, "known_hosts")
	key, err := store.GenerateEd25519Key("hardening", "h@zenit")
	if err != nil {
		t.Fatal(err)
	}
	return store, key
}

func addHostFor(t *testing.T, store *Store, key SSHKey, addr string) Host {
	t.Helper()
	hostStr, portStr, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(portStr)
	h, err := store.Add(Host{Name: "h", Host: hostStr, Port: port, User: "tester", KeyID: key.ID})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestSSHHandshakeHonorsContextDeadline(t *testing.T) {
	store, key := newHardeningStore(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		if c, aErr := ln.Accept(); aErr == nil {
			accepted <- c // accept the TCP connection but never speak SSH
		}
	}()
	h := addHostFor(t, store, key, ln.Addr().String())

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, _, runErr := store.RunRemoteCommand(ctx, h.ID, "uptime")
		done <- runErr
	}()
	select {
	case runErr := <-done:
		if runErr == nil {
			t.Fatal("expected handshake error against a silent server")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunRemoteCommand ignored the context deadline during the SSH handshake")
	}
	select {
	case c := <-accepted:
		_ = c.Close()
	default:
	}
}

func startTerminalWS(t *testing.T, onShell func(ch ssh.Channel, cols, rows uint32, ka *atomic.Int32) int) (wsURL string, handlerDone chan struct{}, cleanup func()) {
	t.Helper()
	store, key := newHardeningStore(t)
	authPub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(key.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	addr, _, stopSSH := startInProcessSSHServer(t, authPub, onShell)
	h := addHostFor(t, store, key, addr)
	handlerDone = make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(handlerDone)
		store.HandleTerminalWS(w, r, h.ID)
	}))
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws", handlerDone, func() {
		srv.Close()
		stopSSH()
	}
}

func waitConnected(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		var msg TerminalMessage
		if err := conn.ReadJSON(&msg); err != nil {
			t.Fatalf("waiting for connected status: %v", err)
		}
		if msg.Type == "status" && strings.HasPrefix(msg.Data, "Verbunden") {
			return
		}
	}
}

func TestHandleTerminalWSRejectsOversizedMessage(t *testing.T) {
	wsURL, handlerDone, cleanup := startTerminalWS(t, func(ch ssh.Channel, _, _ uint32, _ *atomic.Int32) int {
		_, _ = io.Copy(io.Discard, ch)
		return 0
	})
	defer cleanup()
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	waitConnected(t, conn)

	if err := conn.WriteJSON(TerminalMessage{Type: "input", Data: strings.Repeat("a", 2<<20)}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-handlerDone:
	case <-time.After(5 * time.Second):
		t.Fatal("oversized terminal message was accepted instead of closing the session")
	}
}

func TestHandleTerminalWSReleasesSessionWhenStdinBlocked(t *testing.T) {
	orig := sshKeepaliveInterval
	sshKeepaliveInterval = 40 * time.Millisecond
	defer func() { sshKeepaliveInterval = orig }()

	release := make(chan struct{})
	wsURL, handlerDone, cleanup := startTerminalWS(t, func(ssh.Channel, uint32, uint32, *atomic.Int32) int {
		<-release // never read stdin, so the SSH window fills up
		return 0
	})
	defer cleanup()
	defer close(release)

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitConnected(t, conn)
	chunk := strings.Repeat("x", 64<<10)
	for i := 0; i < 36; i++ { // > 2 MiB SSH channel window
		if err := conn.WriteJSON(TerminalMessage{Type: "input", Data: chunk}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(100 * time.Millisecond)
	_ = conn.Close()

	select {
	case <-handlerDone:
	case <-time.After(5 * time.Second):
		t.Fatal("terminal handler and SSH session leaked after the browser disconnected")
	}
}
