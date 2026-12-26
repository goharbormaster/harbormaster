# Networks and DNS

The **Networks** view (header navigation) keeps the fleet's address
inventory and its authoritative DNS. It has two tabs - **Address pools**
and **DNS** - and needs `networks:read` to open, `networks:write` to
change anything.

## Address pools

A pool is a CIDR clusters take VIPs and node addresses from. Fields:

| Field | Meaning |
|---|---|
| Name | Display name |
| Domain | Scope: a Domains-view entry, empty = global (applies everywhere) |
| CIDR | The address range (required) |
| Gateway | Router address, must be inside the CIDR |
| VLAN | 802.1Q id, 0-4094 |
| Range | Allocatable subset (`10.0.0.10-10.0.0.100` or a single address) |
| Excluded | Addresses never handed out |
| DNS servers | Resolvers advertised for the pool |

Pools are validated on save: the CIDR must parse, the gateway, range
and exclusions must be inside it, the VLAN must be in range and DNS
entries must be IP addresses. A pool whose CIDR overlaps another pool
in the same scope (same domain, or either global) is rejected with
409.

Usage is computed from the cluster records, not allocated separately:
a cluster's `ControlVIP` and every node IP inside the pool count as
used. The card shows capacity (exact for IPv4, unbounded for IPv6),
used, free and the next free address; **Open** shows the same summary
plus the table of used addresses with their cluster and purpose. A
pool that still holds cluster addresses cannot be deleted (409) -
reassign them first.

## DNS zones

A zone is one domain's DNS bookkeeping: SOA parameters and a serial.
Zones are created automatically with domains (Settings → Networks,
on by default) and ensured for every cluster's `clusterDomain`, so a
cluster never points at a missing zone. The zone list shows each
zone's **type**:

- **Forward** - normal domain zone.
- **PTR** - reverse zone (`in-addr.arpa` / `ip6.arpa`). Reverse zones
  are generated for the address pools when *Create PTR records* is on.
  They hold only PTR, CNAME, NS records (SOA is generated) - anything
  else is rejected.

Opening a zone shows the SOA editor (primary NS, admin mailbox,
refresh/retry/expire/minimum, per-zone PTR toggle), the full entry
table, the manual records table and the reverse-zone records.

### Entries vs records

**Entries** are everything the zone answers with, assembled on read:

| Source | Entry |
|---|---|
| `soa`/`ns` | SOA and the apex NS (+ `ns1` A when a DNS address is configured) |
| `cluster` | `<cluster-name>.<domain>` A = control VIP; `<node>.<domain>` A = node IP |
| `app` | Ingress/service hosts of installed apps, pointed at the cluster's ingress address |
| `manual` | Records stored in the zone (created in the UI or by ExternalDNS) |

Only **manual** records are stored; the rest are derived from the
cluster store on every read, so changing a VIP or node IP updates the
answers. Manual records shadow derived entries with the same name and
type. The serial is bumped on every stored change, and zone files can
be exported as BIND-style text.

Supported manual types: `A`, `AAAA`, `CNAME`, `TXT`, `PTR`, `MX`,
`SRV`, `CAA`, `NS`. Per-type validation (IP parsing, hostname targets,
no apex CNAME, MX priority, SRV port/weight, CAA tag, TTL 0-86400) is
documented in the API error you get back.

**Sync app hosts** stores the ingress hosts discovered on the zone's
clusters as A records (attributed `app:<cluster>`), so the live DNS
server - which only answers stored records - serves them too.

## The embedded DNS server

The listener is opt-in and can be toggled at runtime in
Settings → Networks:

```sh
harbormaster serve --dns-addr 127.0.0.1:53
# or HARBORMASTER_DNS_ADDR=127.0.0.1:53
```

It answers the managed zones authoritatively (UDP + TCP, SOA/NS,
derived and manual records, wildcards, CNAME chasing, AXFR) and
forwards everything else to the configured upstreams. Recursion is
allow-listed - never an open resolver:

```sh
harbormaster serve --dns-addr 127.0.0.1:53 \
  --dns-allow 10.0.0.0/8,192.168.1.0/24 \
  --dns-upstream 10.0.0.53:53
```

- Upstreams default to the host resolvers (`/etc/resolv.conf`).
- Clients outside the allow-list get REFUSED for non-authoritative
  names; if the zone store fails, the server fails open (forwards).
- AXFR is TCP-only and allowed for allow-listed clients; with TSIG keys
  configured (`--dns-tsig name:secret[:algorithm]`) a valid signature
  is required too.
- If the resolver setting changes, the listener restarts in place (a
  failed bind keeps the running one).
- Query counters appear on `/metrics` (`harbormaster_dns_queries_total`
  by outcome plus the received total).

## ExternalDNS webhook

HarborMaster implements the ExternalDNS webhook provider so a cluster's
ExternalDNS can register Ingress/Service hostnames into the right zone
instead of forwarding. Configure a token - literally or as a
Quartermaster reference - in Settings → Networks (or
`--external-dns-token` / `HARBORMASTER_EXTERNAL_DNS_TOKEN`), then point
ExternalDNS at:

```text
http://<harbormaster>:8080/api/webhook/externaldns/<token>
```

Endpoints: `GET /` (negotiate the zones this server owns),
`GET|POST /records`, `POST /adjustendpoints`, `GET /healthz`. Records
created this way are attributed to ExternalDNS and are the only ones it
can see or delete - manual and derived records are never exposed to it.
Only `generic-secret` Quartermaster credentials are accepted as token
references.

The token is a URL path segment, so it can end up in access logs, reverse
proxies and browser history: use a long random literal (at least 32
characters, enforced when saved through the settings API), prefer a
Quartermaster reference, and keep the webhook URL out of proxy logs.

## App ingress relay (home labs)

When there is no external ingress IP to put in DNS (kind, NodePort-only
clusters, NAT), the relay makes zone hostnames work:

```sh
harbormaster serve --ingress-addr 0.0.0.0:443
```

It accepts requests for hosts in the managed zones and proxies them to
the owning cluster's ingress controller through a Kubernetes API
port-forward (works even when node IPs are unreachable). The address to
use per cluster is `ingressAddress` (cluster DNS dialog), otherwise the
ingress controller's LoadBalancer IP is auto-detected, then the control
VIP, then a node IP.

- TLS is served when a certificate pair is configured
  (`--ingress-tls-cert`/`--ingress-tls-key`) or the port is 443 - in the
  latter case a self-signed certificate covering the zones and their
  wildcards is generated under `<data-dir>/ingress/`.
- Upstream prefers the ingress HTTPS port; port-forwards are cached per
  cluster and re-established automatically when they drop.
- In production with a real ingress LoadBalancer this is not needed:
  point the DNS record at the LB address instead.

## Using it from your workstation

Windows has no conditional forwarding, but the NRPT does the same job -
route only the zones you want to HarborMaster:

```powershell
Add-DnsClientNrptRule -Namespace ".prod.example.com" -NameServers "127.0.0.1"
# remove with: Get-DnsClientNrptRule | Remove-DnsClientNrptRule -Force
```

Alternatives: `/etc/hosts` entries, dnsmasq/unbound conditional
forwarding, or delegating the zone from your main DNS. On Linux and
macOS the router or a local resolver (dnsmasq) is the usual place.

## Settings → Networks

- **Create zones with domains** - auto-create a zone for every domain.
- **Create PTR records** - generate reverse zones from the pools.
- **Run DNS server** - the listener address (runtime toggle).
- **ExternalDNS webhook token** - literal token or a Quartermaster
  `qm:<id>` reference (generic secret).

The same values can be set at startup with `--dns-addr` and friends;
Settings changes apply live except the listener's upstream/allow lists
(CLI/env only).
