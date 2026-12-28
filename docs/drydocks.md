# Custom Drydock Plugin Development Guide

HarborMaster uses [HashiCorp `go-plugin`](https://github.com/hashicorp/go-plugin) (net/rpc) to run infrastructure providers (hypervisors, cloud APIs, bare-metal controllers) as standalone RPC binaries. The core knows only the `PluginProvider` contract below; the bundled VMware Workstation plugin is a reference example for local development, not a privileged backend.

> **Repository layout:** every drydock plugin lives in its **own repository** (the VMware Workstation plugin's is [`goharbormaster/drydock-vmware-workstation`](https://github.com/goharbormaster/drydock-vmware-workstation)); this repository does not track drydock sources. For local builds, clone a drydock into `src/plugins/drydocks/<name>/` — that path is gitignored. Each drydock is a standalone Go module built against the public `pkg/plugins` SDK (plus `go-plugin` to serve) with a `replace` back to the harbormaster checkout (`../../../..`) so `cmd/tools/buildplugins` uses the local SDK — from a standalone clone, point that `replace` at a harbormaster checkout (or a tagged version) first. Each drydock carries its own `.github/workflows` + issue templates for its own repository.

---

## 1. Plugin Discovery & Directory Layout

The host scans `<data-dir>/plugins/drydocks/<GOOS>/<GOARCH>/` (`config.Normalize` sets the base; `PluginBinaryPath` in `internal/drydocks/loader.go` resolves `<baseDir>/<GOOS>/<GOARCH>/<name>.hdp`, falling back to `plugins/drydocks` when the base is empty) for `*.hdp` files matching the server's OS/architecture:

```text
plugins/
└── drydocks/
    └── <os>/
        └── <arch>/
            └── <platform-name>.hdp
```

- Linux (`amd64`): `plugins/drydocks/linux/amd64/proxmox.hdp`
- Windows (`amd64`): `plugins/drydocks/windows/amd64/proxmox.hdp`
- macOS (`arm64`): `plugins/drydocks/darwin/arm64/proxmox.hdp`

The `.hdp` extension (HarborMaster Drydock Plugin) is a naming convention only: the file is a standard standalone Go executable (`package main`, no `-buildmode=plugin`). The filename stem becomes the plugin name (`proxmox`). A sibling `<plugin-name>.md` is shown as the plugin description in the Drydocks view.

**Handshake.** Both sides must agree on `plugins.Handshake` from `pkg/plugins`: `ProtocolVersion: 1`, magic cookie key `HARBORMASTER_PLUGIN`, value `HARBORMASTER_v1`. The service name is `plugins.DrydockPluginName` (`"drydock"`); the host allows only `ProtocolNetRPC`.

**Schema loading & caching.** `LoadPluginSchema` (`internal/drydocks/loader.go`) launches the plugin **once** (without calling `Init`) and queries all four schemas. Results are cached keyed on the binary's path + mtime (UnixNano) + size; replacing the binary invalidates the entry. Connection/additional schema errors fail the whole query. Per-node and settings schema errors degrade to empty (see degradation notes below).

**Legacy config migration.** `LoadPlugin` moves any keys declared by `GetAdditionalSchema` from `PluginConfig.Conn` to `PluginConfig.Additional` (without overwriting existing `Additional` values) before calling `Init`, so stored records written in the old flat format keep working. `PluginConfig.UnmarshalJSON` likewise still accepts the legacy flat form, treating every key as a connection key.

---

## 2. The `PluginProvider` Interface (`pkg/plugins`)

Implement `plugins.PluginProvider` and serve it with `plugins.Handshake` + `plugins.DrydockPlugin`:

```go
type PluginProvider interface {
    // Schema for connection fields rendered in the Web UI deploy form.
    GetConnectionSchema() ([]ConnFieldSchema, error)
    // Schema for per-deployment additional fields.
    GetAdditionalSchema() ([]AdditionalFieldSchema, error)
    // Schema for operator-editable plugin settings (Settings -> Drydocks).
    GetSettingsSchema() ([]SettingsFieldSchema, error)
    // Schema for per-disk / per-network / per-GPU fields
    // (Target "disk"/"network"/"gpu").
    GetPerNodeSchema() ([]PerNodeFieldSchema, error)
    // Init validates and stores connection credentials for this instance.
    Init(config PluginConfig) error
    // CreateVM clones/creates a VM, configures CPU/RAM/disks/network, and powers it on.
    CreateVM(args CreateVMArgs) error
    // DeleteVM powers off and permanently removes the VM and its disk files.
    DeleteVM(args DeleteVMArgs) error
    // GetVMIP blocks until the VM obtains a valid non-loopback IPv4 address.
    GetVMIP(args VMArgs) (string, error)
    // StartVM powers on an existing stopped VM.
    StartVM(args VMArgs) error
    // StopVM shuts down or powers off a running VM.
    StopVM(args VMArgs) error
    // GetVMPowerState returns the current power state (PowerStateOn, PowerStateOff, PowerStateUnknown).
    GetVMPowerState(args VMArgs) (PowerState, error)
}
```

### Key Model Types

```go
// Conn, Additional and Settings are distinct namespaces: plugins read
// connection credentials from Conn, per-deployment knobs from
// Additional, and server-wide operator settings from Settings.
type PluginConfig struct {
    Conn       map[string]string `json:"conn,omitempty"`
    Additional map[string]string `json:"additional,omitempty"`
    Settings   map[string]string `json:"settings,omitempty"`
}

type VMArgs struct {
    ClusterName string
    Name        string
}

type CreateVMArgs struct {
    VMArgs
    CPU      int
    RAM      int // Memory in MB
    Disks    []Disk
    Networks []Network
    Template string // Base VM template name or ID
    Force    bool   // If true, destroy any existing VM with the same name before creating
    GPU      *GPUConfig // nil = no GPU; Count is per node
}

type GPUConfig struct {
    Count  int               // GPUs per node (a node may have several)
    Vendor string            // "nvidia", "amd", "intel", "other"
    Type   string            // free-form model name for display
    Taint  *bool             // nil/true: NoSchedule taint harbormaster.io/gpu
    Device map[string]string // values of the drydock's Target "gpu" per-node fields
}

// Per-object values from per-node schema fields arrive in DiskConfig /
// NetworkConfig by key.
type Disk struct {
    SizeGB     int
    DiskConfig map[string]string
    Layout      string   // ""/"default": grow root fs; "custom": dedicated mounts
    DiskManager string   // custom layout only: "lvm" (default) or "parted"
    MountPoints []string // custom layout only: absolute mount paths, space split evenly
}

type Network struct {
    IP            string // desired IP for this interface
    NetworkConfig map[string]string
}

type DeleteVMArgs struct {
    VMArgs
}

type ConnFieldSchema struct {
    Key         string // Map key passed into PluginConfig.Conn[Key]
    Label       string // Human-readable field label in the UI
    Labels      map[string]string // Optional localized labels by language code; falls back to Label
    Type        string // "text", "password", "number", "stringlist" or "credential" (conn fields are never rendered as select)
    Placeholder string // Optional input placeholder
    Default     string // Optional default value
    Hint        string // Optional how-to-fill help shown in the UI's press-to-show field hint
    Hints       map[string]string // Optional localized hints (falls back to Hint)
    Required    bool   // Marks the field as required in the UI
}

// AdditionalFieldSchema embeds ConnFieldSchema and adds dropdown Options.
// Target is only used by per-node schema entries (see below).
type AdditionalFieldSchema struct {
    ConnFieldSchema
    Options []string
    Target  string // PerNodeTargetNetwork ("network") or PerNodeTargetDisk ("disk")
}

// PerNodeFieldSchema is an AdditionalFieldSchema with a mandatory Target.
type PerNodeFieldSchema = AdditionalFieldSchema

// SettingsFieldSchema declares one operator-editable plugin setting.
type SettingsFieldSchema struct {
    Key         string   // Map key passed into PluginConfig.Settings[Key]
    Label       string   // Human-readable field label in the UI
    Type        string   // "text", "password", "number", "select", "checkbox", "stringlist" or "credential"
    Placeholder string   // Optional input placeholder
    Default     string   // Optional default value (also the fallback when unset)
    Required    bool     // Marks the field as required in the UI
    Options     []string // Dropdown choices for Type "select"
    Description string   // Optional help text shown under the field
    Labels      map[string]string // Optional localized labels (see ConnFieldSchema)
    Descriptions map[string]string // Optional localized descriptions (falls back to Description)
    Hint        string // Optional how-to-fill help (see ConnFieldSchema)
    Hints       map[string]string // Optional localized hints (falls back to Hint)
}
```

### Plugin settings (operator-editable, server-wide)

`GetSettingsSchema()` is a required part of the contract. Declare server-wide values there — timeouts, poll intervals, default paths — instead of hard-coding constants. The host renders the schema in **Settings → Drydocks** (each drydock's settings card starts collapsed — click its header to show/hide the fields), persists values under `plugins.<plugin-name>` in `settings.json`, and delivers them on every `Init` as `PluginConfig.Settings` (injected by the host's `newDrydock`; settings never come from the deploy form or the stored cluster record). Values of `credential` type (or any value written as `qm:<id>`) are resolved from Quartermaster to plaintext for the `Init` call only; the stored config keeps the reference. The host does not fill in defaults: treat unset/invalid values by falling back to your `Default` (or an internal constant) in `Init`. The VMware Workstation plugin is the worked example: `operationTimeoutSeconds`, `ipLookupTimeoutSeconds`, and `ipPollIntervalSeconds` are parsed in `Init` with constant fallbacks.

Labels/descriptions are localizable: `Labels` (and `Descriptions` for settings) map language codes to text; the UI falls back to `Label`/`Description`.

**Field hints:** set `Hint` (with localized `Hints`) on every field — connection, additional, per-node, and settings. The host UI shows it in the press-to-show info panel next to the field label (together with synthesized required/default/placeholder/options lines), so operators always have in-context guidance on how to fill the field. Every bundled drydock (and barrelman) field carries one; keep hints short, concrete, and format-focused (units, examples, where the value comes from).

**`credential` fields** render as a Quartermaster picker (a dropdown of vault entries filtered by kind, with a plain `qm:<id>` reference as the stored value). The host resolves the reference to plaintext only for the `Init` call — the stored config (settings, connection, additional and per-node values) keeps the reference and the resolved secret is never persisted or logged. Use it for API tokens, passwords and any secret a plugin needs; the plugin receives the plaintext value in its config like any other field. Plugins built against an older SDK treat it as a plain string.

**`stringlist` fields** render as repeatable text rows with Add/Remove buttons (no comma typing needed — pasting a comma-separated value and clicking Add splits it into separate rows). The stored value is the entries joined with `,`, so plugins parse it with a simple comma split. Use it for placement lists that nodes round-robin across — e.g. vSphere `datacenters`/`networks`, Proxmox `nodes`, Hetzner `locations`, OpenStack `networks`/`availabilityZones`. Distribution is by node number parsed from the generated node name (`worker-01` → first entry, `worker-02` → second, wrapping), which is deterministic across independent per-VM `CreateVM` calls.

Settings whose key contains `password`, `secret`, or `token` are redacted (`********`) in API responses and are write-only on save (submitting the sentinel or an empty value keeps the stored one), mirroring the OIDC/LDAP secrets.

Binaries built against an older SDK without the `GetSettingsSchema` RPC method degrade to no settings: the RPC client maps the "can't find" error to an empty schema. Rebuild against the current SDK to expose settings.

The host bounds how many VM operations run in parallel per drydock instance via the `maxConcurrentVMOperations` additional-config value resolved at `Init` time (missing or invalid → `1`, clamped to `1`–`32`). Plugins do not implement this — it is enforced host-side around the plugin calls, so a plugin only needs its operations to be safe when invoked concurrently up to that limit.

### Per-node schema (per-disk / per-network fields)

`GetPerNodeSchema()` declares fields rendered **per disk** and **per network interface** instead of once per deployment — for values that legitimately differ between a node's disks/interfaces (disk controller type, NIC type/vmnet, …):

```go
var PerNodeSchema = []plugins.PerNodeFieldSchema{
    {
        ConnFieldSchema: plugins.ConnFieldSchema{
            Key: "controllerType", Label: "Disks Controller Type",
            Type: "select", Default: "lsilogic", Required: true,
        },
        Options: []string{"lsilogic", "buslogic", "pvscsi"},
        Target:  plugins.PerNodeTargetDisk,
    },
    {
        ConnFieldSchema: plugins.ConnFieldSchema{
            Key: "type", Label: "Network type", Type: "select", Default: "nat",
        },
        Options: []string{"bridged", "nat", "hostonly", "custom"},
        Target:  plugins.PerNodeTargetNetwork,
    },
}
```

- `Target` must be `PerNodeTargetDisk` (`"disk"`) or `PerNodeTargetNetwork` (`"network"`); the host UI renders only entries with one of those targets (disk fields inside each disk card, network fields inside each network-interface card, in the pool form and the Add Node modal; networks are added with an *Add network interface* button). Every network interface carries a desired `IP` plus its params in `Network.NetworkConfig` (mirroring `Disk{SizeGB, DiskConfig}`).
- Values arrive per object by key: `Disk.DiskConfig[key]` / `Network.NetworkConfig[key]` in `CreateVMArgs`. Unset optional fields may be absent — fall back to your `Default` in the plugins.
- Migration: per-object knobs that used to live in the deployment-wide `AdditionalSchema` (e.g. VMware's former `disksControllerType`) belong here now. Keep reading the legacy additional key as a fallback if stored cluster records may still carry it (the VMware plugin does exactly this).
- Older binaries without the RPC method degrade to an empty per-node schema, same as settings.

> **Cancellation contract:** the RPC interface carries no `context.Context`. Cancelling a job on the host kills the plugin process (the host registers a closer per job). Bound outbound calls with `context.WithTimeout` inside the plugin so hung hypervisor operations fail cleanly instead of blocking until killed.

---

## 3. Minimal Plugin Skeleton

Create a directory for your platform with a `main.go` — or start from the sibling `drydock-template` repository, which carries this skeleton with example schemas, an in-memory implementation, tests, and CI. If it is a separate Go module (recommended, like the bundled VMware Workstation plugin), it needs its own `go.mod` requiring `github.com/goharbormaster/harbormaster` (for `pkg/plugins`) and `github.com/hashicorp/go-plugin`.

```go
package main

import (
    "fmt"
    "log/slog"
    "os"
    "strings"

    "github.com/goharbormaster/harbormaster/pkg/plugins"
    goplugin "github.com/hashicorp/go-plugin"
)

type MyPlatformDrydock struct {
    endpoint string
    token    string
}

func main() {
    // go-plugin's host logger expects hclog-shaped JSON on stderr
    // (@message/@level, lowercase level). Lines carrying a
    // "cluster" attribute are also mirrored by the host into that
    // cluster's Web UI job log.
    slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{
        Level: slog.LevelDebug,
        ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
            switch a.Key {
            case slog.MessageKey:
                a.Key = "@message"
            case slog.LevelKey:
                a.Key = "@level"
                a.Value = slog.StringValue(strings.ToLower(a.Value.String()))
            }
            return a
        },
    })))

    goplugin.Serve(&goplugin.ServeConfig{
        HandshakeConfig: plugins.Handshake,
        Plugins: map[string]goplugin.Plugin{
            plugins.DrydockPluginName: &plugins.DrydockPlugin{
                Impl: &MyPlatformDrydock{},
            },
        },
    })
}

func (d *MyPlatformDrydock) GetConnectionSchema() ([]plugins.ConnFieldSchema, error) {
    return []plugins.ConnFieldSchema{
        {
            Key:         "endpoint",
            Label:       "API Endpoint URL",
            Type:        "text",
            Placeholder: "https://hypervisor.local:8006",
            Required:    true,
        },
        {
            Key:      "token",
            Label:    "API Token",
            Type:     "password",
            Required: true,
        },
    }, nil
}

func (d *MyPlatformDrydock) GetAdditionalSchema() ([]plugins.AdditionalFieldSchema, error) {
    // Deployment-wide fields only; per-disk/per-network fields
    // belong in GetPerNodeSchema below.
    return nil, nil
}

func (d *MyPlatformDrydock) GetSettingsSchema() ([]plugins.SettingsFieldSchema, error) {
    // Operator-editable server-wide settings (Settings -> Drydocks);
    // return nil when the plugin has none.
    return []plugins.SettingsFieldSchema{
        {
            Key:         "requestTimeoutSeconds",
            Label:       "Request timeout (seconds)",
            Type:        "number",
            Default:     "60",
            Description: "Per-request hypervisor API timeout.",
        },
    }, nil
}

func (d *MyPlatformDrydock) GetPerNodeSchema() ([]plugins.PerNodeFieldSchema, error) {
    return []plugins.PerNodeFieldSchema{
        {
            ConnFieldSchema: plugins.ConnFieldSchema{
                Key:      "controllerType",
                Label:    "Disk Controller Type",
                Type:     "select",
                Default:  "lsilogic",
                Required: true,
            },
            Options: []string{"lsilogic", "buslogic", "pvscsi"},
            Target:  plugins.PerNodeTargetDisk,
        },
    }, nil
}

func (d *MyPlatformDrydock) Init(config plugins.PluginConfig) error {
    d.endpoint = config.Conn["endpoint"]
    d.token = config.Conn["token"]
    if d.endpoint == "" || d.token == "" {
        return fmt.Errorf("endpoint and token are required")
    }
    return nil
}

func (d *MyPlatformDrydock) CreateVM(cfg plugins.CreateVMArgs) error {
    slog.Info("creating VM", "cluster", cfg.ClusterName, "name", cfg.Name, "cpu", cfg.CPU, "ram", cfg.RAM)
    // 1. If cfg.Force == true and VM exists, delete it first.
    // 2. If cfg.Force == false and VM exists, ensure it is powered on and return nil.
    // 3. Clone cfg.Template -> cfg.Name, set CPU/RAM/disks/network
    //    (per-object params in cfg.Disks[i].DiskConfig /
    //    cfg.Networks[i].NetworkConfig), ensure unique MAC/UUID, power on.
    return nil
}

func (d *MyPlatformDrydock) DeleteVM(cfg plugins.DeleteVMArgs) error {
    slog.Info("deleting VM", "cluster", cfg.ClusterName, "name", cfg.Name)
    // Power off, unregister, and remove VM files from disk. Return nil if already absent.
    return nil
}

func (d *MyPlatformDrydock) GetVMIP(args plugins.VMArgs) (string, error) {
    // Poll guest agent / DHCP leases until a valid non-loopback IPv4 is assigned.
    return "192.168.1.50", nil
}

func (d *MyPlatformDrydock) StartVM(args plugins.VMArgs) error {
    return nil
}

func (d *MyPlatformDrydock) StopVM(args plugins.VMArgs) error {
    return nil
}

func (d *MyPlatformDrydock) GetVMPowerState(args plugins.VMArgs) (plugins.PowerState, error) {
    return plugins.PowerStateOn, nil
}
```

---

## 4. Building & Installing Your Plugin

### Build from the harbormaster tree

`cmd/tools/buildplugins` (also behind `scripts/build_plugins.sh` / `scripts/build_plugins.ps1`) builds every plugin under `src/plugins/<category>/<name>/` — from inside each plugin directory, so separate-module plugins (own `go.mod`, cloned into `src/plugins/drydocks/<name>/` locally — gitignored here) build correctly — for all default platforms (linux/amd64, linux/arm64, windows/amd64, darwin/amd64, darwin/arm64) into `plugins/<category>/<os>/<arch>/<name>.hdp` (drydocks) or `<name>.hbp` (barrelmen), copying each plugin's `README.md` to `<name>.md` next to the binary:

```bash
go run ./cmd/tools/buildplugins                      # all 5 platforms
go run ./cmd/tools/buildplugins -platforms linux/amd64,windows/amd64
```

To compile a single binary manually, build from inside the plugin directory (it is its own module):

```bash
cd src/plugins/drydocks/my-platform
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
  -o ../../../../plugins/drydocks/linux/amd64/my-platform.hdp .
```

Every plugin repository (reference drydocks/barrelmen and the
templates) also carries a `release` workflow: pushing a `v*` tag (or
manual dispatch with a tag) cross-builds binaries for the five
default platforms against a side-by-side SDK checkout and publishes
a GitHub Release with `checksums.txt` — assets named
`<repo>-<os>-<arch>.hdp` (drydocks) / `.hbp` (barrelmen), exactly
what `harbormaster drydock|barrelman install` selects.

### Install via the Web UI (upload)

**Drydocks → Install Drydock** uploads a binary through `POST /api/drydocks` (`drydocks:manage` permission): multipart `binary` file (required, ≤100 MB), optional `name` (defaults to the file stem) and optional `readme` (stored as `<name>.md`). The server stages the upload as a temp file, launches it and queries its schemas for validation, then renames it to `<name>.hdp` (0755). A binary that fails to handshake or answer schema queries is rejected (400) and the temp file removed. The upload endpoint itself never downloads or builds plugin code.

The Drydocks table's **(N fields)** caption (binary-size cell, counting all four schema groups) opens a modal listing every declared field — connection, additional, per-node (disk/network targets), and settings — with key, label, type, required/target badges, default, placeholder, and select options. The in-app UI console can also run `harbormaster drydock install ...` with `drydocks:manage`; that executes the CLI on the server host, unlike this upload endpoint.

### Install via the CLI (release download or build from source)

`harbormaster drydock install` runs entirely on the operator's machine and uploads the resulting binary through the same authenticated API (`drydock list|info|delete` also exist):

```bash
harbormaster drydock install vmware-workstation            # by name, via the plugin index
harbormaster drydock install <author>/<repo>[@<version>]   # or a GitHub repo URL
harbormaster drydock install <author>/<repo> -version v1.2.3
harbormaster drydock install <author>/<repo> --from-source
```

- **By name (index):** a bare plugin name resolves through the
  static index at `https://goharbormaster.github.io/index/plugins.json`
  (override with `HARBORMASTER_PLUGIN_INDEX_URL`), using the index's
  pinned `latest` version when set, otherwise the repo's latest
  release. Unknown names list the available plugins from the index.
  The index is Ed25519-signed (`plugins.json.sig`) and refused when
  the signature does not verify against the public key compiled into
  the CLI; a mirror that re-signs the index sets
  `HARBORMASTER_PLUGIN_INDEX_PUBKEY` (hex) to its own public key.

- **Release mode (default):** fetches the latest release (or `-version` tag) of the GitHub repo, selects the asset for the local platform (`<repo>-<goos>-<goarch>` with optional `.hdp`/`.exe`/`.tar.gz`/`.tgz`, or `<repo>.tar.gz`/`.tgz`), and **requires** a `checksums.txt`/`sha256sums.txt` release asset whose SHA-256 entry matches the downloaded asset — installs without a verifiable checksum are refused unless `--allow-unverified` is passed. Tarball assets are unpacked for the binary (entry named `<repo>`, `<repo>.hdp`, or `<repo>.exe` preferred) and an optional `README.md`.
- **`--from-source`:** clones the repo shallowly (`git clone --depth 1`, `--branch <version>` or HEAD), finds the plugin entrypoint (shallowest Go module containing `package main`, at most 3 levels deep), and builds it with the local Go toolchain (`CGO_ENABLED=0`, `GOOS`/`GOARCH` = local platform). The module's (or repo root's) `README.md` is uploaded alongside.

Either way the server-side install is the same upload-and-validate flow as the UI.

---

## 5. Best Practices & Implementation Checklist

- **Idempotency:** with `Force: false` and the VM already present, ensure it is powered on and return `nil` so retries resume. `DeleteVM` on a missing VM returns `nil`.
- **Unique guest identity:** when cloning from a template, regenerate MAC and BIOS/machine UUIDs so DHCP does not hand out duplicates. In `GetVMIP`, validate a non-loopback IPv4 (`net.ParseIP(ip).To4() != nil`) and avoid IPs already held by another VM in the cluster. The host adds a safety net: `EnsureUniqueNodeIPs` (`internal/drydocks`) resets machine-id and renews the DHCP lease over SSH when duplicates slip through.
- **Exact VM matching:** resolve VMs by exact name (directory/file stem) and cluster folder, never by substring — callers power off/delete the result (see `vmPathMatchesName` in the VMware plugin).
- **Structured logging:** emit JSON `slog` on stderr in hclog shape (`@message`/`@level`, as in the skeleton). Include `"cluster", cfg.ClusterName` in calls; the host routes those lines into that cluster's Web UI log viewer.
- **Timeouts:** attach `context.WithTimeout` to outbound HTTP/CLI calls inside plugin methods (host cancellation kills the plugin process; see the cancellation contract above).
- **Settings & per-node defaults:** parse `PluginConfig.Settings` in `Init` with constant fallbacks for unset/invalid values, and fall back to schema `Default`s for absent per-object `DiskConfig`/`NetworkConfig` keys (e.g. a legacy deployment-wide additional key — see the VMware plugin's `disksControllerType` fallback).
- **Reference implementations** (each in its own repository): [`drydock-vmware-workstation`](https://github.com/goharbormaster/drydock-vmware-workstation) — VM cloning, shared-folder relocation, MAC/UUID regeneration, DHCP conflict detection, plus connection/settings/per-node schemas. Cloud-API style: [`drydock-openstack`](https://github.com/goharbormaster/drydock-openstack) — Keystone token + catalog endpoint discovery, name→ID resolution (Glance/Neutron), smallest-fitting flavor selection, Cinder data volumes. Subprocess style: [`drydock-libvirt`](https://github.com/goharbormaster/drydock-libvirt) — `virsh` CLI with an injectable command runner. Signed-request cloud style: [`drydock-ec2`](https://github.com/goharbormaster/drydock-ec2) — hand-rolled SigV4 EC2 Query API client (RunInstances, EBS root/data volumes, subnet round-robin placement, smallest-fitting instance-type catalog for x86_64/arm64).

## 6. Compatibility & stability policy

- **One protocol version.** Host and plugins speak handshake
  `HARBORMASTER_PLUGIN` / `HARBORMASTER_v1` (net/rpc over go-plugin,
  services `drydock`/`alerter`). There is no multi-version or legacy
  shim layer: a breaking handshake/RPC change bumps the protocol
  name, and plugins must be rebuilt against the matching SDK.
- **Additive changes are safe.** New optional fields (schema fields,
  config keys, RPCs) may land in any minor; hosts degrade gracefully
  when an older binary lacks a newer RPC (schema getters return
  empty), so additive SDK growth never strands installed plugins.
- **Pin the SDK by tag.** Plugin `go.mod`s require
  `github.com/goharbormaster/harbormaster` at a released version
  (a local `replace` is for development against a checkout only).
  Plugin repositories release independently with plain semver tags.
- **What may break:** removing/renaming an RPC method or struct
  field, or changing `PluginConfig` namespace semantics
  (conn/additional/settings), each requires a major protocol bump
  and a coordinated plugin rebuild; minor releases never do this.
