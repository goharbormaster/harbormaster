package ssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	xssh "golang.org/x/crypto/ssh"
)

func TestPrepareCommand(t *testing.T) {
	tests := []struct {
		name     string
		cmd      string
		cfg      SSHConfig
		want     string
		wantPass bool
	}{
		{"root unchanged", "sudo ls", SSHConfig{SSHUser: "root", SSHPassword: "pw"}, "sudo ls", false},
		{"empty user treated as root", "sudo ls", SSHConfig{SSHPassword: "pw"}, "sudo ls", false},
		{"no sudo unchanged", "ls -la", SSHConfig{SSHUser: "alice", SSHPassword: "pw"}, "ls -la", false},
		{"non-root with password wraps in sudo -S", "sudo ls && sudo whoami", SSHConfig{SSHUser: "alice", SSHPassword: "pw"}, "sudo -S -p '' sh -c 'sudo ls && sudo whoami'", true},
		{"non-root quote escaped", "sudo echo 'x'", SSHConfig{SSHUser: "alice", SSHPassword: "pw"}, `sudo -S -p '' sh -c 'sudo echo '\''x'\'''`, true},
		{"non-root without password uses sudo -n", "sudo ls", SSHConfig{SSHUser: "alice"}, "sudo -n ls", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, needsPass := prepareCommand(tt.cmd, tt.cfg)
			if got != tt.want || needsPass != tt.wantPass {
				t.Errorf("prepareCommand(%q) = (%q, %v), want (%q, %v)", tt.cmd, got, needsPass, tt.want, tt.wantPass)
			}
		})
	}
}

func TestPreviewCommand(t *testing.T) {
	// Whitespace collapses to one line; secrets are redacted.
	got := previewCommand("sudo kubeadm join 10.0.0.1:6443 --token abc.def --certificate-key SECRET123 --control-plane\n")
	want := "sudo kubeadm join 10.0.0.1:6443 --token *** --certificate-key *** --control-plane"
	if got != want {
		t.Errorf("previewCommand = %q, want %q", got, want)
	}
	// Long commands are truncated with an ellipsis.
	long := previewCommand(strings.Repeat("x ", 300))
	if len(long) > 243 || !strings.HasSuffix(long, "...") {
		t.Errorf("long preview = len %d %q..., want ≤243 chars ending ...", len(long), long[:20])
	}
	if strings.Contains(long, "SECRET") {
		t.Error("preview leaked secret material")
	}
}

func TestResolveSSHAddress(t *testing.T) {
	tests := map[string]string{
		"192.168.1.10":       "192.168.1.10:22",
		"192.168.1.10:2222":  "192.168.1.10:2222",
		"  example.local  ":  "example.local:22",
		"[2001:db8::1]":      "[2001:db8::1]:22",
		"2001:db8::1":        "[2001:db8::1]:22",
		"[2001:db8::1]:2200": "[2001:db8::1]:2200",
	}
	for in, want := range tests {
		if got := resolveSSHAddress(in); got != want {
			t.Errorf("resolveSSHAddress(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRunSSHContextCancelledReturnsImmediately(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := RunSSHContext(ctx, "192.0.2.1", SSHConfig{SSHUser: "root", SSHPassword: "pw"}, "true")
	if err == nil {
		t.Fatal("cancelled context must fail")
	}
	if !errors.Is(err, context.Canceled) && !strings.Contains(err.Error(), "context canceled") {
		t.Errorf("want context-canceled error, got: %v", err)
	}
}

func newEd25519Pub(t *testing.T) xssh.PublicKey {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := xssh.NewPublicKey(priv.Public())
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

func TestHostKeyCallbackStrictKnownHosts(t *testing.T) {
	SetInsecureHostKey(false)
	defer SetInsecureHostKey(false)

	good := newEd25519Pub(t)
	khPath := filepath.Join(t.TempDir(), "known_hosts")
	line := "127.0.0.1 " + strings.TrimSpace(string(xssh.MarshalAuthorizedKey(good)))
	if err := os.WriteFile(khPath, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HARBORMASTER_SSH_KNOWN_HOSTS", khPath)

	cb, err := hostKeyCallback(SSHConfig{})
	if err != nil {
		t.Fatal(err)
	}
	addr := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}
	// knownhosts expects the dial address ("host:port") as first argument,
	// which is what ssh.Dial passes in production.
	if err := cb("127.0.0.1:22", addr, good); err != nil {
		t.Errorf("matching host key rejected: %v", err)
	}
	if err := cb("127.0.0.1:22", addr, newEd25519Pub(t)); err == nil {
		t.Error("mismatched host key accepted in strict mode")
	}
}

// Unknown hosts are trust-on-first-use recorded (fresh lab VMs),
// then verified strictly on later connections; a different key for
// the now-known host is rejected.
func TestHostKeyCallbackTOFU(t *testing.T) {
	SetInsecureHostKey(false)
	defer SetInsecureHostKey(false)

	khPath := filepath.Join(t.TempDir(), ".ssh", "known_hosts") // does not exist yet
	t.Setenv("HARBORMASTER_SSH_KNOWN_HOSTS", khPath)

	cb, err := hostKeyCallback(SSHConfig{})
	if err != nil {
		t.Fatal(err)
	}
	addr := &net.TCPAddr{IP: net.ParseIP("192.0.2.55"), Port: 22}
	key := newEd25519Pub(t)
	if err := cb("192.0.2.55:22", addr, key); err != nil {
		t.Fatalf("TOFU first contact rejected: %v", err)
	}
	content, err := os.ReadFile(khPath)
	if err != nil {
		t.Fatalf("known_hosts was not created: %v", err)
	}
	if !strings.Contains(string(content), "192.0.2.55") || !strings.Contains(string(content), key.Type()) {
		t.Errorf("recorded known_hosts line missing host/key: %s", content)
	}

	// Fresh callback (new dial) verifies against the recorded key.
	cb2, err := hostKeyCallback(SSHConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if err := cb2("192.0.2.55:22", addr, key); err != nil {
		t.Errorf("recorded key rejected on second contact: %v", err)
	}
	if err := cb2("192.0.2.55:22", addr, newEd25519Pub(t)); err == nil {
		t.Error("different key for a known host accepted after TOFU")
	}
}

func TestHostKeyCallbackInsecureAcceptsAny(t *testing.T) {
	SetInsecureHostKey(true)
	defer SetInsecureHostKey(false)

	cb, err := hostKeyCallback(SSHConfig{})
	if err != nil {
		t.Fatal(err)
	}
	addr := &net.TCPAddr{IP: net.ParseIP("192.0.2.1"), Port: 22}
	if err := cb("anything", addr, newEd25519Pub(t)); err != nil {
		t.Errorf("insecure mode must accept any host key, got: %v", err)
	}
}

func TestTailBuffer(t *testing.T) {
	tests := []struct {
		name   string
		limit  int
		writes []string
		want   string
	}{
		{"under limit", 16, []string{"hello", " ", "world"}, "hello world"},
		{"exact limit", 5, []string{"ab", "cde"}, "abcde"},
		{"overflow chunked", 8, []string{"abcd", "efgh", "ij"}, "cdefghij"},
		{"single write over limit", 5, []string{"abcdefgh"}, "defgh"},
		{"wrap repeatedly", 4, []string{"a", "b", "c", "d", "e", "f"}, "cdef"},
		{"wrap mid-chunk", 8, []string{"abcde", "fghij"}, "cdefghij"},
		{"zero limit discards", 0, []string{"abc"}, ""},
		{"empty writes", 8, []string{"", "ab", ""}, "ab"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTailBuffer(tt.limit)
			for _, w := range tt.writes {
				n, err := b.Write([]byte(w))
				if err != nil || n != len(w) {
					t.Fatalf("Write(%q) = (%d, %v), want (%d, nil)", w, n, err, len(w))
				}
			}
			if got := b.String(); got != tt.want {
				t.Errorf("String() = %q, want %q", got, tt.want)
			}
			if b.Len() != len(tt.want) {
				t.Errorf("Len() = %d, want %d", b.Len(), len(tt.want))
			}
		})
	}
}

// The retained content must always be exactly the last limit bytes of
// the stream, for any chunking (this exercises ring growth + wrap).
func TestTailBufferMatchesReferenceTail(t *testing.T) {
	const total = 50000
	stream := make([]byte, total)
	for i := range stream {
		stream[i] = byte((i * 31) % 256)
	}
	for _, limit := range []int{1, 7, 16, 100, 8192, 16384} {
		for _, chunk := range []int{1, 3, 7, 64, 1000, 8191} {
			b := newTailBuffer(limit)
			for off := 0; off < total; off += chunk {
				end := min(total, off+chunk)
				if _, err := b.Write(stream[off:end]); err != nil {
					t.Fatal(err)
				}
			}
			want := string(stream[total-limit:])
			if got := b.String(); got != want {
				t.Errorf("limit=%d chunk=%d: String() mismatch (len got %d want %d)", limit, chunk, len(got), len(want))
			}
			if b.Len() != limit {
				t.Errorf("limit=%d chunk=%d: Len() = %d, want %d", limit, chunk, b.Len(), limit)
			}
		}
	}
}

// A peer that accepts TCP but never speaks SSH must not hang the dial
// past the context deadline, even with a long cfg timeout. Regression
// test: ssh.Dial only bounded the handshake by cfg.Timeout, ignoring ctx.
func TestDialSSHClientWithRetryHandshakeRespectsCtx(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	defer func() {
		_ = ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			_ = c.Close()
		}
	}()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()

	cfg := &xssh.ClientConfig{
		User:            "root",
		HostKeyCallback: xssh.InsecureIgnoreHostKey(),
		Timeout:         30 * time.Second,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err = dialSSHClientWithRetry(ctx, ln.Addr().String(), cfg)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("dial to silent peer must fail")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("want context deadline error, got: %v", err)
	}
	if elapsed > 3*time.Second {
		t.Errorf("dial took %v; ctx deadline (250ms) should bound the handshake attempt", elapsed)
	}
}
