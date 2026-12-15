package ssh

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// insecureHostKey, when true, disables SSH host-key verification. Set at
// startup from --insecure-ssh-hostkey / HARBORMASTER_SSH_INSECURE_HOSTKEY.
var insecureHostKey atomic.Bool

var warnInsecureHostKeyOnce sync.Once

// SetInsecureHostKey enables/disables skipping SSH host-key verification.
func SetInsecureHostKey(v bool) {
	insecureHostKey.Store(v)
}

// knownHostsMu serializes known_hosts appends (parallel node
// provisioning may record several new host keys at once).
var knownHostsMu sync.Mutex

func knownHostsPath() string {
	if path := strings.TrimSpace(os.Getenv("HARBORMASTER_SSH_KNOWN_HOSTS")); path != "" {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".ssh", "known_hosts")
}

// appendKnownHost records a host key in known_hosts (creating the
// parent directory and file as needed).
func appendKnownHost(path, hostname string, key ssh.PublicKey) error {
	knownHostsMu.Lock()
	defer knownHostsMu.Unlock()

	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintln(f, knownhosts.Line([]string{hostname}, key))
	return err
}

// hostKeyCallback returns the SSH host-key verifier:
//
//   - insecure mode (per-cluster cfg.InsecureHostKey or the
//     process-wide --insecure-ssh-hostkey default): accept anything;
//   - otherwise: known_hosts verification with trust-on-first-use —
//     an UNKNOWN host's key is recorded (with a warning) and
//     accepted, so freshly cloned lab VMs (new keys, DHCP addresses
//     that shift between deploys) can be provisioned on first
//     contact, while a MISMATCHED key for a known host is rejected
//     strictly.
//
// Previously the mere existence of ~/.ssh/known_hosts flipped the
// verifier to strict-by-IP, so provisioning a brand-new VM failed
// with "knownhosts: key is unknown" on any machine with a populated
// known_hosts, while working insecurely on clean machines. Set
// HARBORMASTER_SSH_KNOWN_HOSTS to override the file location.
func hostKeyCallback(cfg SSHConfig) (ssh.HostKeyCallback, error) {
	if cfg.InsecureHostKey || insecureHostKey.Load() {
		warnInsecureHostKeyOnce.Do(func() {
			slog.Warn("SSH host-key verification is DISABLED (insecure mode requested); connections are not authenticated")
		})
		return ssh.InsecureIgnoreHostKey(), nil
	}

	path := knownHostsPath()
	if path == "" {
		// Fail closed: silently skipping verification when no home
		// directory exists turned a deployment-environment quirk
		// into unauthenticated SSH. Point
		// HARBORMASTER_SSH_KNOWN_HOSTS at a writable file instead
		// (the Docker image and Helm chart set HOME/data defaults).
		return nil, fmt.Errorf("cannot locate known_hosts (no home directory); set HARBORMASTER_SSH_KNOWN_HOSTS to a writable path")
	}

	strict, err := knownhosts.New(path)
	if err != nil {
		if !os.IsNotExist(err) {
			if _, statErr := os.Stat(path); statErr != nil && !os.IsNotExist(statErr) {
				return nil, err
			}
			if _, statErr := os.Stat(path); statErr == nil {
				// File exists but failed to parse: surface it.
				return nil, err
			}
		}
		// Missing file: verify against an empty database (every host
		// is "unknown" and takes the TOFU path below).
		strict = func(hostname string, remote net.Addr, key ssh.PublicKey) error {
			return &knownhosts.KeyError{}
		}
	}

	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		err := strict(hostname, remote, key)
		if err == nil {
			return nil
		}
		var keyErr *knownhosts.KeyError
		if errors.As(err, &keyErr) && len(keyErr.Want) == 0 {
			if aerr := appendKnownHost(path, hostname, key); aerr != nil {
				return fmt.Errorf("record new host key for %s: %w", hostname, aerr)
			}
			slog.Warn("SSH host key not in known_hosts; recording it (trust on first use) — verify fingerprints if your network is untrusted",
				"host", hostname, "key", key.Type(), "fingerprint", ssh.FingerprintSHA256(key), "known_hosts", path)
			return nil
		}
		return err
	}, nil
}

// isHostKeyVerificationErr reports whether err is a host-key verdict
// (unknown-after-TOFU-failure, mismatch, revoked) that retrying the
// same dial cannot fix.
func isHostKeyVerificationErr(err error) bool {
	var keyErr *knownhosts.KeyError
	var revokedErr *knownhosts.RevokedError
	return errors.As(err, &keyErr) || errors.As(err, &revokedErr)
}

const (
	defaultSSHPort       = "22"
	sshDialTimeout       = 15 * time.Second
	sshProbeDialTimeout  = 2 * time.Second
	sshProbeInterval     = 3 * time.Second
	sshAuthRetryAttempts = 6
	sshAuthRetryDelay    = 3 * time.Second
	// sshCancelGraceTimeout bounds how long RunSSHContext waits for the
	// session goroutine to finish after closing the client on cancel.
	sshCancelGraceTimeout = 5 * time.Second
	// maxSSHOutputBytes caps retained stdout/stderr per stream; only the
	// tail (last bytes) is kept so a chatty remote command cannot OOM us.
	maxSSHOutputBytes = 4 << 20 // 4 MiB per stream
)

// tailBuffer is a bounded io.Writer that retains only the most recent
// limit bytes, discarding older head bytes beyond the cap. It backs
// onto a ring buffer that grows (up to limit) only as needed, so small
// outputs do not allocate the full cap. Not safe for concurrent use;
// each SSH stream has its own buffer written by a single goroutine.
type tailBuffer struct {
	buf    []byte // ring storage; len(buf) <= limit, grows on demand
	limit  int
	start  int // index of the oldest retained byte
	length int
}

func newTailBuffer(limit int) *tailBuffer {
	if limit < 0 {
		limit = 0
	}
	return &tailBuffer{limit: limit}
}

// growRing resizes the ring to newCap (<= limit), linearizing the
// retained bytes to the front. Caller ensures newCap >= needed.
func (b *tailBuffer) growRing(newCap int) {
	if newCap <= len(b.buf) {
		return
	}
	nb := make([]byte, newCap)
	if b.length > 0 {
		first := min(b.length, len(b.buf)-b.start)
		copy(nb, b.buf[b.start:b.start+first])
		if first < b.length {
			copy(nb[first:], b.buf[:b.length-first])
		}
	}
	b.buf = nb
	b.start = 0
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if n == 0 || b.limit == 0 {
		return n, nil
	}
	if n >= b.limit {
		if len(b.buf) < b.limit {
			b.buf = make([]byte, b.limit)
		}
		copy(b.buf, p[n-b.limit:])
		b.start = 0
		b.length = b.limit
		return n, nil
	}

	needed := b.length + n
	if needed > b.limit {
		needed = b.limit
	}
	if needed > len(b.buf) {
		newCap := max(needed, 2*len(b.buf))
		if len(b.buf) == 0 {
			newCap = max(needed, min(b.limit, 8192))
		}
		if newCap > b.limit {
			newCap = b.limit
		}
		b.growRing(newCap)
	}

	capLen := len(b.buf)
	pos := (b.start + b.length) % capLen
	first := min(n, capLen-pos)
	copy(b.buf[pos:pos+first], p[:first])
	if first < n {
		copy(b.buf[:n-first], p[first:])
	}
	if b.length+n > b.limit {
		b.start = (b.start + b.length + n - b.limit) % capLen
		b.length = b.limit
	} else {
		b.length += n
	}
	return n, nil
}

func (b *tailBuffer) Len() int { return b.length }

func (b *tailBuffer) String() string {
	if b.length == 0 {
		return ""
	}
	if b.start+b.length <= len(b.buf) {
		return string(b.buf[b.start : b.start+b.length])
	}
	var sb strings.Builder
	sb.Grow(b.length)
	sb.Write(b.buf[b.start:])
	sb.Write(b.buf[:b.length-(len(b.buf)-b.start)])
	return sb.String()
}

func WaitForSSH(ctx context.Context, ip string, timeout time.Duration) error {
	addr := resolveSSHAddress(ip)
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	dialer := net.Dialer{Timeout: sshProbeDialTimeout}

	for {
		conn, err := dialer.DialContext(pollCtx, "tcp", addr)
		if err == nil {
			_ = conn.Close()
			return nil
		}

		if pollCtx.Err() != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("timed out waiting for SSH on %s after %s", addr, timeout)
		}

		timer := time.NewTimer(sshProbeInterval)
		select {
		case <-pollCtx.Done():
			timer.Stop()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("timed out waiting for SSH on %s after %s", addr, timeout)
		case <-timer.C:
		}
	}
}

func RunSSH(ip string, cfg SSHConfig, command string) (string, error) {
	return RunSSHContext(context.Background(), ip, cfg, command)
}

func RunSSHContext(ctx context.Context, ip string, cfg SSHConfig, command string) (string, error) {
	sshCfg, err := buildClientConfig(cfg)
	if err != nil {
		return "", err
	}

	addr := resolveSSHAddress(ip)

	client, err := dialSSHClientWithRetry(ctx, addr, sshCfg)
	if err != nil {
		return "", err
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("ssh session: %w", err)
	}
	defer session.Close()

	slog.Debug("ssh command", "host", addr, "command", previewCommand(command))

	wrappedCommand, needsSudoPass := prepareCommand(command, cfg)
	if needsSudoPass {
		session.Stdin = strings.NewReader(cfg.SSHPassword + "\n")
	}

	stdout := newTailBuffer(maxSSHOutputBytes)
	stderr := newTailBuffer(maxSSHOutputBytes)
	session.Stdout = stdout
	session.Stderr = stderr

	// x/crypto/ssh sessions are not context-aware: run the command in a
	// goroutine and close the client on cancellation to unblock it.
	done := make(chan error, 1)
	go func() {
		done <- session.Run(wrappedCommand)
	}()

	select {
	case err := <-done:
		if err != nil {
			if ctx.Err() != nil {
				return "", fmt.Errorf("ssh command canceled: %w", ctx.Err())
			}
			return "", fmt.Errorf("ssh command failed: %w (stderr: %s)", err, strings.TrimSpace(stderr.String()))
		}
	case <-ctx.Done():
		_ = client.Close()
		// Closing the client should unblock the session, but never
		// block forever if it doesn't: give up after a grace period.
		timer := time.NewTimer(sshCancelGraceTimeout)
		select {
		case <-done:
			timer.Stop()
		case <-timer.C:
		}
		return "", fmt.Errorf("ssh command canceled: %w", ctx.Err())
	}

	return stdout.String(), nil
}

// Private helpers

// secretFlagRe matches credential-bearing flag values in commands
// (kubeadm join --token / --certificate-key) so debug previews of
// executed commands never leak join credentials into logs.
var secretFlagRe = regexp.MustCompile(`(--(certificate-key|token)\s+)\S+`)

// previewCommand renders a one-line, length-capped preview of a
// command for debug logging, with secret flag values redacted.
func previewCommand(command string) string {
	s := strings.Join(strings.Fields(command), " ")
	s = secretFlagRe.ReplaceAllString(s, "${1}***")
	const maxLen = 240
	if len(s) > maxLen {
		s = s[:maxLen] + "..."
	}
	return s
}

// dialSSHClientOnce performs a single dial+handshake attempt bounded
// by min(cfg timeout, ctx deadline). Cancellation/expiry of the
// attempt context unblocks a hanging handshake promptly: the conn
// deadline fires at the deadline, and a watcher closes the conn on
// earlier cancellation. The deadline is cleared after the handshake
// so a healthy connection is not left with a stale deadline; the
// watcher is disarmed (handshakeDone) before the attempt context is
// cancelled on return, so it cannot close a successful conn.
func dialSSHClientOnce(ctx context.Context, addr string, sshCfg *ssh.ClientConfig) (*ssh.Client, error) {
	timeout := sshCfg.Timeout
	if timeout == 0 {
		timeout = sshDialTimeout
	}
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining < timeout {
			timeout = remaining
		}
	}
	if timeout <= 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, context.DeadlineExceeded
	}

	attemptCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	conn, err := (&net.Dialer{}).DialContext(attemptCtx, "tcp", addr)
	if err != nil {
		return nil, err
	}

	if deadline, ok := attemptCtx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	var handshakeMu sync.Mutex
	handshakeDone := false
	go func() {
		<-attemptCtx.Done()
		handshakeMu.Lock()
		done := handshakeDone
		handshakeMu.Unlock()
		if !done {
			_ = conn.Close()
		}
	}()

	// Our attempt deadline governs the handshake; zero Timeout so
	// NewClientConn does not extend it back out to the cfg timeout.
	handshakeCfg := *sshCfg
	handshakeCfg.Timeout = 0
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, &handshakeCfg)

	handshakeMu.Lock()
	handshakeDone = true
	handshakeMu.Unlock()
	_ = conn.SetDeadline(time.Time{})

	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return ssh.NewClient(sshConn, chans, reqs), nil
}

func dialSSHClientWithRetry(ctx context.Context, addr string, sshCfg *ssh.ClientConfig) (*ssh.Client, error) {
	var lastErr error

	for attempt := 1; attempt <= sshAuthRetryAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		client, err := dialSSHClientOnce(ctx, addr, sshCfg)
		if err == nil {
			return client, nil
		}
		lastErr = fmt.Errorf("ssh dial: %w", err)
		if isHostKeyVerificationErr(err) {
			// Host-key verdicts are deterministic for a given key —
			// retrying the same dial cannot change the outcome.
			break
		}
		if err := ctx.Err(); err != nil {
			// Parent context ended during the attempt; retrying
			// cannot help and would only delay the caller.
			return nil, err
		}

		if attempt == sshAuthRetryAttempts {
			break
		}

		timer := time.NewTimer(sshAuthRetryDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}

	return nil, fmt.Errorf("ssh dial %s after %d attempts: %w", addr, sshAuthRetryAttempts, lastErr)
}

func resolveSSHAddress(host string) string {
	trimmed := strings.TrimSpace(host)
	if _, _, err := net.SplitHostPort(trimmed); err == nil {
		return trimmed
	}
	// Bare IPv6 literal, optionally bracketed ("2001:db8::1" or "[2001:db8::1]"):
	// strip any existing brackets so JoinHostPort does not double-bracket it.
	unbracketed := strings.TrimSuffix(strings.TrimPrefix(trimmed, "["), "]")
	if ip := net.ParseIP(unbracketed); ip != nil && strings.Contains(unbracketed, ":") {
		return net.JoinHostPort(unbracketed, defaultSSHPort)
	}
	return net.JoinHostPort(trimmed, defaultSSHPort)
}

func buildClientConfig(cfg SSHConfig) (*ssh.ClientConfig, error) {
	var authMethods []ssh.AuthMethod

	if key := strings.ReplaceAll(strings.TrimSpace(cfg.SSHKey), "\r\n", "\n"); key != "" {
		signer, err := parsePrivateKeyWithOptionalPassphrase([]byte(key), cfg.SSHPassword)
		if err != nil {
			return nil, err
		}
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	}

	if cfg.SSHPassword != "" {
		password := cfg.SSHPassword
		authMethods = append(authMethods,
			ssh.Password(password),
			ssh.KeyboardInteractive(func(user, instruction string, questions []string, echos []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range questions {
					answers[i] = password
				}
				return answers, nil
			}),
		)
	}

	if len(authMethods) == 0 {
		return nil, fmt.Errorf("no SSH authentication method provided (specify SSHKey or SSHPassword)")
	}

	user := strings.TrimSpace(cfg.SSHUser)
	if user == "" {
		user = "root"
	}

	callback, err := hostKeyCallback(cfg)
	if err != nil {
		return nil, fmt.Errorf("configure SSH host-key verification: %w", err)
	}

	return &ssh.ClientConfig{
		User:            user,
		Auth:            authMethods,
		HostKeyCallback: callback,
		Timeout:         sshDialTimeout,
	}, nil
}

func parsePrivateKeyWithOptionalPassphrase(keyBytes []byte, passphrase string) (ssh.Signer, error) {
	signer, err := ssh.ParsePrivateKey(keyBytes)
	if err == nil {
		return signer, nil
	}
	if passphrase != "" {
		if passSigner, passErr := ssh.ParsePrivateKeyWithPassphrase(keyBytes, []byte(passphrase)); passErr == nil {
			return passSigner, nil
		}
	}
	return nil, fmt.Errorf("parsing SSH private key: %w", err)
}

func prepareCommand(cmd string, cfg SSHConfig) (string, bool) {
	user := strings.TrimSpace(cfg.SSHUser)
	if user == "" || user == "root" || !strings.Contains(cmd, "sudo") {
		return cmd, false
	}

	if cfg.SSHPassword == "" {
		return strings.ReplaceAll(cmd, "sudo ", "sudo -n "), false
	}

	// Run the entire command under a single root shell via `sudo -S -p ''`
	// so stdin only needs the password once, even when `cmd` contains multiple `sudo` calls
	// or Ubuntu's default `tty_tickets` prevents `sudo -v` credential caching.
	escaped := strings.ReplaceAll(cmd, `'`, `'\''`)
	wrapped := fmt.Sprintf("sudo -S -p '' sh -c '%s'", escaped)
	return wrapped, true
}
