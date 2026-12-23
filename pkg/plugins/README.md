# plugins

`github.com/goharbormaster/harbormaster/pkg/plugins`

Public plugin SDK — the only supported API surface for drydock and barrelman plugins. Defines the go-plugin handshake (`HARBORMASTER_PLUGIN` / `HARBORMASTER_v1`, protocol 1), the `drydock` and `alerter` net/rpc services, schema types for connection/additional/per-node/settings fields (including repeatable `stringlist` and per-field `Hint`/`Hints`), `PluginConfig` namespaces (Conn/Additional/Settings), VM lifecycle argument types (`CreateVMArgs`, disks, networks, layout constants), and the binary extensions (`.hdp` drydocks, `.hbp` barrelmen). Plugin repositories are standalone Go modules that require this package by released version tag.

Package documentation:

```go
Package plugins is the public SDK contract for HarborMaster
plugins. It lives in pkg/ (not internal/) so third-party plugins
in separate Go modules can import it. Two plugin families share
this SDK:

- Drydocks (infrastructure provisioners): implement
PluginProvider, serve it via DrydockPlugin + Handshake
(see drydock.go, rpc.go) — schema.go declares their fields.
- Barrelmen (alerting plugins): implement Alerter, serve it via
AlerterPlugin + Handshake (see alerter.go).

Build a standalone binary from either contract and drop it under
<data-dir>/plugins/<family>/<os>/<arch>/<name>.hdp (drydocks) or
<name>.hbp (barrelmen).

Wire compatibility note: the net/rpc transport (see rpc.go and
alerter.go) encodes these structs by field name, so moving types
between files/packages does not break existing plugin binaries
compiled against the old location as long as the handshake
protocol version is unchanged.
```

## Exported API

**Types:** `Alert`, `Alerter`, `AlerterPlugin`, `AlerterRPCServer`, `AlerterRPCClient`, `InitArgs`, `VMArgs`, `CreateVMArgs`, `Disk`, `Network`, `DeleteVMArgs`, `PluginProvider`, `Plugin`, `PluginConfig`, `DrydockPlugin`, `RPCServer`, `RPCClient`, `PowerState`, `ConnFieldSchema`, `AdditionalFieldSchema`, `PerNodeFieldSchema`, `SettingsFieldSchema`

**Constants and variables:** `AlerterPluginName`, `AlerterPluginMap`, `DiskLayoutDefault`, `DiskLayoutCustom`, `DiskManagerLVM`, `DiskManagerParted`, `DrydockBinaryExt`, `BarrelmanBinaryExt`, `DrydockPluginName`, `Handshake`, `PluginMap`, `PowerStateOn`, `PowerStateOff`, `PowerStateUnknown`, `PerNodeTargetNetwork`, `PerNodeTargetDisk`, `FieldTypeText`, `FieldTypePassword`, `FieldTypeNumber`, `FieldTypeStringList`, `FieldTypeCredential`, `FieldTypeSelect`, `FieldTypeCheckbox`

**Methods:** `Server`, `Client`, `GetSchema`, `Init`, `Notify`, `EffectiveMounts`, `EffectiveLayout`, `EffectiveManager`, `MarshalJSON`, `UnmarshalJSON`, `CreateVM`, `DeleteVM`, `GetVMIP`, `GetConnectionSchema`, `GetAdditionalSchema`, `GetSettingsSchema`, `GetPerNodeSchema`, `StartVM`, `StopVM`, `GetVMPowerState`

## Credential fields

Declare secret inputs with `Type: FieldTypeCredential` (drydock
connection/additional/per-node/settings fields and barrelman channel
fields alike). The host UI renders a masked input with a Quartermaster
picker and stores `qm:<credential-id>`; the reference is resolved
server-side before `Init`/`Notify`, so the plugin always receives the
plaintext secret. Never log config values.

## Notes

- Compatibility policy: one protocol version; additive schema/RPC growth is safe, breaking changes bump the handshake name (see docs/drydocks.md §6).
