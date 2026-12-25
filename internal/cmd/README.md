# cmd

`github.com/goharbormaster/harbormaster/internal/cmd`

All CLI commands: `serve` (including `--detached` re-exec, auth startup rules, and the DNS/ingress/ExternalDNS/Quartermaster metric flags: `--dns-addr`, `--dns-upstream`, `--dns-allow`, `--dns-tsig`, `--ingress-addr`, `--ingress-tls-cert`, `--ingress-tls-key`, `--external-dns-token`, `--quartermaster-key`, `--quartermaster-key-file`), `cluster`, `drydock`, `barrelman`, `status`, `credential get-token` (vault-based via `POST /api/auth/exec-token` when `--server`/`HARBORMASTER_SERVER` is set, offline file/vault fallback otherwise), kubectl-style `config` contexts, as-code `export`/`plan`/`validate`/`apply`, and shell `completion` generation. Resolves the API connection (flag > env > current config context > default; `HARBORMASTER_COOKIE` bypasses the context file for the web console child), streams deploy-job logs while waiting, and implements plugin installs (release download with SHA-256 verification, `--from-source` builds, and by-name resolution through the static plugin index).

## Exported API

**Constants and variables:** `Version`, `DefaultWebAddr`, `DefaultAPIURL`, `DefaultStoreDSN`, `ShutdownTimeout`

**Functions:** `RunExport`, `RunValidate`, `RunPlan`, `RunApply`, `RunBarrelman`, `RunConfig`, `RunCluster`, `RunCompletion`, `RunCredential`, `RunDrydock`, `Execute`, `RunServe`, `RunStatus`

**Methods:** `Write`, `String`, `Set`, `Error`, `ExitCode`

## Notes

- Per-command RBAC is enforced server-side; the CLI forwards the caller's credentials.
- The completion grammar here is mirrored by the web console's Tab completion.
