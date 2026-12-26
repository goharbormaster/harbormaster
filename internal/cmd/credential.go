package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/auth"
)

// RunCredential implements `harbormaster credential get-token` — the
// exec credential plugin HarborMaster-generated kubeconfigs point
// at. It prints exactly one ExecCredential JSON document to stdout
// (all diagnostics go to stderr) so client-go can authenticate to
// clusters trusting the configured OIDC issuer. Refresh tokens
// live in <data-dir>/credentials/oidc.json (0600); the client
// secret is read from HARBORMASTER_OIDC_CLIENT_SECRET at runtime
// and never persisted.
func RunCredential(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: harbormaster credential get-token [--data-dir DIR] --issuer URL [--subject SUB] [--client-id ID]")
	}
	switch args[0] {
	case "get-token":
		return runCredentialGetToken(args[1:])
	default:
		return fmt.Errorf("unknown credential subcommand %q (expected: get-token)", args[0])
	}
}

func runCredentialGetToken(args []string) error {
	fs := flag.NewFlagSet("credential get-token", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "", "HarborMaster data directory holding credentials/oidc.json (default: $HARBORMASTER_DATA_DIR or .)")
	issuer := fs.String("issuer", "", "OIDC issuer URL the cluster trusts (required)")
	subject := fs.String("subject", "", "HarborMaster identity subject the credential was stored under (default: latest for issuer)")
	clientID := fs.String("client-id", "", "OIDC client ID (default: latest for issuer)")
	server := fs.String("server", "", "HarborMaster server URL: resolve the credential from the server vault (works in HA; default: $HARBORMASTER_SERVER)")
	token := fs.String("token", "", "HarborMaster API token for --server (default: $HARBORMASTER_TOKEN)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *issuer == "" {
		return fmt.Errorf("--issuer is required")
	}
	dir := *dataDir
	if dir == "" {
		dir = os.Getenv("HARBORMASTER_DATA_DIR")
	}
	if dir == "" {
		dir = "."
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Online path first: the server vault is the source of truth and is
	// shared by every replica (HA). The local file stays the fallback for
	// single-node/offline use.
	serverURL := strings.TrimRight(strings.TrimSpace(*server), "/")
	if serverURL == "" {
		serverURL = strings.TrimRight(strings.TrimSpace(os.Getenv("HARBORMASTER_SERVER")), "/")
	}
	apiToken := strings.TrimSpace(*token)
	if apiToken == "" {
		apiToken = strings.TrimSpace(os.Getenv("HARBORMASTER_TOKEN"))
	}
	if serverURL != "" && apiToken != "" {
		tok, exp, err := requestExecToken(ctx, serverURL, apiToken, *issuer, *clientID)
		if err == nil {
			return printExecCredential(tok, exp)
		}
		fmt.Fprintf(os.Stderr, "harbormaster: server token request failed (%v); falling back to the local credential file\n", err)
	}

	store, err := auth.NewCredentialStore(dir)
	if err != nil {
		return err
	}
	tok, expiresAt, err := store.GetValidToken(ctx, *subject, *issuer, *clientID, os.Getenv("HARBORMASTER_OIDC_CLIENT_SECRET"))
	if err != nil {
		return err
	}
	return printExecCredential(tok, expiresAt)
}

// requestExecToken asks the HarborMaster server for a fresh exec token
// (the server resolves the vault credential and refreshes it if needed).
func requestExecToken(ctx context.Context, server, apiToken, issuer, clientID string) (string, time.Time, error) {
	payload, err := json.Marshal(map[string]string{"issuer": issuer, "clientId": clientID})
	if err != nil {
		return "", time.Time{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server+"/api/auth/exec-token", bytes.NewReader(payload))
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", time.Time{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", time.Time{}, fmt.Errorf("server returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		Status struct {
			Token      string `json:"token"`
			Expiration string `json:"expirationTimestamp"`
		} `json:"status"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", time.Time{}, fmt.Errorf("decode server response: %w", err)
	}
	if out.Status.Token == "" {
		return "", time.Time{}, fmt.Errorf("server returned no token")
	}
	exp, _ := time.Parse(time.RFC3339, out.Status.Expiration)
	return out.Status.Token, exp, nil
}

// printExecCredential writes the one ExecCredential JSON document
// client-go consumes.
func printExecCredential(token string, expiresAt time.Time) error {
	resp := map[string]any{
		"apiVersion": "client.authentication.k8s.io/v1beta1",
		"kind":       "ExecCredential",
		"status": map[string]any{
			"token":               token,
			"expirationTimestamp": expiresAt.UTC().Format(time.RFC3339),
		},
	}
	out, err := json.Marshal(resp)
	if err != nil {
		return fmt.Errorf("encode ExecCredential: %w", err)
	}
	fmt.Println(string(out))
	return nil
}
