# drydocks

`github.com/goharbormaster/harbormaster/internal/drydocks`

Host side of drydock plugins: discovers `.hdp` binaries under `plugins/drydocks/<os>/<arch>/`, validates uploads by launching them and querying their schemas, loads connection/additional/per-node/settings schemas (cached by path/mtime/size), and speaks the `drydock` go-plugin RPC service for VM lifecycle operations with per-drydock `maxConcurrentVMOperations` throttling (default 1, clamped 1–32).

## Exported API

**Types:** `Drydock`

**Constants and variables:** `MaxConcurrentVMOperationsKey`

**Functions:** `PluginBinaryPath`, `LoadPlugin`, `LoadPluginSchema`, `LoadPluginConnSchema`, `LoadPluginAdditionalSchema`, `LoadPluginPerNodeSchema`, `LoadPluginSettingsSchema`, `NewDrydock`

**Methods:** `Close`, `GetConnectionSchema`, `GetAdditionalSchema`, `GetSettingsSchema`, `GetPerNodeSchema`, `Init`, `CreateVM`, `DeleteVM`, `GetVMIP`, `StartVM`, `StopVM`, `GetVMPowerState`, `CreateCluster`, `DeleteCluster`, `EnsureUniqueNodeIPs`

## Notes

- Handshake is `HARBORMASTER_PLUGIN` / `HARBORMASTER_v1`, protocol 1 — see `pkg/plugins` for the SDK contract.
- A binary that fails to handshake or answer schema queries is rejected at install time.
