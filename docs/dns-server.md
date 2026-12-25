# DNS server setup

HarborMaster can be the authoritative DNS for the domains it manages,
and it can forward everything else to upstream resolvers. This guide
covers configuring the embedded server, using upstreams, and forwarding
zones from your main DNS to it.

Zones and records live in the **Networks** view (see
[networks.md](networks.md)); the DNS server is optional - records are
managed and exported whether it runs or not.

## Starting and configuring the server

```sh
# Listen on the standard port (needs privileges on Linux, or a
# container port mapping).
harbormaster serve --dns-addr :53

# Unprivileged test port
harbormaster serve --dns-addr 127.0.0.1:5353
```

Environment equivalent: `HARBORMASTER_DNS_ADDR=:53`.

The listener can also be started/stopped at runtime: Settings →
Networks → **Run DNS server** + the listen address (the same setting as
`networks.dnsAddr`; see [settings.md](settings.md)).

In Docker, Helm or systemd deployments set the same environment variable
and publish the port (53/UDP+TCP) - see `deploy/README.md`;
`demos/dns/` is a runnable example.

It serves both **UDP and TCP** on the address, answering the managed
zones authoritatively:

- `SOA` and the apex `NS` for every zone,
- `<cluster>.<domain>` A (control VIP) and `<node>.<domain>` A per node,
- app ingress hosts (stored records), manual records, PTR entries in
  reverse zones,
- wildcard entries and CNAME chasing,
- `AXFR` for whole zones (allow-listed clients, optionally TSIG).

## Upstreams (forwarding)

Queries that are **not** inside a managed zone are forwarded to the
upstream resolvers:

```sh
harbormaster serve --dns-addr :53 \
  --dns-upstream 10.0.0.53,1.1.1.1
# or HARBORMASTER_DNS_UPSTREAM=10.0.0.53,1.1.1.1
```

- Entries are `host` or `host:port` (port 53 when omitted).
- Empty list = the host's resolvers from `/etc/resolv.conf`. On Windows
  there is no such file, so set upstreams explicitly there.
- Upstreams are tried in order until one answers; if none does, the
  query gets `SERVFAIL`.
- If the zone store cannot be read the server **fails open**: it
  forwards instead of dropping the query.

### Recursion is allow-listed

Forwarding is recursion on your behalf, so only allow-listed clients
may use it:

```sh
--dns-allow 10.0.0.0/8,192.168.1.0/24,127.0.0.1/32
# HARBORMASTER_DNS_ALLOW=...
```

Empty = nobody. Clients outside the list get `REFUSED` for
non-authoritative names (authoritative answers are always served) -
HarborMaster is never an open resolver.

Note: upstreams apply to **everything** non-authoritative. There is no
per-zone conditional forwarding inside HarborMaster yet; if you need
"zone A to resolver X, zone B to resolver Y", put HarborMaster behind a
resolver that does conditional forwarding (see below) or run several
instances.

## Zone transfers (secondary / mirroring)

To let another DNS mirror the zones instead of forwarding:

```sh
--dns-allow 10.0.0.10            # the secondary's address
--dns-tsig transfer-key:<base64-secret>:hmac-sha256
```

The zone's SOA serial is stored and bumped on every change, so
secondaries see a monotonic sequence. Configure the secondary
(e.g. BIND) with `type secondary; primaries { <harbormaster>; };` and a
matching TSIG key.

## Forwarding zones to HarborMaster (split DNS)

The usual setup: your main DNS stays authoritative for everything and
delegates only the HarborMaster-managed domains to it.

### BIND9

```named
zone "prod.example.com" {
    type forward;
    forward only;
    forwarders { 10.0.0.53; };   # HarborMaster DNS
};
```

Or delegate with `NS` records plus glue if you want HarborMaster to be
the real authority:

```named
prod.example.com.  IN NS ns1.prod.example.com.
ns1.prod.example.com. IN A 10.0.0.53
```

### Windows DNS Server

GUI: *Forwarders* is global; for a zone use *Conditional Forwarders* →
right-click the server → **New Conditional Forwarder** → `prod.example.com`,
IP `10.0.0.53`, *Store in Active Directory* as you prefer.

```powershell
Add-DnsServerConditionalForwarderZone -Name "prod.example.com" -MasterServers 10.0.0.53
```

### Pi-hole (dnsmasq under the hood)

Create `/etc/dnsmasq.d/05-harbormaster.conf`:

```conf
# forward one zone to HarborMaster
server=/prod.example.com/10.0.0.53
# reverse zone too, when PTR is enabled
server=/0.0.10.in-addr.arpa/10.0.0.53
```

Restart with `pihole restartdns`.

### dnsmasq

```conf
server=/prod.example.com/10.0.0.53
server=/0.0.10.in-addr.arpa/10.0.0.53
```

### unbound

```conf
forward-zone:
    name: "prod.example.com."
    forward-addr: 10.0.0.53
```

### CoreDNS

```coredns
prod.example.com:53 {
    forward . 10.0.0.53
}
```

or in a server block:

```coredns
forward prod.example.com 10.0.0.53
```

### Clients directly

- **Windows**: the NRPT routes only the managed zones
  (`Add-DnsClientNrptRule -Namespace ".prod.example.com" -NameServers "10.0.0.53"`),
  so the rest of the PC keeps its normal resolver.
- **Linux/macOS**: configure HarborMaster as the resolver for the zone in
  NetworkManager/systemd-resolved (`resolvectl dns` + `resolvectl domain`)
  or in `/etc/resolv.conf` with your main DNS first and HarborMaster second.
- **Anything else**: `/etc/hosts` entries for single names.

## Reverse zones (PTR)

When *Create PTR records* is enabled (Settings → Networks), reverse
zones for the address pools are generated from the cluster addresses.
Enable them the same way as forward zones - point the matching
`in-addr.arpa` / `ip6.arpa` zone at HarborMaster (see the snippets above)
or export the generated zone file from the Networks view.

## Testing

```sh
# Authoritative answer
dig @10.0.0.53 argocd.prod.example.com A
# SOA (serial)
dig @10.0.0.53 prod.example.com SOA
# Forwarding (must be an allow-listed client)
dig @10.0.0.53 example.org A
# Zone transfer
dig @10.0.0.53 prod.example.com AXFR -y hmac-sha256:transfer-key:<secret>
```

On Windows, `nslookup -port=<port>` is unreliable; use `dig` (WSL/BIND
tools) or `Resolve-DnsName` with the NRPT rule in place. `nslookup
<name> <server>` works on port 53.
