# Documentation

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="../assets/logos/icons/logo-128-dark.png">
    <img src="../assets/logos/icons/logo-128.png" width="72" alt="HarborMaster logo">
  </picture>
</p>

- [Installation](../INSTALL.md) — systemd, Docker Compose, and Helm (in-cluster) deployment, first sign-in, data layout, troubleshooting
- [CLI reference](cli.md) — `harbormaster` commands: serve flags, kubectl-style connection contexts, cluster/drydock management, status, OIDC exec credential helper
- [HarborMaster-as-Code](as-code.md) — `harbor.yaml` fleet spec: export/plan/validate/apply, identity/secrets semantics
- [Settings](settings.md) — configuration layers, env vars, persisted settings sections, Settings UI tabs, user settings
- [Themes](themes.md) — theme families × modes, CSS variable contract, runtime and built-in themes
- [Architecture](architecture.md) — target scheme, implementation map, key flows
- [High availability](ha.md) — supported single-instance topology, backup/restore, upgrade notes
- [Quartermaster](quartermaster.md) - the credential vault: entry kinds, `qm:<id>` references, app-values templating, expiry/rotation, the exec helper and HA
- [Security](security.md) - authentication (password, token, OIDC, LDAP), RBAC groups/permissions, secret handling
- [Drydocks](drydocks.md) — writing drydock plugins against `plugins.PluginProvider` (incl. plugin settings)
- [Installing and managing apps](apps-operations.md)
- [App bundles](bundles.md) - curated ordered app sets, `extends` ordering, uploading your own bundle - catalog installs, requirements, fields and values, release statuses, editing values, uninstall and app-host DNS sync
- [App catalog structure](apps-structure.md) — `apps/builtin` layout and the `app.yaml` manifest
- [App repositories](app-repositories.md) — external catalog sources (git/local) synced into the catalog, marked Remote
- [Updates](updates.md) — cluster Update tab: app updates (Helm/manifest/Kustomize tagging), in-place kubeadm upgrades, Pluto scans
- [Vulnerabilities](vulnerabilities.md) — cluster Vulnerabilities tab: Trivy scans, per-severity counts, CVE detail
- [Backups](backups.md) — cluster Backups tab (Velero): backup list, on-demand and scheduled backups, restore dialog, `backup:` in harbor.yaml
- [Node Autoscaling (Experimental)](node-autoscaling.md) - placeholder-Pod nodes, demand/load-driven scaling, global vs per-cluster settings, bare-metal inventory (manual, not autoscaled)
- [GPU node pools](gpu.md) - worker-pool GPU requests (count per node, vendor, taint), join labels, GPU-aware autoscaling, drydock support
- [Barrelmen](barrelmen.md) — alerting plugins (built-in log sink, Telegram, email, webhook): routing rules, message templates, writing a barrelman
- [Cluster blueprints](blueprints.md) — saved reusable cluster specs: list, editor, builtin starters, import/export, create-cluster prefill
- [Domains](domains.md) — clusters grouped by domain; per-domain clusters, apps, operating users; managed domain records
- [Networks and DNS](networks.md)
- [DNS server setup](dns-server.md) - running the embedded DNS, upstreams and recursion allow-lists, TSIG transfers, and forwarding zones from BIND/Windows DNS/Pi-hole/dnsmasq/unbound/CoreDNS — address pools with usage, authoritative DNS zones (forward and PTR), records, the embedded DNS server, ExternalDNS webhook and the app ingress relay
- [Monitoring](monitoring.md) — fleet/domain/cluster resource dashboard: capacity KPIs, charts, live utilization trends
- [Bilge](bilge.md) — the garbage collector: stale pods/jobs, orphans, unused CRDs/PVCs/PVs, per-type safe/dangerous rules, protection window, automatic cleanup
- [OIDC cluster connections](oidc-clusters.md) — brokered OIDC login (exec credential helper), exec-plugin kubeconfigs (kubelogin/aws-iam-authenticator), webhook auth
- [Translations](translations.md) — pluggable frontend language packs, plugin field localization, documentation translation conventions

Screenshots: [`../assets/screenshots/`](../assets/screenshots/).

Project overview and quickstart: [`../README.md`](../README.md); deployment assets: [`../deploy/README.md`](../deploy/README.md); release history: [`../CHANGELOG.md`](../CHANGELOG.md).
