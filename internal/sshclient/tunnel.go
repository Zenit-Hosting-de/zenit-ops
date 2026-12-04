package sshclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
)

const (
	maxRemoteStdoutBytes = 2 * 1024 * 1024 // 2 MiB
	maxRemoteStderrBytes = 128 * 1024      // 128 KiB
)

// limitedBuffer captures up to limit bytes and discards any excess without returning an error.
type limitedBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rem := b.limit - b.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:rem])
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// OpenLocalTunnel opens a local TCP port-forwarding listener (127.0.0.1:0) that tunnels
// connections through the specified SSH host to remoteAddr (e.g. "127.0.0.1:5432" or "postgres.svc:5432").
// The returned closeFn is idempotent and closes both the local listener and the underlying SSH client.
func (s *Store) OpenLocalTunnel(ctx context.Context, hostID, remoteAddr string) (string, func(), error) {
	if s == nil {
		return "", nil, errors.New("ssh store is nil")
	}
	hostID = strings.TrimSpace(hostID)
	if hostID == "" {
		return "", nil, errors.New("ssh hostId is required")
	}
	remoteAddr = strings.TrimSpace(remoteAddr)
	if remoteAddr == "" {
		return "", nil, errors.New("remoteAddr is required")
	}
	host, ok := s.Get(hostID)
	if !ok {
		return "", nil, fmt.Errorf("ssh host %q not found", hostID)
	}

	if ctx == nil {
		ctx = context.Background()
	}

	client, err := s.dialHost(ctx, host)
	if err != nil {
		return "", nil, fmt.Errorf("ssh dial %s (%s:%d): %w", host.Name, host.Host, host.Port, err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = client.Close()
		return "", nil, fmt.Errorf("listen local tunnel: %w", err)
	}

	var closeOnce sync.Once
	closeFn := func() {
		closeOnce.Do(func() {
			_ = ln.Close()
			_ = client.Close()
		})
	}

	go func() {
		for {
			localConn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go forwardTunnelConn(client, localConn, remoteAddr)
		}
	}()

	return ln.Addr().String(), closeFn, nil
}

func forwardTunnelConn(client *ssh.Client, localConn net.Conn, remoteAddr string) {
	defer localConn.Close()
	remoteConn, err := client.Dial("tcp", remoteAddr)
	if err != nil {
		return
	}
	defer remoteConn.Close()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(remoteConn, localConn)
		if cw, ok := remoteConn.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(localConn, remoteConn)
		if cw, ok := localConn.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
	}()
	wg.Wait()
}

// RunRemoteCommand executes a single non-interactive command on the configured SSH host,
// respecting ctx cancellation and capping stdout to 2 MiB and stderr to 128 KiB.
func (s *Store) RunRemoteCommand(ctx context.Context, hostID, command string) (string, string, error) {
	if s == nil {
		return "", "", errors.New("ssh store is nil")
	}
	hostID = strings.TrimSpace(hostID)
	if hostID == "" {
		return "", "", errors.New("ssh hostId is required")
	}
	command = strings.TrimSpace(command)
	if command == "" {
		return "", "", errors.New("remote command is required")
	}
	host, ok := s.Get(hostID)
	if !ok {
		return "", "", fmt.Errorf("ssh host %q not found", hostID)
	}

	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}

	client, err := s.dialHost(ctx, host)
	if err != nil {
		return "", "", fmt.Errorf("ssh dial %s (%s:%d): %w", host.Name, host.Host, host.Port, err)
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		return "", "", fmt.Errorf("ssh session: %w", err)
	}
	defer session.Close()

	stdoutBuf := &limitedBuffer{limit: maxRemoteStdoutBytes}
	stderrBuf := &limitedBuffer{limit: maxRemoteStderrBytes}
	session.Stdout = stdoutBuf
	session.Stderr = stderrBuf

	if err := session.Start(command); err != nil {
		return stdoutBuf.String(), stderrBuf.String(), fmt.Errorf("ssh start command: %w", err)
	}

	done := make(chan error, 1)
	go func() {
		done <- session.Wait()
	}()

	select {
	case waitErr := <-done:
		return stdoutBuf.String(), stderrBuf.String(), waitErr
	case <-ctx.Done():
		_ = session.Signal(ssh.SIGKILL)
		_ = session.Close()
		_ = client.Close()
		<-done
		return stdoutBuf.String(), stderrBuf.String(), ctx.Err()
	}
}
