# quartermaster

`github.com/goharbormaster/harbormaster/internal/quartermaster`

The encrypted credential vault: stores secrets (SSH passwords/private keys, generic secrets, API tokens and system records) envelope-encrypted with AES-256-GCM, resolves `qm:<id>` references to plaintext only at use time, and tracks expiry/rotation metadata. See [docs/quartermaster.md](../../docs/quartermaster.md).

## Exported API

**Types:** `Service`

**Constants and variables:** `EnvKey`, `EnvKeyFile`, `ErrNoKey`

**Functions:** `New`, `Open`, `LoadKEK`, `LoadKEKFrom`, `IsReference`, `ReferenceID`

**Methods:** `Create`, `CreateSystem`, `List`, `GetByID`, `GetByName`, `EnsureSystemByName`, `UpsertSystemByName`, `SetMetadata`, `Rotate`, `Delete`, `Resolve`, `ValidateRef`, `ResolveRef`, `ResolveMap`

## Notes

- The master key (KEK) must be supplied by the operator via `--quartermaster-key` / `--quartermaster-key-file` or `HARBORMASTER_QUARTERMASTER_KEY` / `HARBORMASTER_QUARTERMASTER_KEY_FILE` (32 bytes, base64 or hex). HarborMaster never generates or stores it; `Open` returns `ErrNoKey` when none is configured.
- Each entry gets a per-entry data key wrapped by the KEK; secret values are never returned through any listing API (metadata only).
- System records (`webhook-signing-key`, `webhook-secret`, `oidc-refresh-token`) are managed by the server and cannot be created, rotated or deleted through the API.
- `ResolveRef` turns a `qm:<id>` string into its plaintext; `ResolveMap` resolves every reference in a config map. `IsReference`/`ReferenceID` let callers detect and rewrite references.
- `ValidateRef` enforces the expected entry kind(s) before a reference is attached to a form.
