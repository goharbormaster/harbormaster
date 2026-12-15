# cmd

`github.com/goharbormaster/harbormaster/internal/cmd`

All CLI commands: `serve` (including `--detached` re-exec and auth startup rules), `cluster`, `drydock`, `barrelman`, `status`, `credential get-token`, kubectl-style `config` contexts, as-code `export`/`plan`/`validate`/`apply`, and shell `completion` generation. Resolves the API connection (flag > env > current config context > default; `HARBORMASTER_COOKIE` bypasses the context file for the web console child), streams deploy-job logs while waiting, and implements plugin installs (release download with SHA-256 verification, `--from-source` builds, and by-name resolution through the static plugin index).

## Exported API

**Constants and variables:** `Version`, `DefaultWebAddr`, `DefaultAPIURL`, `DefaultStoreDSN`, `ShutdownTimeout`

**Functions:** `RunExport`, `RunValidate`, `RunPlan`, `RunApply`, `RunBarrelman`, `RunConfig`, `RunCluster`, `RunCompletion`, `RunCredential`, `RunDrydock`, `Execute`, `RunServe`, `RunStatus`

**Methods:** `Write`, `String`, `Set`, `Error`, `ExitCode`

## Notes

- Per-command RBAC is enforced server-side; the CLI forwards the caller's credentials.
- The completion grammar here is mirrored by the web console's Tab completion.
