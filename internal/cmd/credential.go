package cmd

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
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

	store, err := auth.NewCredentialStore(dir)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	token, expiresAt, err := store.GetValidToken(ctx, *subject, *issuer, *clientID, os.Getenv("HARBORMASTER_OIDC_CLIENT_SECRET"))
	if err != nil {
		return err
	}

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
