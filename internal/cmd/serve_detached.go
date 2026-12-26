package cmd

import (
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/config"
)

// detachedChildEnv marks the re-exec'd child so it serves in the
// foreground instead of detaching again.
const detachedChildEnv = "HARBORMASTER_DETACHED_CHILD"

const (
	detachedLogName    = "harbormaster.log"
	detachedWaitLimit  = 15 * time.Second
	detachedPollPeriod = 200 * time.Millisecond
)

// envBoolFlag reads a boolean env var (default false on unset/invalid).
func envBoolFlag(name string) bool {
	v := os.Getenv(name)
	if v == "" {
		return false
	}
	b, err := strconv.ParseBool(v)
	return err == nil && b
}

// stripDetachedFlag removes every --detached/-detached token (including
// =value forms) from args, stopping at a "--" terminator.
func stripDetachedFlag(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			out = append(out, args[i:]...)
			break
		}
		if a == "--detached" || a == "-detached" ||
			strings.HasPrefix(a, "--detached=") || strings.HasPrefix(a, "-detached=") {
			continue
		}
		out = append(out, a)
	}
	return out
}

// flagValue extracts a string flag value (--name value or --name=value,
// single-dash forms too) without a full parse; used for the pre-flight
// addr/data-dir lookup in runDetached.
func flagValue(args []string, name string) (string, bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		for _, p := range []string{"--" + name + "=", "-" + name + "="} {
			if strings.HasPrefix(a, p) {
				return strings.TrimPrefix(a, p), true
			}
		}
		if (a == "--"+name || a == "-"+name) && i+1 < len(args) {
			return args[i+1], true
		}
	}
	return "", false
}

// addrToHealthURL maps a listen address to a loopback /healthz URL.
func addrToHealthURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://127.0.0.1:8080/healthz"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz"
}

// detachedAddr resolves the address the detached child actually serves
// on: RunServe moves the plain-HTTP default port to the TLS one when a
// certificate is configured, and the parent's health probe must follow
// it (flags/env only; TLS from persisted settings is unknowable here).
func detachedAddr(args []string, addr string) string {
	if _, ok := flagValue(args, "tls-cert"); ok || strings.TrimSpace(os.Getenv("HARBORMASTER_TLS_CERT_FILE")) != "" {
		return tlsAddr(addr, true)
	}
	return addr
}

// runDetached re-execs this binary (serve subcommand, --detached
// stripped) as a detached background process with stdout/stderr
// redirected to <data-dir>/harbormaster.log. The parent waits for
// /healthz (or early child exit) and returns; the child keeps
// serving after the parent exits.
func runDetached(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable for detached serve: %w", err)
	}

	cfg := config.FromEnv()
	if v, ok := flagValue(args, "data-dir"); ok {
		cfg.DataDir = v
	}
	if v, ok := flagValue(args, "addr"); ok {
		cfg.Addr = v
	}
	cfg.Normalize()

	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return fmt.Errorf("create data dir %s: %w", cfg.DataDir, err)
	}
	logPath := filepath.Join(cfg.DataDir, detachedLogName)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open detached log %s: %w", logPath, err)
	}

	childArgs := append([]string{"serve"}, stripDetachedFlag(args)...)
	child := exec.Command(exe, childArgs...)
	child.Stdout = logFile
	child.Stderr = logFile
	child.Stdin = nil
	child.Env = append(os.Environ(), detachedChildEnv+"=1", "HARBORMASTER_DETACHED=0")
	setDetachedProcess(child)
	if err := child.Start(); err != nil {
		_ = logFile.Close()
		return fmt.Errorf("start detached server: %w", err)
	}
	pid := child.Process.Pid
	_ = logFile.Close() // child's streams hold their own dup

	fmt.Printf("HarborMaster detached (pid %d)\nLogs: %s\nListening: %s\n", pid, logPath, cfg.Addr)

	done := make(chan error, 1)
	go func() { done <- child.Wait() }()

	healthURL := addrToHealthURL(detachedAddr(args, cfg.Addr))
	probeClient := &http.Client{Timeout: 2 * time.Second}
	if strings.HasPrefix(healthURL, "https://") {
		// The certificate may be self-signed or still the generated one;
		// this probe only checks that the local child answers /healthz.
		probeClient.Transport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}} //nolint:gosec // loopback liveness probe of our own child
	}
	deadline := time.Now().Add(detachedWaitLimit)
	for {
		select {
		case err := <-done:
			return fmt.Errorf("detached server exited (%v); see logs: %s", err, logPath)
		case <-time.After(detachedPollPeriod):
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("detached server (pid %d) did not become healthy within %s; see logs: %s", pid, detachedWaitLimit, logPath)
		}
		resp, err := probeClient.Get(healthURL)
		if err != nil {
			continue
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return nil
		}
	}
}
