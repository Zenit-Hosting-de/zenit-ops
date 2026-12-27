package sshclient

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func parseHostPort(t *testing.T, addr string) (string, int) {
	t.Helper()
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("SplitHostPort(%q): %v", addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("Atoi(%q): %v", portStr, err)
	}
	return host, port
}

func startExtraSSHServer(
	t *testing.T,
	authorizedPub ssh.PublicKey,
	onExec func(ch ssh.Channel, cmd string) int,
	onShell func(ch ssh.Channel, cols, rows uint32) int,
	allowDirectTCPIP bool,
) (addr string, hostPub ssh.PublicKey, cleanup func()) {
	t.Helper()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatal(err)
	}

	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if authorizedPub != nil && bytes.Equal(key.Marshal(), authorizedPub.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, os.ErrPermission
		},
	}
	cfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			raw, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			wg.Add(1)
			go func(c net.Conn) {
				defer wg.Done()
				defer c.Close()
				sConn, chans, reqs, hsErr := ssh.NewServerConn(c, cfg)
				if hsErr != nil {
					return
				}
				defer sConn.Close()

				go func() {
					for req := range reqs {
						if req.WantReply {
							_ = req.Reply(true, nil)
						}
					}
				}()

				for newCh := range chans {
					switch newCh.ChannelType() {
					case "direct-tcpip":
						if !allowDirectTCPIP {
							_ = newCh.Reject(ssh.Prohibited, "direct-tcpip disabled")
							continue
						}
						targetAddr, ok := parseDirectTCPIPPayload(newCh.ExtraData())
						if !ok || strings.HasPrefix(targetAddr, "reject.invalid:") {
							_ = newCh.Reject(ssh.ConnectionFailed, "rejected target")
							continue
						}
						targetConn, dialErr := net.DialTimeout("tcp", targetAddr, 2*time.Second)
						if dialErr != nil {
							_ = newCh.Reject(ssh.ConnectionFailed, dialErr.Error())
							continue
						}
						ch, chReqs, chErr := newCh.Accept()
						if chErr != nil {
							_ = targetConn.Close()
							continue
						}
						go ssh.DiscardRequests(chReqs)
						go func(sshCh ssh.Channel, remote net.Conn) {
							defer sshCh.Close()
							defer remote.Close()
							var pipeWG sync.WaitGroup
							pipeWG.Add(2)
							go func() {
								defer pipeWG.Done()
								_, _ = io.Copy(remote, sshCh)
								if cw, ok := remote.(interface{ CloseWrite() error }); ok {
									_ = cw.CloseWrite()
								}
							}()
							go func() {
								defer pipeWG.Done()
								_, _ = io.Copy(sshCh, remote)
								_ = sshCh.CloseWrite()
							}()
							pipeWG.Wait()
						}(ch, targetConn)

					case "session":
						ch, chReqs, chErr := newCh.Accept()
						if chErr != nil {
							return
						}
						go func() {
							defer ch.Close()
							var cols, rows uint32
							for req := range chReqs {
								switch req.Type {
								case "pty-req":
									if len(req.Payload) >= 4 {
										termLen := binary.BigEndian.Uint32(req.Payload[:4])
										off := 4 + int(termLen)
										if len(req.Payload) >= off+8 {
											cols = binary.BigEndian.Uint32(req.Payload[off : off+4])
											rows = binary.BigEndian.Uint32(req.Payload[off+4 : off+8])
										}
									}
									_ = req.Reply(true, nil)
								case "exec":
									var cmdStr string
									if len(req.Payload) >= 4 {
										n := binary.BigEndian.Uint32(req.Payload[:4])
										if len(req.Payload) >= 4+int(n) {
											cmdStr = string(req.Payload[4 : 4+n])
										}
									}
									_ = req.Reply(true, nil)
									exitCode := 0
									if onExec != nil {
										exitCode = onExec(ch, cmdStr)
									} else {
										_, _ = ch.Write([]byte("exec:" + cmdStr))
									}
									var statusPayload [4]byte
									binary.BigEndian.PutUint32(statusPayload[:], uint32(exitCode))
									_, _ = ch.SendRequest("exit-status", false, statusPayload[:])
									return
								case "shell":
									_ = req.Reply(true, nil)
									exitCode := 0
									if onShell != nil {
										exitCode = onShell(ch, cols, rows)
									}
									var statusPayload [4]byte
									binary.BigEndian.PutUint32(statusPayload[:], uint32(exitCode))
									_, _ = ch.SendRequest("exit-status", false, statusPayload[:])
									return
								default:
									if req.WantReply {
										_ = req.Reply(true, nil)
									}
								}
							}
						}()
					default:
						_ = newCh.Reject(ssh.UnknownChannelType, "unsupported")
					}
				}
			}(raw)
		}
	}()

	return ln.Addr().String(), hostSigner.PublicKey(), func() {
		_ = ln.Close()
		wg.Wait()
	}
}

func parseDirectTCPIPPayload(payload []byte) (string, bool) {
	if len(payload) < 8 {
		return "", false
	}
	hostLen := int(binary.BigEndian.Uint32(payload[:4]))
	if len(payload) < 4+hostLen+4 {
		return "", false
	}
	host := string(payload[4 : 4+hostLen])
	port := binary.BigEndian.Uint32(payload[4+hostLen : 8+hostLen])
	return net.JoinHostPort(host, strconv.Itoa(int(port))), true
}

func readSSHPubKey(t *testing.T, pubLine string) ssh.PublicKey {
	t.Helper()
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(pubLine))
	if err != nil {
		t.Fatalf("ParseAuthorizedKey: %v", err)
	}
	return pub
}

func TestGroupLoadAndCRUDEdgeCases(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	if len(store.ListGroups()) != 0 {
		t.Fatalf("expected empty groups list, got %+v", store.ListGroups())
	}
	if _, ok := store.GetGroup("sshgrp-missing"); ok {
		t.Fatal("expected GetGroup to return false for missing ID")
	}
	if err := store.DeleteGroup("sshgrp-missing"); err == nil {
		t.Fatal("expected error deleting missing group")
	}
	if _, err := store.UpsertGroup(SSHGroup{Name: "   "}); err == nil {
		t.Fatal("expected error for blank group name")
	}

	h1, err := store.Add(Host{Name: "Node 1", Host: "10.1.0.1", Port: 22, User: "ops"})
	if err != nil {
		t.Fatal(err)
	}
	h2, err := store.Add(Host{Name: "Node 2", Host: "10.1.0.2", Port: 22, User: "ops"})
	if err != nil {
		t.Fatal(err)
	}

	// Upsert with explicit ID, invalid AccessMode (defaults to read-only), and duplicates/whitespace.
	created, err := store.UpsertGroup(SSHGroup{
		ID:              "  grp-custom  ",
		Name:            "  Edge Nodes  ",
		Description:     "  EU edge  ",
		DefaultKeyID:    "  key-1  ",
		HostIDs:         []string{h1.ID, " ", h1.ID, h2.ID},
		AccessMode:      "bogus-mode",
		AllowedCommands: []string{" uptime ", "uptime", ""},
		BlockedCommands: []string{" reboot ", "reboot", " "},
	})
	if err != nil {
		t.Fatalf("UpsertGroup create explicit ID: %v", err)
	}
	if created.ID != "grp-custom" || created.Name != "Edge Nodes" || created.Description != "EU edge" || created.DefaultKeyID != "key-1" {
		t.Fatalf("unexpected trimmed group fields: %+v", created)
	}
	if created.AccessMode != AccessReadOnly {
		t.Fatalf("expected invalid accessMode to default to read-only, got %q", created.AccessMode)
	}
	if !slices.Equal(created.HostIDs, []string{h1.ID, h2.ID}) {
		t.Fatalf("unexpected deduplicated HostIDs: %+v", created.HostIDs)
	}
	if !slices.Equal(created.AllowedCommands, []string{"uptime"}) || !slices.Equal(created.BlockedCommands, []string{"reboot"}) {
		t.Fatalf("unexpected cleaned command lists: allowed=%+v blocked=%+v", created.AllowedCommands, created.BlockedCommands)
	}

	// Defensive slice copies in ListGroups and GetGroup.
	listed := store.ListGroups()
	listed[0].HostIDs[0] = "mutated"
	listed[0].AllowedCommands[0] = "mutated"
	listed[0].BlockedCommands[0] = "mutated"
	fetched, ok := store.GetGroup("grp-custom")
	if !ok {
		t.Fatal("expected grp-custom to exist")
	}
	if fetched.HostIDs[0] == "mutated" || fetched.AllowedCommands[0] == "mutated" || fetched.BlockedCommands[0] == "mutated" {
		t.Fatalf("ListGroups did not return defensive copies: %+v", fetched)
	}
	fetched.HostIDs[0] = "mutated2"
	refetched, _ := store.GetGroup("grp-custom")
	if refetched.HostIDs[0] == "mutated2" {
		t.Fatalf("GetGroup did not return defensive copies: %+v", refetched)
	}

	// Update existing group: preserves CreatedAt, switches to read-write, removes h2.
	updated, err := store.UpsertGroup(SSHGroup{
		ID:         "grp-custom",
		Name:       "Edge Nodes RW",
		HostIDs:    []string{h1.ID},
		AccessMode: AccessReadWrite,
	})
	if err != nil {
		t.Fatalf("UpsertGroup update: %v", err)
	}
	if !updated.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("expected CreatedAt preserved (%v), got %v", created.CreatedAt, updated.CreatedAt)
	}
	if updated.AccessMode != AccessReadWrite {
		t.Fatalf("expected read-write mode, got %q", updated.AccessMode)
	}
	if gotH2, _ := store.Get(h2.ID); len(gotH2.GroupIDs) != 0 {
		t.Fatalf("expected h2 removed from group, got %+v", gotH2.GroupIDs)
	}

	// DeleteGroup cleans up Host.GroupIDs and persists.
	if err := store.DeleteGroup("grp-custom"); err != nil {
		t.Fatalf("DeleteGroup: %v", err)
	}
	if gotH1, _ := store.Get(h1.ID); len(gotH1.GroupIDs) != 0 {
		t.Fatalf("expected h1 GroupIDs cleared after DeleteGroup, got %+v", gotH1.GroupIDs)
	}
	reloaded, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.ListGroups()) != 0 {
		t.Fatalf("expected deleted group gone after reload, got %+v", reloaded.ListGroups())
	}

	// loadGroups handles JSON null, malformed JSON, and read error (directory).
	if err := os.WriteFile(store.groupsFile, []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.loadGroups(); err != nil {
		t.Fatalf("loadGroups(null): %v", err)
	}
	if store.groups == nil || len(store.groups) != 0 {
		t.Fatalf("expected empty non-nil groups slice, got %#v", store.groups)
	}
	if err := os.WriteFile(store.groupsFile, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.loadGroups(); err == nil {
		t.Fatal("expected error for malformed ssh_groups.json")
	}
	badDir := filepath.Join(t.TempDir(), "groups_dir")
	if err := os.Mkdir(badDir, 0o700); err != nil {
		t.Fatal(err)
	}
	store.groupsFile = badDir
	if err := store.loadGroups(); err == nil {
		t.Fatal("expected read error when groupsFile is a directory")
	}
}

func TestGroupInheritedKeyResolution(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)

	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	keyFallbackGrp, err := store.GenerateEd25519Key("Second Group Key", "grp2@zenit")
	if err != nil {
		t.Fatal(err)
	}
	h, err := store.Add(Host{
		Name:  "MultiGroup Node",
		Host:  "10.2.0.1",
		Port:  22,
		User:  "ops",
		KeyID: "key-does-not-exist",
	})
	if err != nil {
		t.Fatal(err)
	}
	gEmpty, err := store.UpsertGroup(SSHGroup{
		Name:         "NoKey Group",
		DefaultKeyID: "missing-key-id",
		HostIDs:      []string{h.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	gWithKey, err := store.UpsertGroup(SSHGroup{
		Name:         "Fallback Group",
		DefaultKeyID: keyFallbackGrp.ID,
		HostIDs:      []string{h.ID},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Host.KeyID doesn't match and first group's DefaultKeyID doesn't match -> inherits second group's key.
	reloaded, _ := store.Get(h.ID)
	if !slices.Equal(reloaded.GroupIDs, []string{gEmpty.ID, gWithKey.ID}) {
		t.Fatalf("expected host in both groups, got %+v", reloaded.GroupIDs)
	}
	gotPath, gotLabel := store.ResolveHostKeyPath(reloaded)
	if gotPath != keyFallbackGrp.PrivateKeyPath || gotLabel != "Second Group Key (Gruppe Fallback Group)" {
		t.Fatalf("unexpected inherited key: path=%q label=%q", gotPath, gotLabel)
	}

	// Host with ~/.ssh KeyPath expands HOME.
	hCustomPath := Host{KeyPath: "~/.ssh/custom_id"}
	gotPath, gotLabel = store.ResolveHostKeyPath(hCustomPath)
	wantCustom := filepath.Join(fakeHome, ".ssh", "custom_id")
	if gotPath != wantCustom || gotLabel != "~/.ssh/custom_id" {
		t.Fatalf("unexpected custom KeyPath resolution: path=%q label=%q", gotPath, gotLabel)
	}

	// Host with no KeyID, no group key, and blank KeyPath falls back to ~/.ssh/id_ed25519.
	gotPath, gotLabel = store.ResolveHostKeyPath(Host{})
	wantDefault := filepath.Join(fakeHome, ".ssh", "id_ed25519")
	if gotPath != wantDefault || gotLabel != "~/.ssh/id_ed25519" {
		t.Fatalf("unexpected default key resolution: path=%q label=%q", gotPath, gotLabel)
	}
}

func TestGroupCommandValidationComprehensive(t *testing.T) {
	ro := SSHGroup{Name: "RO", AccessMode: AccessReadOnly}
	rw := SSHGroup{Name: "RW", AccessMode: AccessReadWrite}
	rwAllow := SSHGroup{
		Name:            "RW-Allow",
		AccessMode:      AccessReadWrite,
		AllowedCommands: []string{"  ", "ls", "ps"},
		BlockedCommands: []string{"   ", "forbidden-token"},
	}

	// All defaultBlockedSSHPatterns blocked even in RW mode.
	for _, pat := range defaultBlockedSSHPatterns {
		if err := CheckGroupCommandAllowed(rw, "echo "+strings.ToUpper(pat)); err == nil {
			t.Errorf("expected global block for %q in read-write mode", pat)
		}
	}

	// RW without allowlist permits shell metacharacters.
	if err := CheckGroupCommandAllowed(rw, "echo ok > /tmp/out && uptime"); err != nil {
		t.Errorf("expected read-write without allowlist to allow metacharacters, got: %v", err)
	}
	// Group BlockedCommands skips blank entries and blocks case-insensitively.
	if err := CheckGroupCommandAllowed(rwAllow, "ls /tmp/FORBIDDEN-TOKEN"); err == nil {
		t.Error("expected BlockedCommands to block case-insensitive match")
	}
	// Tab word-boundary prefix works in AllowedCommands.
	if err := CheckGroupCommandAllowed(rwAllow, "ls\t-la"); err != nil {
		t.Errorf("expected tab boundary to match allowlist prefix, got: %v", err)
	}

	// Allowed read-only commands including wrapper edge cases, flags, and `--`.
	allowedRO := []string{
		"env",
		"timeout 5",
		"LANG=C LC_ALL=C uptime",
		"env -u FOO --unset BAR -c /tmp --chdir /var -i LANG=C uname -a",
		"nohup -x uname -a",
		"time -p df -h",
		"command -v ls",
		"builtin echo hi",
		"nice -n 10 --adjustment 5 ps aux",
		"timeout -s TERM --signal KILL -k 2 --kill-after 5 10 journalctl -n 5",
		"systemctl -H host --host h -M m --machine m -p ActiveState --property SubState -t service --type timer status nginx",
		"systemctl",
		"service nginx status",
		"service nginx",
		"docker -H tcp://127.0.0.1:2375 --context prod --config /tmp -l debug ps",
		"docker compose ps",
		"docker",
		"docker-compose -f docker-compose.yml -p app --profile prod --env-file .env ps",
		"kubectl -n prod --namespace=prod --context c --kubeconfig k --cluster cl --user u -s https://k8s -l app=web -o yaml get pods",
		"git -C /srv/app --git-dir /srv/app/.git --work-tree /srv/app --namespace ns status",
		"sed --inline 's/a/b/' /tmp/file",
		"sed -- -i /tmp/file",
		"sed -n '1,20p' /etc/hosts",
		"sed -n '/error/p' /var/log/syslog",
		"sed -n '/warn/p' /var/log/syslog",
		"sed 's/hello/world/g' /etc/hosts",
		"sed 'y/ew/EW/' /tmp/f",
		"env -u S uname -a",
		"ls -la",
		"cat /etc/hosts",
		"git status",
		"systemctl status nginx",
		"docker ps",
		"find /var/log -name '*.log'",
		"crontab -l",
		"123=notenv",
		"=notenv",
		`""`,
		"foo-bar=1 uname",
	}
	for _, cmd := range allowedRO {
		if err := CheckGroupCommandAllowed(ro, cmd); err != nil {
			t.Errorf("read-only group should allow %q, got: %v", cmd, err)
		}
	}

	// Denied read-only commands covering wrappers, Windows/quoted paths, and subcommands.
	deniedRO := []string{
		`"/bin/rm" /tmp/a`,
		`C:\Windows\System32\rm /tmp/a`,
		"env -u FOO rm /tmp/a",
		`env -S "rm /tmp/a"`,
		"env -Srm /tmp/a",
		"env -iS uname -a",
		`env --split-string="uname -a"`,
		`env --split-string "rm /tmp/a"`,
		"sh -c 'id'",
		"bash -c 'id'",
		"dash -c 'id'",
		"zsh -c 'id'",
		"ksh -c 'id'",
		"python -c 'print(1)'",
		"python3 -c 'import os'",
		"perl -e 'print 1'",
		"ruby -e 'puts 1'",
		"node -e 'console.log(1)'",
		"curl https://example.com",
		"wget https://example.com",
		"rsync -a /etc /tmp",
		"scp /etc/hosts user@host:/tmp/",
		"sftp user@host",
		"nc 127.0.0.1 80",
		"command -p touch /tmp/a",
		"nice -n 5 mkdir /tmp/dir",
		"timeout -s KILL 3 reboot",
		"systemctl -t service restart nginx",
		"systemctl daemon-reload",
		"service nginx restart",
		"service nginx force-reload",
		"docker -H tcp://127.0.0.1:2375 exec c1 sh",
		"docker compose up -d",
		"docker-compose -f compose.yml down",
		"kubectl --namespace prod scale deploy api --replicas=0",
		"git --work-tree /srv/app commit -m x",
		"sed -i.bak 's/a/b/' /tmp/f",
		"sed --in-place=.bak 's/a/b/' /tmp/f",
		"sed '1e id' /etc/hosts",
		"sed '1w /tmp/out' /etc/hosts",
		"sed '1,5!W /tmp/out' /etc/hosts",
		"sed 's/a/b/e' /etc/hosts",
		"sed 's/a/b/w /tmp/out' /etc/hosts",
		"sed -e '1e id' /etc/hosts",
		"sed --expression='1w /tmp/out' /etc/hosts",
		"sed -ne'1e id' /etc/hosts",
		"sed '1{e id}' /etc/hosts",
		"find /tmp -exec sh -c id \\;",
		"find /tmp -execdir rm {} +",
		"find /tmp -ok cat {} +",
		"find /tmp -okdir ls {} +",
		"crontab -e",
		"crontab -r",
		"crontab -i",
		"iptables -F",
		"ufw disable",
		"firewall-cmd --reload",
		"dd of=/tmp/x",
	}
	for _, cmd := range deniedRO {
		if err := CheckGroupCommandAllowed(ro, cmd); err == nil {
			t.Errorf("read-only group MUST block %q, but it was allowed", cmd)
		}
	}
}

func TestGroupExecOnHostAndExecOnGroup(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.knownHostsPath = filepath.Join(dir, "known_hosts")

	key, err := store.GenerateEd25519Key("Exec Key", "exec@zenit")
	if err != nil {
		t.Fatal(err)
	}
	authPub := readSSHPubKey(t, key.PublicKey)

	addr, _, stopSSH := startExtraSSHServer(t, authPub, func(ch ssh.Channel, cmd string) int {
		switch cmd {
		case "both":
			_, _ = ch.Write([]byte("out-line\n"))
			_, _ = ch.Stderr().Write([]byte("err-line\n"))
			return 0
		case "fail":
			_, _ = ch.Stderr().Write([]byte("boom\n"))
			return 3
		case "slow":
			time.Sleep(400 * time.Millisecond)
			return 0
		default:
			_, _ = ch.Write([]byte("ran:" + cmd))
			return 0
		}
	}, nil, false)
	defer stopSSH()
	hostStr, port := parseHostPort(t, addr)

	h1, err := store.Add(Host{Name: "H1", Host: hostStr, Port: port, User: "ops", KeyID: key.ID})
	if err != nil {
		t.Fatal(err)
	}
	h2, err := store.Add(Host{Name: "H2", Host: hostStr, Port: port, User: "ops", KeyID: key.ID})
	if err != nil {
		t.Fatal(err)
	}

	// Missing host & dial failure on closed port.
	if res := store.ExecOnHost(context.Background(), "ssh-missing", "uname -a"); res.OK || res.Error == "" {
		t.Fatalf("expected failure for missing host, got %+v", res)
	}
	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedHostStr, closedPort := parseHostPort(t, closedLn.Addr().String())
	_ = closedLn.Close()
	hClosed, err := store.Add(Host{Name: "Closed", Host: closedHostStr, Port: closedPort, User: "ops", KeyID: key.ID})
	if err != nil {
		t.Fatal(err)
	}
	if res := store.ExecOnHost(context.Background(), hClosed.ID, "uname -a"); res.OK || res.Error == "" {
		t.Fatalf("expected dial error on closed port, got %+v", res)
	}

	// TestHost runs `uname -a`.
	if res := store.TestHost(context.Background(), h1.ID); !res.OK || res.Output != "ran:uname -a" {
		t.Fatalf("TestHost unexpected result: %+v", res)
	}
	// Combined stdout + stderr.
	if res := store.ExecOnHost(context.Background(), h1.ID, "both"); !res.OK || res.Output != "out-line\nerr-line" {
		t.Fatalf("expected combined stdout+stderr, got %+v", res)
	}
	// Non-zero exit code captures stderr and reports error.
	if res := store.ExecOnHost(context.Background(), h1.ID, "fail"); res.OK || res.Output != "boom" || res.Error == "" {
		t.Fatalf("expected non-zero exit failure with stderr, got %+v", res)
	}
	// Context cancellation during command execution.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if res := store.ExecOnHost(ctx, h1.ID, "slow"); res.OK || !strings.Contains(res.Error, "Zeitüberschreitung") {
		t.Fatalf("expected timeout error on canceled context, got %+v", res)
	}

	// ExecOnGroup edge cases.
	if _, err := store.ExecOnGroup(context.Background(), "sshgrp-missing", "", "uname"); err == nil {
		t.Fatal("expected error for missing group")
	}
	emptyGrp, err := store.UpsertGroup(SSHGroup{Name: "Empty", AccessMode: AccessReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := store.ExecOnGroup(context.Background(), emptyGrp.ID, "", "uname"); err != nil || len(res) != 0 {
		t.Fatalf("expected empty results for empty group, got res=%+v err=%v", res, err)
	}
	grp, err := store.UpsertGroup(SSHGroup{Name: "Cluster", HostIDs: []string{h1.ID, h2.ID}, AccessMode: AccessReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ExecOnGroup(context.Background(), grp.ID, "", "rm -rf /tmp/x"); err == nil {
		t.Fatal("expected policy error for read-only group")
	}
	if _, err := store.ExecOnGroup(context.Background(), grp.ID, hClosed.ID, "uname"); err == nil {
		t.Fatal("expected membership error for host not in group")
	}
	// Run on all hosts in parallel.
	results, err := store.ExecOnGroup(context.Background(), grp.ID, "", "uptime")
	if err != nil || len(results) != 2 || !results[0].OK || !results[1].OK {
		t.Fatalf("expected 2 OK group results, got err=%v results=%+v", err, results)
	}
	// Run on single member host.
	single, err := store.ExecOnGroup(context.Background(), grp.ID, h2.ID, "date")
	if err != nil || len(single) != 1 || single[0].HostID != h2.ID || single[0].Output != "ran:date" {
		t.Fatalf("expected 1 targeted result for h2, got err=%v results=%+v", err, single)
	}
}

func TestGroupRenderAgentSSHContextEdgeCases(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h, err := store.Add(Host{Name: "App 1", Host: "10.3.0.1", Port: 22, User: "deploy"})
	if err != nil {
		t.Fatal(err)
	}
	gEmpty, err := store.UpsertGroup(SSHGroup{Name: "EmptyGrp", HostIDs: []string{"ssh-gone"}})
	if err != nil {
		t.Fatal(err)
	}
	gNoHosts, err := store.UpsertGroup(SSHGroup{Name: "NoHostsGrp"})
	if err != nil {
		t.Fatal(err)
	}
	gActive, err := store.UpsertGroup(SSHGroup{Name: "ActiveGrp", HostIDs: []string{"ssh-gone", h.ID}})
	if err != nil {
		t.Fatal(err)
	}

	// Leading unknown group is skipped; empty workspaceID/layerID uses default API endpoint.
	out := store.RenderAgentSSHContext([]string{"sshgrp-unknown", gEmpty.ID, gNoHosts.ID, gActive.ID}, "", "")
	for _, want := range []string{
		"POST /api/ssh/groups/{groupId}/exec",
		"EmptyGrp",
		"(Noch keine Hosts in dieser Gruppe)",
		"ActiveGrp",
		h.ID,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("RenderAgentSSHContext missing %q\nOutput:\n%s", want, out)
		}
	}
	if strings.Contains(out, "ssh-gone") || strings.Contains(out, "Beschreibung:") || strings.Contains(out, "Erlaubte Befehl-Präfixe:") || strings.Contains(out, "Verbotene Befehle:") {
		t.Errorf("unexpected optional/missing content in output:\n%s", out)
	}
}

func TestHostStoreLoadAndCRUDEdgeCases(t *testing.T) {
	// NewStore rejects a regular file as dataDir.
	fileAsDir := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(fileAsDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(fileAsDir); err == nil {
		t.Fatal("expected NewStore error when dataDir is a file")
	}

	// NewStore rejects corrupt JSON files.
	for _, fname := range []string{"hosts.json", "ssh_keys.json", "ssh_groups.json"} {
		badDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(badDir, fname), []byte("{invalid"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := NewStore(badDir); err == nil {
			t.Fatalf("expected NewStore error for corrupt %s", fname)
		}
	}

	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	// load handles JSON null and directory read error.
	if err := os.WriteFile(store.filePath, []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.load(); err != nil {
		t.Fatalf("load(null): %v", err)
	}
	if store.hosts == nil || len(store.hosts) != 0 {
		t.Fatalf("expected empty non-nil hosts slice, got %#v", store.hosts)
	}
	origFilePath := store.filePath
	store.filePath = t.TempDir()
	if err := store.load(); err == nil {
		t.Fatal("expected error reading directory as hosts.json")
	}
	store.filePath = origFilePath

	// Add validation errors.
	if _, err := store.Add(Host{Host: "10.0.0.1", User: "ops"}); err == nil {
		t.Fatal("expected error for missing Name")
	}
	if _, err := store.Add(Host{Name: "N", User: "ops"}); err == nil {
		t.Fatal("expected error for missing Host")
	}
	if _, err := store.Add(Host{Name: "N", Host: "10.0.0.1"}); err == nil {
		t.Fatal("expected error for missing User")
	}

	g1, err := store.UpsertGroup(SSHGroup{Name: "G1"})
	if err != nil {
		t.Fatal(err)
	}
	g2, err := store.UpsertGroup(SSHGroup{Name: "G2"})
	if err != nil {
		t.Fatal(err)
	}

	// Add defaults port to 22 and KeyPath to ~/.ssh/id_ed25519; joins existing group IDs only.
	h, err := store.Add(Host{
		Name:     "  Node A  ",
		Host:     "  10.4.0.1  ",
		Port:     70000,
		User:     "  ops  ",
		GroupIDs: []string{g1.ID, g1.ID, "sshgrp-missing"},
	})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if h.Port != 22 || h.KeyPath != "~/.ssh/id_ed25519" {
		t.Fatalf("unexpected Add defaults: %+v", h)
	}
	if got, ok := store.Get(h.ID); !ok || !slices.Equal(got.GroupIDs, []string{g1.ID}) {
		t.Fatalf("expected host synced with g1 only, got ok=%v host=%+v", ok, got)
	}
	if _, ok := store.Get("ssh-missing"); ok {
		t.Fatal("expected Get false for missing host")
	}

	// Defensive copies on List and Get.
	list := store.List()
	list[0].GroupIDs[0] = "tampered"
	if got, _ := store.Get(h.ID); got.GroupIDs[0] != g1.ID {
		t.Fatalf("List leaked mutable GroupIDs slice: %+v", got.GroupIDs)
	}

	// UpdateHost missing host.
	if _, err := store.UpdateHost("ssh-missing", Host{Name: "X"}); err == nil {
		t.Fatal("expected error updating missing host")
	}
	// UpdateHost updates all fields, ignores invalid port, and moves group membership g1 -> g2.
	upd, err := store.UpdateHost(h.ID, Host{
		Name:        "Node A2",
		Host:        "10.4.0.2",
		Port:        2222,
		User:        "admin",
		KeyID:       "key-abc",
		KeyPath:     "/custom/key",
		Description: "Updated",
		GroupIDs:    []string{g2.ID},
	})
	if err != nil {
		t.Fatalf("UpdateHost: %v", err)
	}
	if upd.Name != "Node A2" || upd.Host != "10.4.0.2" || upd.Port != 2222 || upd.User != "admin" || upd.KeyID != "key-abc" || upd.KeyPath != "/custom/key" || upd.Description != "Updated" {
		t.Fatalf("unexpected updated host: %+v", upd)
	}
	if !slices.Equal(upd.GroupIDs, []string{g2.ID}) {
		t.Fatalf("expected GroupIDs=[%s], got %+v", g2.ID, upd.GroupIDs)
	}
	// Invalid port ignored; non-nil empty GroupIDs removes host from all groups.
	upd2, err := store.UpdateHost(h.ID, Host{Port: 99999, GroupIDs: []string{}})
	if err != nil {
		t.Fatalf("UpdateHost clear groups: %v", err)
	}
	if upd2.Port != 2222 || len(upd2.GroupIDs) != 0 {
		t.Fatalf("expected port kept at 2222 and groups cleared, got %+v", upd2)
	}
	// Re-add to g2 and Delete host -> removed from group & persisted.
	if _, err := store.UpdateHost(h.ID, Host{GroupIDs: []string{g2.ID}}); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete("ssh-missing"); err == nil {
		t.Fatal("expected error deleting missing host")
	}
	if err := store.Delete(h.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if grp, _ := store.GetGroup(g2.ID); len(grp.HostIDs) != 0 {
		t.Fatalf("expected deleted host removed from g2, got %+v", grp.HostIDs)
	}
}

func TestHostKeyVerificationAndAlgorithmsEdgeCases(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)

	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Default resolveKnownHostsPath uses HOME/.ssh/known_hosts.
	if got, want := store.resolveKnownHostsPath(), filepath.Join(fakeHome, ".ssh", "known_hosts"); got != want {
		t.Fatalf("resolveKnownHostsPath() = %q, want %q", got, want)
	}
	store.knownHostsPath = filepath.Join(dir, "known_hosts")

	_, pubLine1, fp1 := makeTestEd25519PEM(t, "k1")
	pub1 := readSSHPubKey(t, pubLine1)
	_, pubLine2, _ := makeTestEd25519PEM(t, "k2")
	pub2 := readSSHPubKey(t, pubLine2)
	remote := &net.TCPAddr{IP: net.ParseIP("10.0.0.9"), Port: 22}

	// Nil key & unknown host errors.
	if err := store.verifyOrPinHostKey("ssh-x", "10.0.0.9:22", remote, nil); err == nil {
		t.Fatal("expected error for nil host key")
	}
	if err := store.verifyOrPinHostKey("ssh-missing", "10.0.0.9:22", remote, pub1); err == nil {
		t.Fatal("expected error when pinning unknown host ID")
	}

	// Corrupt stored HostKey fails verifyPinnedKey.
	hBad, err := store.Add(Host{Name: "BadPin", Host: "10.0.0.9", Port: 22, User: "ops"})
	if err != nil {
		t.Fatal(err)
	}
	store.mu.Lock()
	store.hosts[0].HostKey = "not-a-valid-authorized-key"
	store.mu.Unlock()
	if err := store.verifyOrPinHostKey(hBad.ID, "10.0.0.9:22", remote, pub1); err == nil {
		t.Fatal("expected error for invalid stored HostKey")
	}

	// Fingerprint-only pin matches and rejects mismatch; matching key + bad fingerprint rejects.
	store.mu.Lock()
	store.hosts[0].HostKey = ""
	store.hosts[0].HostKeyFingerprint = fp1
	store.mu.Unlock()
	if err := store.verifyOrPinHostKey(hBad.ID, "10.0.0.9:22", remote, pub1); err != nil {
		t.Fatalf("expected matching fingerprint-only pin to succeed: %v", err)
	}
	if err := store.verifyOrPinHostKey(hBad.ID, "10.0.0.9:22", remote, pub2); err == nil {
		t.Fatal("expected mismatching fingerprint-only pin to fail")
	}
	store.mu.Lock()
	store.hosts[0].HostKey = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub1)))
	store.hosts[0].HostKeyFingerprint = "SHA256:wrong"
	store.mu.Unlock()
	if err := store.verifyOrPinHostKey(hBad.ID, "10.0.0.9:22", remote, pub1); err == nil {
		t.Fatal("expected error when HostKey matches but HostKeyFingerprint differs")
	}

	// pinHostKey populates missing fields and ignores unknown host safely.
	store.pinHostKey("ssh-missing", "pub", "fp")
	hPin, err := store.Add(Host{Name: "PinTarget", Host: "10.0.0.11", Port: 22, User: "ops"})
	if err != nil {
		t.Fatal(err)
	}
	store.pinHostKey(hPin.ID, pubLine1, fp1)
	if got, _ := store.Get(hPin.ID); got.HostKey != pubLine1 || got.HostKeyFingerprint != fp1 {
		t.Fatalf("expected pinHostKey to populate fields, got %+v", got)
	}

	// preferredHostKeyAlgorithms: empty, invalid, Ed25519, RSA, ECDSA.
	defAlgs := preferredHostKeyAlgorithms(Host{})
	if len(defAlgs) == 0 || defAlgs[0] != ssh.KeyAlgoED25519 {
		t.Fatalf("unexpected default algorithms: %+v", defAlgs)
	}
	if got := preferredHostKeyAlgorithms(Host{HostKey: "invalid"}); !slices.Equal(got, defAlgs) {
		t.Fatalf("expected defaults for invalid pinned key, got %+v", got)
	}
	rsaPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rsaPub, err := ssh.NewPublicKey(&rsaPriv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	rsaAlgs := preferredHostKeyAlgorithms(Host{HostKey: string(ssh.MarshalAuthorizedKey(rsaPub))})
	if len(rsaAlgs) < 3 || rsaAlgs[0] != ssh.KeyAlgoRSASHA512 || rsaAlgs[1] != ssh.KeyAlgoRSASHA256 || rsaAlgs[2] != ssh.KeyAlgoRSA {
		t.Fatalf("expected RSA algorithms prioritized, got %+v", rsaAlgs)
	}
	ecPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ecPub, err := ssh.NewPublicKey(&ecPriv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	ecAlgs := preferredHostKeyAlgorithms(Host{HostKey: string(ssh.MarshalAuthorizedKey(ecPub))})
	if ecAlgs[0] != ssh.KeyAlgoECDSA256 {
		t.Fatalf("expected ECDSA256 first, got %+v", ecAlgs)
	}
}

func TestHostAuthMethodsAndAgentPriority(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.knownHostsPath = filepath.Join(dir, "known_hosts")

	// Missing key with no SSH_AUTH_SOCK returns error.
	t.Setenv("SSH_AUTH_SOCK", "")
	if _, _, err := loadSSHAuthMethods(filepath.Join(dir, "missing_key")); err == nil {
		t.Fatal("expected error for missing key without agent")
	}

	// Passphrase-protected key without SSH_AUTH_SOCK reports clear SSH_AUTH_SOCK error.
	encPEM, pubLine, _ := makeTestEncryptedEd25519PEM(t, "pass@zenit", "secret")
	encPath := filepath.Join(dir, "id_enc")
	if err := os.WriteFile(encPath, []byte(encPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadSSHAuthMethods(encPath); err == nil || !strings.Contains(err.Error(), "SSH_AUTH_SOCK") {
		t.Fatalf("expected SSH_AUTH_SOCK passphrase error, got %v", err)
	}

	// Unreachable agent socket falls back cleanly.
	t.Setenv("SSH_AUTH_SOCK", filepath.Join(dir, "nonexistent.sock"))
	if signers, cleanup := loadAgentSigners(encPath); len(signers) != 0 {
		cleanup()
		t.Fatalf("expected no signers from unreachable socket, got %d", len(signers))
	}

	// Agent with 0 keys returns nil cleanly.
	emptyRing := agent.NewKeyring()
	emptySock := filepath.Join(dir, "empty-agent.sock")
	emptyLn, err := net.Listen("unix", emptySock)
	if err != nil {
		t.Fatal(err)
	}
	defer emptyLn.Close()
	go func() {
		for {
			c, aErr := emptyLn.Accept()
			if aErr != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_ = agent.ServeAgent(emptyRing, conn)
			}(c)
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", emptySock)
	if signers, cleanup := loadAgentSigners(encPath); len(signers) != 0 {
		cleanup()
		t.Fatalf("expected 0 signers from empty agent, got %d", len(signers))
	}

	// Agent with 2 keys prioritizes the companion .pub matching key first.
	_, priv1, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub2, priv2, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub2, err := ssh.NewPublicKey(pub2)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(encPath+".pub", ssh.MarshalAuthorizedKey(sshPub2), 0o644); err != nil {
		t.Fatal(err)
	}
	fullRing := agent.NewKeyring()
	_ = fullRing.Add(agent.AddedKey{PrivateKey: priv1, Comment: "other"})
	_ = fullRing.Add(agent.AddedKey{PrivateKey: priv2, Comment: "wanted"})
	fullSock := filepath.Join(dir, "full-agent.sock")
	fullLn, err := net.Listen("unix", fullSock)
	if err != nil {
		t.Fatal(err)
	}
	defer fullLn.Close()
	go func() {
		for {
			c, aErr := fullLn.Accept()
			if aErr != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_ = agent.ServeAgent(fullRing, conn)
			}(c)
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", fullSock)
	signers, cleanup := loadAgentSigners(encPath)
	defer cleanup()
	if len(signers) != 2 || !bytes.Equal(signers[0].PublicKey().Marshal(), sshPub2.Marshal()) {
		t.Fatalf("expected matching .pub key prioritized first, got %d signers", len(signers))
	}

	// Non-SSH TCP server causes SSH handshake failure in dialHost.
	badLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer badLn.Close()
	go func() {
		c, aErr := badLn.Accept()
		if aErr != nil {
			return
		}
		_, _ = c.Write([]byte("NOT-SSH\r\n"))
		_ = c.Close()
	}()
	badHost, badPort := parseHostPort(t, badLn.Addr().String())
	key, err := store.GenerateEd25519Key("Dial Key", "dial@zenit")
	if err != nil {
		t.Fatal(err)
	}
	hBad, err := store.Add(Host{Name: "NotSSH", Host: badHost, Port: badPort, User: "ops", KeyID: key.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.dialHost(nil, hBad); err == nil || !strings.Contains(err.Error(), "Handshake") {
		t.Fatalf("expected SSH handshake failure, got %v", err)
	}
	_ = pubLine

	// Verify dialHost works with an unlocked in-memory signer even if disk file is missing.
	t.Setenv("SSH_AUTH_SOCK", "")
	_, memPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	memBlock, err := ssh.MarshalPrivateKeyWithPassphrase(memPriv, "mem", []byte("pw"))
	if err != nil {
		t.Fatal(err)
	}
	memKey, err := store.ImportKeyWithPassphrase("Mem Key", string(pem.EncodeToMemory(memBlock)), "", "pw", false)
	if err != nil {
		t.Fatal(err)
	}
	memPub := readSSHPubKey(t, memKey.PublicKey)
	sshAddr, _, stopSSH := startExtraSSHServer(t, memPub, nil, nil, false)
	defer stopSSH()
	sshHost, sshPort := parseHostPort(t, sshAddr)
	hMem, err := store.Add(Host{Name: "MemHost", Host: sshHost, Port: sshPort, User: "ops", KeyID: memKey.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(memKey.PrivateKeyPath); err != nil {
		t.Fatal(err)
	}
	client, err := store.dialHost(nil, hMem)
	if err != nil {
		t.Fatalf("expected unlocked signer dialHost to succeed without disk file: %v", err)
	}
	_ = client.Close()
}

func TestOriginCheckerAndWSOriginEdgeCases(t *testing.T) {
	if checkWSOrigin(nil) {
		t.Fatal("expected nil request to be rejected")
	}

	makeReq := func(host, origin, secFetchSite string) *http.Request {
		req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/api/ssh/h1/ws", nil)
		req.Host = host
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if secFetchSite != "" {
			req.Header.Set("Sec-Fetch-Site", secFetchSite)
		}
		return req
	}

	cases := []struct {
		name         string
		host         string
		origin       string
		secFetchSite string
		want         bool
	}{
		{"empty reqHost", "", "http://127.0.0.1:3333", "", false},
		{"ftp scheme", "127.0.0.1:3333", "ftp://127.0.0.1:3333", "", false},
		{"empty origin host", "127.0.0.1:3333", "http:///path", "", false},
		{"http default port loopback", "localhost:80", "http://127.0.0.1", "", true},
		{"https default port loopback", "127.0.0.1:443", "https://[::1]", "", true},
		{"default port mismatch", "localhost:8080", "http://127.0.0.1", "", false},
		{"non-loopback same port", "127.0.0.1:3333", "http://evil.example:3333", "", false},
		{"invalid origin url", "127.0.0.1:3333", "://bad", "", false},
		{"case insensitive host match", "OPS.Internal:8443", "https://ops.internal:8443", "", true},
	}
	for _, tc := range cases {
		if got := checkWSOrigin(makeReq(tc.host, tc.origin, tc.secFetchSite)); got != tc.want {
			t.Errorf("%s: checkWSOrigin = %v, want %v", tc.name, got, tc.want)
		}
	}

	if !isWSLoopbackHost("127.0.0.1") || !isWSLoopbackHost("LOCALHOST") || !isWSLoopbackHost("::1") || isWSLoopbackHost("10.0.0.1") {
		t.Fatal("unexpected isWSLoopbackHost results")
	}

	// Verify SetOriginChecker(nil) resets back to default checkWSOrigin.
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h, err := store.Add(Host{Name: "Origin", Host: "127.0.0.1", Port: 2222, User: "ops"})
	if err != nil {
		t.Fatal(err)
	}
	store.SetOriginChecker(func(*http.Request) bool { return false })
	store.SetOriginChecker(nil)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		store.HandleTerminalWS(w, r, h.ID)
	}))
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"

	evilHdr := http.Header{"Origin": []string{"https://evil.example"}}
	if conn, resp, err := websocket.DefaultDialer.Dial(wsURL, evilHdr); err == nil {
		_ = conn.Close()
		t.Fatal("expected reset default originChecker to reject evil origin")
	} else if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403, got resp=%v err=%v", resp, err)
	}
}

func TestOriginWSTerminalLifecycleAndHelpers(t *testing.T) {
	// parseTerminalSize & clampInt edge cases.
	cols, rows := parseTerminalSize(nil)
	if cols != defaultPTYCols || rows != defaultPTYRows {
		t.Fatalf("parseTerminalSize(nil) = %dx%d, want %dx%d", cols, rows, defaultPTYCols, defaultPTYRows)
	}
	reqLow, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/ws?cols=1&rows=2", nil)
	if c, r := parseTerminalSize(reqLow); c != minPTYCols || r != minPTYRows {
		t.Fatalf("expected clamped min %dx%d, got %dx%d", minPTYCols, minPTYRows, c, r)
	}
	reqHigh, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/ws?cols=9999&rows=999", nil)
	if c, r := parseTerminalSize(reqHigh); c != maxPTYCols || r != maxPTYRows {
		t.Fatalf("expected clamped max %dx%d, got %dx%d", maxPTYCols, maxPTYRows, c, r)
	}
	reqBad, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/ws?cols=abc&rows=-5", nil)
	if c, r := parseTerminalSize(reqBad); c != defaultPTYCols || r != defaultPTYRows {
		t.Fatalf("expected defaults for invalid/negative size, got %dx%d", c, r)
	}

	// splitValidUTF8Prefix edge cases.
	if v, p := splitValidUTF8Prefix(nil); v != nil || p != nil {
		t.Fatalf("expected (nil, nil) for empty input, got (%v, %v)", v, p)
	}
	invalidTail := []byte{0x80, 0x80, 0x80, 0x80}
	if v, p := splitValidUTF8Prefix(invalidTail); !bytes.Equal(v, invalidTail) || len(p) != 0 {
		t.Fatalf("expected invalid continuation bytes returned verbatim, got v=%x p=%x", v, p)
	}
	completeRune := []byte("€")
	if v, p := splitValidUTF8Prefix(completeRune); !bytes.Equal(v, completeRune) || len(p) != 0 {
		t.Fatalf("expected complete rune returned verbatim, got v=%x p=%x", v, p)
	}
	if !utf8.Valid([]byte("ok")) {
		t.Fatal("unreachable")
	}

	// HandleTerminalWS edge cases: 404 unknown host, dial failure message, interactive input/resize/stderr/exit.
	origKA := sshKeepaliveInterval
	sshKeepaliveInterval = 0
	defer func() { sshKeepaliveInterval = origKA }()

	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.knownHostsPath = filepath.Join(dir, "known_hosts")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		store.HandleTerminalWS(w, r, r.URL.Query().Get("id"))
	}))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/ws?id=ssh-missing")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown host, got %d", resp.StatusCode)
	}

	// Dial failure emits status + error messages.
	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedHost, closedPort := parseHostPort(t, closedLn.Addr().String())
	_ = closedLn.Close()
	key, err := store.GenerateEd25519Key("WS Key", "ws@zenit")
	if err != nil {
		t.Fatal(err)
	}
	hClosed, err := store.Add(Host{Name: "ClosedWS", Host: closedHost, Port: closedPort, User: "ops", KeyID: key.ID})
	if err != nil {
		t.Fatal(err)
	}
	wsErrURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws?id=" + hClosed.ID
	errConn, _, err := websocket.DefaultDialer.Dial(wsErrURL, nil)
	if err != nil {
		t.Fatalf("ws dial closed host: %v", err)
	}
	defer errConn.Close()
	_ = errConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	sawErr := false
	for {
		var msg TerminalMessage
		if rErr := errConn.ReadJSON(&msg); rErr != nil {
			break
		}
		if msg.Type == "error" {
			sawErr = true
		}
	}
	if !sawErr {
		t.Fatal("expected WS error message when SSH dial fails")
	}

	// Interactive shell: receives input, resize (including ignored 0x0), emits stderr, exits cleanly with code 0.
	pub := readSSHPubKey(t, key.PublicKey)
	gotInput := make(chan string, 1)
	sshAddr, _, stopSSH := startExtraSSHServer(t, pub, nil, func(ch ssh.Channel, _, _ uint32) int {
		_, _ = ch.Stderr().Write([]byte("stderr-hi"))
		buf := make([]byte, 32)
		n, _ := ch.Read(buf)
		gotInput <- string(buf[:n])
		return 0
	}, false)
	defer stopSSH()
	sshHost, sshPort := parseHostPort(t, sshAddr)
	hLive, err := store.Add(Host{Name: "LiveWS", Host: sshHost, Port: sshPort, User: "ops", KeyID: key.ID})
	if err != nil {
		t.Fatal(err)
	}

	wsLiveURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws?id=" + hLive.ID
	conn, _, err := websocket.DefaultDialer.Dial(wsLiveURL, nil)
	if err != nil {
		t.Fatalf("ws dial live host: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(4 * time.Second))

	// Wait until connected status arrives before sending input and resize.
	for {
		var msg TerminalMessage
		if rErr := conn.ReadJSON(&msg); rErr != nil {
			t.Fatalf("failed waiting for connected status: %v", rErr)
		}
		if msg.Type == "status" && strings.Contains(msg.Data, "Verbunden mit") {
			break
		}
	}
	_ = conn.WriteJSON(TerminalMessage{Type: "resize", Cols: 0, Rows: 0})
	_ = conn.WriteJSON(TerminalMessage{Type: "resize", Cols: 100, Rows: 35})
	if err := conn.WriteJSON(TerminalMessage{Type: "input", Data: "hello-pty"}); err != nil {
		t.Fatalf("write input: %v", err)
	}

	var out strings.Builder
	var exitCode *int
	for {
		var msg TerminalMessage
		if rErr := conn.ReadJSON(&msg); rErr != nil {
			break
		}
		if msg.Type == "output" {
			out.WriteString(msg.Data)
		}
		if msg.Type == "exit" {
			exitCode = msg.ExitCode
		}
	}
	select {
	case in := <-gotInput:
		if in != "hello-pty" {
			t.Fatalf("SSH shell received %q, want %q", in, "hello-pty")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for shell input")
	}
	if out.String() != "stderr-hi" {
		t.Fatalf("expected stderr output %q, got %q", "stderr-hi", out.String())
	}
	if exitCode == nil || *exitCode != 0 {
		t.Fatalf("expected exitCode 0, got %v", exitCode)
	}
}

func TestLimitedBufferEdgeCases(t *testing.T) {
	b := &limitedBuffer{limit: 5}
	if n, err := b.Write([]byte("ab")); err != nil || n != 2 {
		t.Fatalf("Write(ab) = (%d, %v), want (2, nil)", n, err)
	}
	if n, err := b.Write([]byte("cdefg")); err != nil || n != 5 {
		t.Fatalf("Write(cdefg) = (%d, %v), want (5, nil)", n, err)
	}
	if n, err := b.Write([]byte("hij")); err != nil || n != 3 {
		t.Fatalf("Write(hij) = (%d, %v), want (3, nil)", n, err)
	}
	if got := b.String(); got != "abcde" {
		t.Fatalf("limitedBuffer.String() = %q, want %q", got, "abcde")
	}

	zero := &limitedBuffer{limit: 0}
	if n, err := zero.Write([]byte("discard")); err != nil || n != 7 || zero.String() != "" {
		t.Fatalf("zero-limit buffer failed: n=%d err=%v got=%q", n, err, zero.String())
	}

	conc := &limitedBuffer{limit: 100}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = conc.Write([]byte("0123456789"))
		}()
	}
	wg.Wait()
	if len(conc.String()) != 100 {
		t.Fatalf("expected concurrent limitedBuffer len=100, got %d", len(conc.String()))
	}
}

func TestTunnelOpenLocalAndForwardEdgeCases(t *testing.T) {
	var nilStore *Store
	if _, _, err := nilStore.OpenLocalTunnel(context.Background(), "h1", "127.0.0.1:5432"); err == nil {
		t.Fatal("expected error for nil store")
	}

	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.knownHostsPath = filepath.Join(dir, "known_hosts")

	if _, _, err := store.OpenLocalTunnel(context.Background(), "  ", "127.0.0.1:5432"); err == nil {
		t.Fatal("expected error for blank hostID")
	}
	if _, _, err := store.OpenLocalTunnel(context.Background(), "h1", "  "); err == nil {
		t.Fatal("expected error for blank remoteAddr")
	}
	if _, _, err := store.OpenLocalTunnel(context.Background(), "ssh-missing", "127.0.0.1:5432"); err == nil {
		t.Fatal("expected error for unknown hostID")
	}

	key, err := store.GenerateEd25519Key("Tunnel Key", "tun@zenit")
	if err != nil {
		t.Fatal(err)
	}
	// Dial failure on closed port.
	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedHost, closedPort := parseHostPort(t, closedLn.Addr().String())
	_ = closedLn.Close()
	hClosed, err := store.Add(Host{Name: "ClosedTun", Host: closedHost, Port: closedPort, User: "ops", KeyID: key.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.OpenLocalTunnel(context.Background(), hClosed.ID, "127.0.0.1:1"); err == nil {
		t.Fatal("expected dial error on closed SSH port")
	}

	// Start local echo TCP server to tunnel to.
	echoLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echoLn.Close()
	go func() {
		for {
			c, aErr := echoLn.Accept()
			if aErr != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}(c)
		}
	}()

	pub := readSSHPubKey(t, key.PublicKey)
	sshAddr, _, stopSSH := startExtraSSHServer(t, pub, nil, nil, true)
	defer stopSSH()
	sshHost, sshPort := parseHostPort(t, sshAddr)
	hLive, err := store.Add(Host{Name: "LiveTun", Host: sshHost, Port: sshPort, User: "ops", KeyID: key.ID})
	if err != nil {
		t.Fatal(err)
	}

	// Round-trip through tunnel with nil ctx.
	localAddr, closeFn, err := store.OpenLocalTunnel(nil, hLive.ID, echoLn.Addr().String())
	if err != nil {
		t.Fatalf("OpenLocalTunnel: %v", err)
	}
	c, err := net.DialTimeout("tcp", localAddr, 2*time.Second)
	if err != nil {
		closeFn()
		t.Fatalf("dial local tunnel: %v", err)
	}
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Write([]byte("ping-tunnel")); err != nil {
		_ = c.Close()
		closeFn()
		t.Fatalf("write tunnel: %v", err)
	}
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.CloseWrite()
	}
	echoed, err := io.ReadAll(c)
	_ = c.Close()
	if err != nil || string(echoed) != "ping-tunnel" {
		closeFn()
		t.Fatalf("tunnel echo = (%q, %v), want (%q, nil)", string(echoed), err, "ping-tunnel")
	}

	// closeFn is idempotent and closes the listener.
	closeFn()
	closeFn()
	if c2, err := net.DialTimeout("tcp", localAddr, 200*time.Millisecond); err == nil {
		_ = c2.Close()
		t.Fatal("expected local tunnel listener closed after closeFn")
	}

	// Rejected remote target closes local connection cleanly without panicking.
	rejLocal, rejClose, err := store.OpenLocalTunnel(context.Background(), hLive.ID, "reject.invalid:9999")
	if err != nil {
		t.Fatalf("OpenLocalTunnel(reject): %v", err)
	}
	defer rejClose()
	rc, err := net.DialTimeout("tcp", rejLocal, 2*time.Second)
	if err != nil {
		t.Fatalf("dial rejected tunnel: %v", err)
	}
	defer rc.Close()
	_ = rc.SetDeadline(time.Now().Add(2 * time.Second))
	if data, rErr := io.ReadAll(rc); len(data) != 0 || (rErr != nil && !errors.Is(rErr, io.EOF)) {
		// Peer may reset or EOF; just ensure it closed promptly without payload.
		if len(data) != 0 {
			t.Fatalf("expected no data from rejected tunnel, got %q", string(data))
		}
	}
}

func TestTunnelRunRemoteCommandEdgeCases(t *testing.T) {
	var nilStore *Store
	if _, _, err := nilStore.RunRemoteCommand(context.Background(), "h1", "ls"); err == nil {
		t.Fatal("expected error for nil store")
	}

	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.knownHostsPath = filepath.Join(dir, "known_hosts")

	if _, _, err := store.RunRemoteCommand(context.Background(), "  ", "ls"); err == nil {
		t.Fatal("expected error for blank hostID")
	}
	if _, _, err := store.RunRemoteCommand(context.Background(), "h1", "   "); err == nil {
		t.Fatal("expected error for blank command")
	}
	if _, _, err := store.RunRemoteCommand(context.Background(), "ssh-missing", "ls"); err == nil {
		t.Fatal("expected error for unknown hostID")
	}

	key, err := store.GenerateEd25519Key("Remote Key", "rem@zenit")
	if err != nil {
		t.Fatal(err)
	}
	pub := readSSHPubKey(t, key.PublicKey)

	sshAddr, _, stopSSH := startExtraSSHServer(t, pub, func(ch ssh.Channel, cmd string) int {
		switch cmd {
		case "normal":
			_, _ = ch.Write([]byte("stdout-ok"))
			_, _ = ch.Stderr().Write([]byte("stderr-ok"))
			return 0
		case "flood":
			var wg sync.WaitGroup
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = ch.Stderr().Write(bytes.Repeat([]byte("E"), maxRemoteStderrBytes+1024))
			}()
			_, _ = ch.Write(bytes.Repeat([]byte("O"), maxRemoteStdoutBytes+2048))
			wg.Wait()
			return 0
		case "exit4":
			_, _ = ch.Stderr().Write([]byte("err4"))
			return 4
		case "sleep":
			time.Sleep(500 * time.Millisecond)
			return 0
		default:
			return 0
		}
	}, nil, false)
	defer stopSSH()
	sshHost, sshPort := parseHostPort(t, sshAddr)
	hLive, err := store.Add(Host{Name: "LiveCmd", Host: sshHost, Port: sshPort, User: "ops", KeyID: key.ID})
	if err != nil {
		t.Fatal(err)
	}

	// Pre-canceled context fails before dialing.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := store.RunRemoteCommand(canceledCtx, hLive.ID, "normal"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	// Dial failure on closed port.
	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedHost, closedPort := parseHostPort(t, closedLn.Addr().String())
	_ = closedLn.Close()
	hClosed, err := store.Add(Host{Name: "ClosedCmd", Host: closedHost, Port: closedPort, User: "ops", KeyID: key.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.RunRemoteCommand(context.Background(), hClosed.ID, "normal"); err == nil {
		t.Fatal("expected dial error on closed port")
	}

	// Normal command with nil ctx separates stdout and stderr.
	stdout, stderr, err := store.RunRemoteCommand(nil, hLive.ID, "normal")
	if err != nil || stdout != "stdout-ok" || stderr != "stderr-ok" {
		t.Fatalf("normal RunRemoteCommand = (%q, %q, %v)", stdout, stderr, err)
	}

	// Flood command caps stdout at 2 MiB and stderr at 128 KiB.
	stdout, stderr, err = store.RunRemoteCommand(context.Background(), hLive.ID, "flood")
	if err != nil {
		t.Fatalf("flood RunRemoteCommand err: %v", err)
	}
	if len(stdout) != maxRemoteStdoutBytes {
		t.Fatalf("expected stdout capped at %d, got %d", maxRemoteStdoutBytes, len(stdout))
	}
	if len(stderr) != maxRemoteStderrBytes {
		t.Fatalf("expected stderr capped at %d, got %d", maxRemoteStderrBytes, len(stderr))
	}

	// Non-zero exit code returns *ssh.ExitError and captured stderr.
	_, stderr, err = store.RunRemoteCommand(context.Background(), hLive.ID, "exit4")
	var exitErr *ssh.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitStatus() != 4 || stderr != "err4" {
		t.Fatalf("expected exit status 4 and stderr err4, got stderr=%q err=%v", stderr, err)
	}

	// Context cancellation kills running command and returns DeadlineExceeded.
	ctx, cancelTimeout := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancelTimeout()
	if _, _, err := store.RunRemoteCommand(ctx, hLive.ID, "sleep"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
}

func startRejectingSSHServer(
	t *testing.T,
	authorizedPub ssh.PublicKey,
	rejectSession bool,
	rejectExec bool,
	rejectPty bool,
	rejectShell bool,
) (string, func()) {
	t.Helper()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if authorizedPub != nil && bytes.Equal(key.Marshal(), authorizedPub.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, os.ErrPermission
		},
	}
	cfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			raw, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			wg.Add(1)
			go func(c net.Conn) {
				defer wg.Done()
				defer c.Close()
				sConn, chans, reqs, hsErr := ssh.NewServerConn(c, cfg)
				if hsErr != nil {
					return
				}
				defer sConn.Close()
				go ssh.DiscardRequests(reqs)
				for newCh := range chans {
					if newCh.ChannelType() != "session" {
						_ = newCh.Reject(ssh.UnknownChannelType, "unsupported")
						continue
					}
					if rejectSession {
						_ = newCh.Reject(ssh.Prohibited, "sessions disabled")
						continue
					}
					ch, chReqs, chErr := newCh.Accept()
					if chErr != nil {
						return
					}
					go func() {
						defer ch.Close()
						for req := range chReqs {
							switch req.Type {
							case "exec":
								_ = req.Reply(!rejectExec, nil)
								if !rejectExec {
									return
								}
							case "pty-req":
								_ = req.Reply(!rejectPty, nil)
							case "shell":
								_ = req.Reply(!rejectShell, nil)
								if !rejectShell {
									return
								}
							default:
								if req.WantReply {
									_ = req.Reply(false, nil)
								}
							}
						}
					}()
				}
			}(raw)
		}
	}()

	return ln.Addr().String(), func() {
		_ = ln.Close()
		wg.Wait()
	}
}

func TestExecOnHostHardeningAndRejections(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.knownHostsPath = filepath.Join(dir, "known_hosts")

	key, err := store.GenerateEd25519Key("Exec Harden Key", "harden@zenit")
	if err != nil {
		t.Fatal(err)
	}
	authPub := readSSHPubKey(t, key.PublicKey)

	// Policy rejects NUL bytes.
	ro := SSHGroup{Name: "RO", AccessMode: AccessReadOnly}
	if err := CheckGroupCommandAllowed(ro, "uname\x00-a"); err == nil {
		t.Fatal("expected CheckGroupCommandAllowed to reject NUL byte")
	}

	addr, _, stopSSH := startExtraSSHServer(t, authPub, func(ch ssh.Channel, cmd string) int {
		switch cmd {
		case "flood":
			var wg sync.WaitGroup
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = ch.Stderr().Write(bytes.Repeat([]byte("E"), maxRemoteStderrBytes+1024))
			}()
			_, _ = ch.Write(bytes.Repeat([]byte("O"), maxRemoteStdoutBytes+2048))
			wg.Wait()
			return 0
		case "ws-stderr":
			_, _ = ch.Write([]byte("clean-out"))
			_, _ = ch.Stderr().Write([]byte("   \t\n  "))
			return 0
		default:
			_, _ = ch.Write([]byte("ok:" + cmd))
			return 0
		}
	}, nil, false)
	defer stopSSH()
	hostStr, port := parseHostPort(t, addr)
	hLive, err := store.Add(Host{Name: "LiveHarden", Host: hostStr, Port: port, User: "ops", KeyID: key.ID})
	if err != nil {
		t.Fatal(err)
	}

	// NUL byte rejected before dialing.
	if res := store.ExecOnHost(context.Background(), hLive.ID, "uname\x00-a"); res.OK || !strings.Contains(res.Error, "NUL") {
		t.Fatalf("expected NUL byte rejection, got %+v", res)
	}
	// Pre-canceled context rejected before dialing.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if res := store.ExecOnHost(canceledCtx, hLive.ID, "uname"); res.OK || !strings.Contains(res.Error, "Zeitüberschreitung") {
		t.Fatalf("expected pre-canceled error, got %+v", res)
	}
	// Nil context succeeds.
	if res := store.ExecOnHost(nil, hLive.ID, "ping"); !res.OK || res.Output != "ok:ping" {
		t.Fatalf("expected nil context ExecOnHost to succeed, got %+v", res)
	}
	// Whitespace-only stderr does not append trailing newline.
	if res := store.ExecOnHost(context.Background(), hLive.ID, "ws-stderr"); !res.OK || res.Output != "clean-out" {
		t.Fatalf("expected clean output without stray newline, got %q (err=%q)", res.Output, res.Error)
	}
	// Flood output is capped at maxRemoteStdoutBytes + "\n" + maxRemoteStderrBytes.
	res := store.ExecOnHost(context.Background(), hLive.ID, "flood")
	if !res.OK {
		t.Fatalf("expected flood command OK, got %+v", res)
	}
	wantLen := maxRemoteStdoutBytes + 1 + maxRemoteStderrBytes
	if len(res.Output) != wantLen {
		t.Fatalf("expected capped combined output length %d, got %d", wantLen, len(res.Output))
	}

	// Server rejecting "session" channel hits NewSession failure in both ExecOnHost and RunRemoteCommand.
	noSessAddr, stopNoSess := startRejectingSSHServer(t, authPub, true, false, false, false)
	defer stopNoSess()
	nsHost, nsPort := parseHostPort(t, noSessAddr)
	hNoSess, err := store.Add(Host{Name: "NoSession", Host: nsHost, Port: nsPort, User: "ops", KeyID: key.ID})
	if err != nil {
		t.Fatal(err)
	}
	if r := store.ExecOnHost(context.Background(), hNoSess.ID, "uname"); r.OK || !strings.Contains(r.Error, "SSH-Session") {
		t.Fatalf("expected ExecOnHost NewSession error, got %+v", r)
	}
	if _, _, err := store.RunRemoteCommand(context.Background(), hNoSess.ID, "uname"); err == nil || !strings.Contains(err.Error(), "ssh session") {
		t.Fatalf("expected RunRemoteCommand session error, got %v", err)
	}

	// Server rejecting "exec" request hits session.Start failure in both ExecOnHost and RunRemoteCommand.
	noExecAddr, stopNoExec := startRejectingSSHServer(t, authPub, false, true, false, false)
	defer stopNoExec()
	neHost, nePort := parseHostPort(t, noExecAddr)
	hNoExec, err := store.Add(Host{Name: "NoExec", Host: neHost, Port: nePort, User: "ops", KeyID: key.ID})
	if err != nil {
		t.Fatal(err)
	}
	if r := store.ExecOnHost(context.Background(), hNoExec.ID, "uname"); r.OK || r.Error == "" {
		t.Fatalf("expected ExecOnHost Start error, got %+v", r)
	}
	if _, _, err := store.RunRemoteCommand(context.Background(), hNoExec.ID, "uname"); err == nil || !strings.Contains(err.Error(), "ssh start command") {
		t.Fatalf("expected RunRemoteCommand start error, got %v", err)
	}
}

func TestGroupsParserAndSaveErrorEdgeCases(t *testing.T) {
	// Empty input returns false directly from checkReadOnlyViolation.
	if denied, ok := checkReadOnlyViolation("   "); ok || denied != "" {
		t.Fatalf("expected empty command allowed, got (%q, %v)", denied, ok)
	}
	// Non-value flags in nice/timeout wrappers.
	if denied, ok := checkReadOnlyViolation("nice --verbose uname"); ok || denied != "" {
		t.Fatalf("expected nice --verbose uname allowed, got (%q, %v)", denied, ok)
	}
	if denied, ok := checkReadOnlyViolation("timeout -v 5 uname"); ok || denied != "" {
		t.Fatalf("expected timeout -v 5 uname allowed, got (%q, %v)", denied, ok)
	}
	// `--` separator in positionalArgs preserves remaining tokens for subcommand checks.
	if denied, ok := checkReadOnlyViolation("systemctl -- restart nginx"); !ok || denied != "systemctl restart" {
		t.Fatalf("expected systemctl -- restart nginx denied, got (%q, %v)", denied, ok)
	}

	// UpsertGroup save failure when groupsFile is a directory.
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(store.groupsFile)
	if err := os.Mkdir(store.groupsFile, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertGroup(SSHGroup{Name: "FailSave"}); err == nil {
		t.Fatal("expected UpsertGroup save error when groupsFile is a directory")
	}
}

func TestPassphrasesAndHostKeyEdgeCases(t *testing.T) {
	dir := t.TempDir()
	s := &Store{
		vaultKeyFile:        filepath.Join(dir, vaultKeyFileName),
		passphraseVaultFile: filepath.Join(dir, passphraseVaultFileName),
	}
	// passphraseVaultLocked lazy init & storeEncryptedPassphraseLocked nil map init.
	if err := s.storeEncryptedPassphraseLocked("k1", "secret"); err != nil {
		t.Fatalf("storeEncryptedPassphraseLocked: %v", err)
	}
	// getUnlockedSigner with nil unlockedSigners map.
	if sg := s.getUnlockedSigner("k1", "/tmp/none"); sg != nil {
		t.Fatal("expected nil signer when unlockedSigners is nil")
	}

	// loadPassphrases with corrupt JSON and with null entries.
	if err := os.WriteFile(s.passphraseVaultFile, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.loadPassphrases(); err == nil {
		t.Fatal("expected error for corrupt passphrase vault JSON")
	}
	if err := os.WriteFile(s.passphraseVaultFile, []byte(`{"version":1,"entries":null}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.loadPassphrases(); err != nil || s.savedPassphrases == nil {
		t.Fatalf("expected non-nil empty map for null entries, err=%v map=%v", err, s.savedPassphrases)
	}

	// autoUnlockSavedPassphrases with nil unlockedSigners and bad entries.
	keyStore, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	kGood, err := keyStore.GenerateEd25519KeyWithPassphrase("Enc", "enc@zenit", "good-pass", true)
	if err != nil {
		t.Fatal(err)
	}
	encWrongPass, err := keyStore.passphraseVaultLocked().EncryptRaw("wrong-pass")
	if err != nil {
		t.Fatal(err)
	}
	kWrong := SSHKey{ID: "sshkey-wrong", PrivateKeyPath: kGood.PrivateKeyPath}
	kMissingFile := SSHKey{ID: "sshkey-nofile", PrivateKeyPath: filepath.Join(dir, "missing_key")}
	kBadEnc := SSHKey{ID: "sshkey-badenc", PrivateKeyPath: kGood.PrivateKeyPath}
	kEmpty := SSHKey{ID: "sshkey-empty", PrivateKeyPath: ""}
	keyStore.keys = append(keyStore.keys, kWrong, kMissingFile, kBadEnc, kEmpty)
	keyStore.savedPassphrases[kWrong.ID] = encWrongPass
	keyStore.savedPassphrases[kMissingFile.ID] = keyStore.savedPassphrases[kGood.ID]
	keyStore.savedPassphrases[kBadEnc.ID] = "not-valid-ciphertext"
	keyStore.savedPassphrases[kEmpty.ID] = ""
	keyStore.unlockedSigners = nil
	keyStore.autoUnlockSavedPassphrases()
	if keyStore.unlockedSigners[kGood.ID] == nil {
		t.Fatal("expected valid saved passphrase key to auto-unlock")
	}
	if keyStore.unlockedSigners[kWrong.ID] != nil || keyStore.unlockedSigners[kMissingFile.ID] != nil || keyStore.unlockedSigners[kBadEnc.ID] != nil {
		t.Fatal("expected invalid passphrase entries to remain locked")
	}

	// resolveKnownHostsPath when HOME is unset.
	t.Setenv("HOME", "")
	sNoHome := &Store{}
	if got := sNoHome.resolveKnownHostsPath(); got != "" {
		t.Fatalf("expected empty known_hosts path without HOME, got %q", got)
	}

	// verifyOrPinHostKey saveLocked error when hostsFile is a directory.
	pinDir := t.TempDir()
	pinStore, err := NewStore(pinDir)
	if err != nil {
		t.Fatal(err)
	}
	pinStore.knownHostsPath = filepath.Join(pinDir, "known_hosts")
	h, err := pinStore.Add(Host{Name: "PinFail", Host: "127.0.0.1", Port: 22, User: "ops"})
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(pinStore.filePath)
	if err := os.Mkdir(pinStore.filePath, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := pinStore.verifyOrPinHostKey(h.ID, "127.0.0.1:22", &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}, readSSHPubKey(t, kGood.PublicKey)); err == nil || !strings.Contains(err.Error(), "gepinnt") {
		t.Fatalf("expected pin save failure, got %v", err)
	}
}

func TestHandleTerminalWSRejectionPaths(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.knownHostsPath = filepath.Join(dir, "known_hosts")
	key, err := store.GenerateEd25519Key("WS Reject Key", "wsr@zenit")
	if err != nil {
		t.Fatal(err)
	}
	authPub := readSSHPubKey(t, key.PublicKey)

	cases := []struct {
		name          string
		rejectSession bool
		rejectPty     bool
		rejectShell   bool
		wantErrSubstr string
	}{
		{name: "reject session", rejectSession: true, wantErrSubstr: "SSH-Session"},
		{name: "reject pty", rejectPty: true, wantErrSubstr: "PTY-Anforderung"},
		{name: "reject shell", rejectShell: true, wantErrSubstr: "Remote-Shell"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			addr, stop := startRejectingSSHServer(t, authPub, tc.rejectSession, false, tc.rejectPty, tc.rejectShell)
			defer stop()
			hostStr, port := parseHostPort(t, addr)
			h, err := store.Add(Host{Name: tc.name, Host: hostStr, Port: port, User: "ops", KeyID: key.ID})
			if err != nil {
				t.Fatal(err)
			}
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				store.HandleTerminalWS(w, r, h.ID)
			}))
			defer ts.Close()

			wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")
			conn, _, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": {ts.URL}})
			if err != nil {
				t.Fatalf("ws dial: %v", err)
			}
			defer conn.Close()

			var found bool
			for range 5 {
				var msg TerminalMessage
				if readErr := conn.ReadJSON(&msg); readErr != nil {
					break
				}
				if msg.Type == "error" && strings.Contains(msg.Data, tc.wantErrSubstr) {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("expected WS error containing %q", tc.wantErrSubstr)
			}
		})
	}
}

func TestGroupCommandPOSIXBackslashEscapes(t *testing.T) {
	ro := SSHGroup{Name: "RO", AccessMode: AccessReadOnly}
	rw := SSHGroup{
		Name:            "RW",
		AccessMode:      AccessReadWrite,
		BlockedCommands: []string{"kubectl delete", "drop database"},
	}

	// Read-only bypass vectors using POSIX backslash escapes MUST be blocked.
	deniedRO := []string{
		`\rm -rf /`,
		`r\m -rf /`,
		`\rm /tmp/a`,
		`r\m /tmp/a`,
		`\\rm -rf /`,
		`\\rm /tmp/a`,
		`\\\rm /tmp/a`,
		`s\udo rm -rf /`,
		`s\udo ls`,
		`\\s\udo ls`,
		`c\hmod 777 /tmp/a`,
		`/bin/\rm -rf /`,
		`/bin/\rm /tmp/a`,
		`/bin/\\rm /tmp/a`,
		`d\d of=/tmp/x`,
		`m\kfs /dev/sda`,
		`sh\utdown -h now`,
		`re\boot`,
		`e\nv -u FOO s\udo \rm /tmp/a`,
		`t\imeout 5 sh\utdown -h now`,
		`c\ommand \rm /tmp/a`,
		`n\ice -n 5 c\hmod 755 /tmp/a`,
		`LANG=C r\m /tmp/a`,
		`systemctl re\start nginx`,
		`docker com\pose d\own`,
		`kubectl -n prod \delete pod api`,
		`git -C /srv/app p\ush`,
		`sed \-i 's/a/b/' /tmp/f`,
		`sed -r\i 's/a/b/' /tmp/f`,
		`find /tmp -d\elete`,
		`crontab \-e`,
	}
	for _, cmd := range deniedRO {
		if err := CheckGroupCommandAllowed(ro, cmd); err == nil {
			t.Errorf("read-only group MUST block backslash-escaped %q, but it was allowed", cmd)
		}
	}

	// Read-write global and group blocklist bypass vectors MUST be blocked.
	deniedRW := []string{
		`\rm -rf /`,
		`r\m -rf /`,
		`r\m -rf /*`,
		`\\rm -rf /`,
		`s\udo r\m -rf /`,
		`/bin/\rm -rf /`,
		`rm \-rf \/`,
		`m\kfs /dev/sda`,
		`m\kfs.ext4 /dev/sda1`,
		`d\d i\f=/dev/zero of=/dev/sda`,
		"r\\\nm -rf /",
		`echo "ok\\" && r\m -rf /`,
		`echo 'ok\\' && m\kfs /dev/sda`,
		`k\ubectl d\elete pod api`,
	}
	for _, cmd := range deniedRW {
		if err := CheckGroupCommandAllowed(rw, cmd); err == nil {
			t.Errorf("read-write group MUST block backslash-escaped %q, but it was allowed", cmd)
		}
	}

	// Safe commands with quoted escapes, regex backslashes, or escaped paths MUST be allowed.
	allowedRO := []string{
		`echo "hello\nworld"`,
		`echo 'hello\nworld'`,
		`echo "a\\nb"`,
		`printf "line1\nline2\n"`,
		`grep -E 'a\+b' /var/log/syslog`,
		`grep 'r\m' /var/log/syslog`,
		`ls /tmp/my\ dir`,
		`cat /etc/pa\sswd`,
		`cat "/tmp/file\name"`,
		`systemctl status re\boot-guard`,
		`find /tmp -name "foo\ -delete"`,
		`find /tmp -name foo\ -delete`,
	}
	for _, cmd := range allowedRO {
		if err := CheckGroupCommandAllowed(ro, cmd); err != nil {
			t.Errorf("read-only group should allow safe command %q, got: %v", cmd, err)
		}
	}

	allowedRW := []string{
		`echo "hello\nworld"`,
		`echo 'r\m -rf /'`,
		`echo "r\m -rf /"`,
		`echo 'm\kfs'`,
		`echo "m\kfs"`,
		`echo "drop da\tabase"`,
	}
	for _, cmd := range allowedRW {
		if err := CheckGroupCommandAllowed(rw, cmd); err != nil {
			t.Errorf("read-write group should allow safe command %q, got: %v", cmd, err)
		}
	}

	// Direct normalization checks for unquoted escapes, escaped pairs, quotes, and line continuations.
	escapeCases := []struct {
		in   string
		want string
	}{
		{`\rm`, `rm`},
		{`r\m`, `rm`},
		{`s\udo`, `sudo`},
		{`c\hmod`, `chmod`},
		{`/bin/\rm`, `/bin/rm`},
		{`\\rm`, `\rm`},
		{`a\\b`, `a\b`},
		{`echo "hello\nworld"`, `echo "hello\nworld"`},
		{`echo "a\\nb"`, `echo "a\nb"`},
		{`echo "a\"b"`, `echo "a"b"`},
		{`echo 'r\m'`, `echo 'r\m'`},
		{`echo 'a\\b'`, `echo 'a\\b'`},
		{"r\\\nm", `rm`},
		{"echo \"a\\\nb\"", `echo "ab"`},
		{`foo\`, `foo\`},
	}
	for _, tc := range escapeCases {
		if got := normalizePOSIXEscapes(tc.in); got != tc.want {
			t.Errorf("normalizePOSIXEscapes(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Direct tokenizer checks for Windows drive paths and escaped whitespace.
	tokenCases := []struct {
		in   string
		want []string
	}{
		{`c:\windows\system32\rm /tmp/a`, []string{`c:\windows\system32\rm`, `/tmp/a`}},
		{`ls /tmp/my\ dir`, []string{`ls`, `/tmp/my dir`}},
		{`echo "hello\nworld"`, []string{`echo`, `"hello\nworld"`}},
		{`echo "foo\\" r\m`, []string{`echo`, `"foo\"`, `rm`}},
		{`\\rm /tmp/a`, []string{`\rm`, `/tmp/a`}},
	}
	for _, tc := range tokenCases {
		if got := splitAndNormalizePOSIXTokens(tc.in); !slices.Equal(got, tc.want) {
			t.Errorf("splitAndNormalizePOSIXTokens(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
