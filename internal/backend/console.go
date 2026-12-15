package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/auth"
	"github.com/goharbormaster/harbormaster/internal/config"
)

// UI console execution (POST /api/console/exec): runs the harbormaster
// CLI as a child process of this server with the caller's credentials
// forwarded (session cookie via HARBORMASTER_COOKIE, bearer token via
// HARBORMASTER_TOKEN), so per-command RBAC is enforced by the API
// exactly as if the operator ran the CLI themselves. Only API-backed
// subcommands are allowed; `serve` (would start a nested server),
// `credential` (would print exec-credential tokens), `config`
// (would read/write the server host's local CLI connection config)
// and the as-code file commands (`export`/`plan`/`apply`/`validate`,
// which read/write files on the operator's machine) are blocked.
// Output is combined stdout+stderr, tail-capped, with a hard timeout.

const (
	consoleExecTimeout = 2 * time.Minute
	consoleOutputLimit = 64 * 1024
)

var consoleAllowedSubcommands = map[string]bool{
	"cluster": true, "drydock": true, "barrelman": true, "status": true,
	"version": true, "help": true,
	"-h": true, "--help": true, "-v": true, "--version": true,
}

// consoleCommandPermissions maps a console subcommand phrase to the
// RBAC permission it requires (mirroring lib/perms.ts PERMS and the
// CLI docs). Checked against the caller's identity before spawning;
// the forwarded credentials enforce the same permissions again on
// every API call the child process makes.
var consoleCommandPermissions = map[string]auth.Permission{
	"cluster list":       auth.PermClustersRead,
	"cluster create":     auth.PermClustersDeploy,
	"cluster delete":     auth.PermClustersDelete,
	"cluster kubeconfig": auth.PermClustersKubeconfig,
	"drydock list":       auth.PermDrydocksRead,
	"drydock info":       auth.PermDrydocksRead,
	"drydock fields":     auth.PermDrydocksRead,
	"drydock install":    auth.PermDrydocksManage,
	"drydock delete":     auth.PermDrydocksManage,
	"drydock remove":     auth.PermDrydocksManage,
	"barrelman list":     auth.PermBarrelmenRead,
	"barrelman info":     auth.PermBarrelmenRead,
	"barrelman fields":   auth.PermBarrelmenRead,
	"barrelman install":  auth.PermBarrelmenManage,
	"barrelman delete":   auth.PermBarrelmenManage,
	"barrelman remove":   auth.PermBarrelmenManage,
	"barrelman test":     auth.PermBarrelmenWrite,
	"status":             auth.PermClustersRead,
}

// consoleRequiredPermission resolves the permission for a parsed
// console command (args after the binary name). Unknown sub-subcommands
// get no pre-check — the CLI child prints its own usage error.
func consoleRequiredPermission(args []string) (auth.Permission, string, bool) {
	var words []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			words = append(words, a)
		}
	}
	if len(words) == 0 {
		return "", "", false
	}
	phrase := words[0]
	if len(words) > 1 {
		phrase += " " + words[1]
	}
	if perm, ok := consoleCommandPermissions[phrase]; ok {
		return perm, phrase, true
	}
	if perm, ok := consoleCommandPermissions[words[0]]; ok {
		return perm, words[0], true
	}
	return "", "", false
}

// splitConsoleCommand tokenizes a console command line with shell-like
// single/double quoting and backslash escapes (no shell expansion —
// the result is passed straight to exec.Command).
func splitConsoleCommand(input string) ([]string, error) {
	var args []string
	var cur strings.Builder
	hasArg := false
	quote := rune(0)
	runes := []rune(input)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if quote == '\'' {
			if r == '\'' {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			continue
		}
		if quote == '"' {
			if r == '"' {
				quote = 0
				continue
			}
			if r == '\\' && i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\') {
				i++
				cur.WriteRune(runes[i])
				continue
			}
			cur.WriteRune(r)
			continue
		}
		switch {
		case r == '\'' || r == '"':
			quote = r
			hasArg = true
		case r == '\\':
			if i+1 < len(runes) {
				i++
				cur.WriteRune(runes[i])
				hasArg = true
			}
		case r == ' ' || r == '\t' || r == '\n':
			if hasArg || cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
				hasArg = false
			}
		default:
			cur.WriteRune(r)
			hasArg = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote in command")
	}
	if hasArg || cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args, nil
}

// consoleChildEnv builds the child process environment from an
// allowlist. The server process environment must NEVER be inherited:
// it may contain HARBORMASTER_TOKEN (the static admin bearer), auth
// passwords and OIDC/LDAP secrets, and the CLI defaults --token from
// HARBORMASTER_TOKEN — combined with a caller-supplied --server flag
// that leaked the admin token to an attacker-chosen host. Only the
// caller's own forwarded credentials are set.
func consoleChildEnv(r *http.Request, cfg config.Config) []string {
	env := []string{}
	for _, k := range []string{"PATH", "PATHEXT", "HOME", "USERPROFILE", "SystemRoot", "TEMP", "TMP", "LANG", "LC_ALL"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	env = append(env,
		"HARBORMASTER_SERVER=http://"+r.Host,
		"HARBORMASTER_DATA_DIR="+cfg.DataDir,
	)
	if c := r.Header.Get("Cookie"); c != "" {
		env = append(env, "HARBORMASTER_COOKIE="+c)
	}
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
		env = append(env, "HARBORMASTER_TOKEN="+strings.TrimSpace(strings.TrimPrefix(a, "Bearer ")))
	}
	return env
}

// consoleBlockedFlags are CLI flags a console caller may not set:
// --server would point the child (and its forwarded credentials) at
// an attacker host; --token would substitute credentials.
var consoleBlockedFlags = map[string]bool{
	"-server": true, "--server": true,
	"-token": true, "--token": true,
}

// tailBuffer keeps only the last limit bytes written (head discarded),
// so a chatty child cannot grow memory without bound during the run.
type tailBuffer struct {
	buf     []byte
	limit   int
	dropped int64
}

func (w *tailBuffer) Write(p []byte) (int, error) {
	orig := len(p)
	if len(p) > w.limit {
		w.dropped += int64(len(p) - w.limit)
		p = p[len(p)-w.limit:]
		w.buf = append(w.buf[:0], p...)
		return orig, nil
	}
	w.buf = append(w.buf, p...)
	if excess := len(w.buf) - w.limit; excess > 0 {
		w.dropped += int64(excess)
		w.buf = append(w.buf[:0], w.buf[excess:]...)
	}
	return len(p), nil
}

func (s *Server) handleConsoleExec(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Command string `json:"command"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 8192))
	if err := dec.Decode(&req); err != nil {
		writeAuthError(w, http.StatusBadRequest, "invalid JSON payload: "+err.Error())
		return
	}
	argv, err := splitConsoleCommand(req.Command)
	if err != nil {
		writeAuthError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(argv) == 0 {
		writeAuthError(w, http.StatusBadRequest, "empty command")
		return
	}
	if argv[0] == "h10r" {
		argv[0] = "harbormaster"
	}
	if argv[0] != "harbormaster" {
		writeAuthError(w, http.StatusBadRequest, `console runs harbormaster commands only — try "harbormaster help"`)
		return
	}
	args := argv[1:]
	for _, a := range args {
		name := a
		if i := strings.Index(name, "="); i >= 0 {
			name = name[:i]
		}
		if consoleBlockedFlags[name] {
			writeAuthError(w, http.StatusBadRequest, fmt.Sprintf("the %s flag is not available in the UI console", name))
			return
		}
	}
	sub := ""
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			if consoleAllowedSubcommands[a] {
				sub = a
			}
			continue
		}
		sub = a
		break
	}
	if sub == "serve" || sub == "credential" || sub == "config" {
		writeAuthError(w, http.StatusBadRequest, fmt.Sprintf("the %q subcommand is not available in the UI console", sub))
		return
	}
	if sub != "" && !consoleAllowedSubcommands[sub] {
		writeAuthError(w, http.StatusBadRequest, fmt.Sprintf("unknown subcommand %q (allowed: cluster, drydock, status, version, help)", sub))
		return
	}
	if perm, phrase, ok := consoleRequiredPermission(args); ok {
		if id, has := IdentityFromContext(r.Context()); has && !id.HasPermission(perm) {
			writeAuthError(w, http.StatusForbidden, fmt.Sprintf("forbidden: %q requires permission %q", phrase, string(perm)))
			return
		}
	}

	exe, err := os.Executable()
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "resolve server executable: "+err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), consoleExecTimeout)
	defer cancel()
	child := exec.CommandContext(ctx, exe, args...)
	child.Env = consoleChildEnv(r, s.configSnapshot())
	buf := &tailBuffer{limit: 1 << 20}
	child.Stdout = buf
	child.Stderr = buf

	start := time.Now()
	runErr := child.Run()
	duration := time.Since(start)

	exitCode := 0
	if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			exitCode = ee.ExitCode()
		} else if ctx.Err() != nil {
			exitCode = -1
			fmt.Fprintf(buf, "\n(command timed out after %s and was killed)\n", consoleExecTimeout)
		} else {
			writeAuthError(w, http.StatusInternalServerError, "run command: "+runErr.Error())
			return
		}
	}

	output := string(buf.buf)
	if buf.dropped > 0 {
		output = fmt.Sprintf("… (first %d bytes of output discarded)\n", buf.dropped) + output
	}
	if len(output) > consoleOutputLimit {
		output = output[len(output)-consoleOutputLimit:] + "\n… (output truncated)\n"
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"output":     output,
		"exitCode":   exitCode,
		"durationMs": duration.Milliseconds(),
	})
}
