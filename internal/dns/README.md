# dns

`github.com/goharbormaster/harbormaster/internal/dns`

Embedded authoritative DNS server and zone rendering for HarborMaster's managed domains: builds forward zones (fleet-derived records plus manual records) and reverse PTR zones from address pools, serves them over UDP and TCP, forwards non-authoritative queries to upstream resolvers for allow-listed clients only, and answers AXFR transfers (with optional TSIG). See [docs/networks.md](../../docs/networks.md) and [docs/dns-server.md](../../docs/dns-server.md).

## Exported API

**Types:** `ZoneData`, `Provider`, `Stats`, `Options`, `Server`, `Entry`, `AppHost`, `PTRTarget`

**Functions:** `NewServer`, `HostResolvers`, `FQDN`, `SerialFor`, `BuildZone`, `RenderZone`, `IsReverseZone`, `RecordTypeAllowedInZone`, `ReverseZoneName`, `ReverseName`, `PTRTargets`, `BuildReverseEntries`, `RenderReverseZone`

**Methods:** `Start`, `Stats`

## Notes

- `Provider` supplies zones at query time; a provider failure fails open (no records) instead of crashing the listener.
- Non-authoritative forwarding and AXFR are restricted to clients matching the configured allow-list; AXFR requires a matching TSIG key when one is configured.
- `HostResolvers` reads the host's resolver configuration as the default upstream list.
- Query counters are exported through `Stats` and surfaced on `GET /metrics`.
