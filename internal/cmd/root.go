package cmd

import (
	"fmt"
	"os"
)

// exitError carries a process exit code without a message (used by
// `plan` for its drift exit code 2).
type exitError struct{ code int }

func (e *exitError) Error() string { return "" }
func (e *exitError) ExitCode() int { return e.code }

func Execute(args []string) error {
	if len(args) < 1 {
		printUsage()
		return fmt.Errorf("missing command")
	}

	command, subArgs := args[0], args[1:]
	switch command {
	case "serve":
		return RunServe(subArgs)
	case "cluster":
		return RunCluster(subArgs)
	case "drydock":
		return RunDrydock(subArgs)
	case "barrelman", "barrelmen":
		return RunBarrelman(subArgs)
	case "status":
		return RunStatus(subArgs)
	case "credential":
		return RunCredential(subArgs)
	case "config":
		return RunConfig(subArgs)
	case "export":
		return RunExport(subArgs)
	case "plan":
		return RunPlan(subArgs)
	case "apply":
		return RunApply(subArgs)
	case "validate":
		return RunValidate(subArgs)
	case "completion":
		return RunCompletion(subArgs)
	case "version", "-v", "--version":
		fmt.Printf("HarborMaster version %s\n", Version)
		return nil
	case "help", "-h", "--help":
		printUsage()
		return nil
	default:
		printUsage()
		return fmt.Errorf("unknown command %q", command)
	}
}

func printUsage() {
	fmt.Fprintf(os.Stderr, `HarborMaster - Kubernetes Cluster Lifecycle & Application Manager

Usage:
  harbormaster <command> [arguments]

Commands:
  serve       Start the Web UI and REST API server
  cluster     Manage clusters (list, create, delete, kubeconfig)
  drydock     Manage drydock plugins (list, info, fields, install, delete)
  barrelman   Manage barrelman alert plugins (list, info, fields, install, delete, test)
  status      Show current background job status and logs
  credential  OIDC exec credential helper (get-token) for kubeconfigs
  config      Manage CLI connection contexts (set-context, use-context, get-contexts, view)
  export      Export live fleet state to harbor.yaml (redacted)
  plan        Diff harbor.yaml against live state (exit 2 on drift)
  apply       Reconcile harbor.yaml against the server (create/update; never deletes)
  validate    Validate a harbor.yaml fleet spec (no server needed)
  completion  Generate shell completion script (bash/zsh/fish/powershell)
  version     Print application version
  help        Show this help message

Environment Variables:
  HARBORMASTER_ADDR              HTTP listen address for 'serve' (default: %s)
  HARBORMASTER_STORE             Entity store DSN for 'serve' — all stores (settings, clusters, users, groups, domains, jobs, tokens, bare-metal hosts); file path, postgres://..., or mysql://... (default: %s)
  HARBORMASTER_DATA_DIR          Data directory for apps/, kubeconfigs/, plugins/ (default: .)
  HARBORMASTER_LOG_LEVEL         Log level for 'serve' (default: info)
  HARBORMASTER_DETACHED          Run 'serve' detached/background by default
  HARBORMASTER_SERVER            API server URL for CLI commands (default: %s)
  HARBORMASTER_TOKEN             Bearer token for API/CLI authentication
  HARBORMASTER_CONFIG            CLI connection config file path (default: harbormaster/config.yaml in the per-user config directory)
  HARBORMASTER_AUTH_USERNAME     Web UI login username (serve)
  HARBORMASTER_AUTH_PASSWORD     Web UI login password (serve)
  HARBORMASTER_OIDC_ISSUER_URL   External OIDC issuer, e.g. Keycloak realm URL
  HARBORMASTER_OIDC_CLIENT_ID    OIDC client ID
  HARBORMASTER_OIDC_CLIENT_SECRET  OIDC client secret (env only)
  HARBORMASTER_GROUP_MAPPINGS_JSON  JSON list mapping IdP groups to local groups, e.g. [{"external":"kc-admins","local":"admin"}]
  HARBORMASTER_DEFAULT_GROUP     Group for OIDC/LDAP users whose groups map to nothing (default: user)
  HARBORMASTER_TOKEN_GROUP       Group granted to the static bearer token (default: admin)
  HARBORMASTER_SSH_INSECURE_HOSTKEY  Skip SSH host-key verification (lab only)

Run 'harbormaster <command> -h' for command-specific flags.
`, DefaultWebAddr, DefaultStoreDSN, DefaultAPIURL)
}
