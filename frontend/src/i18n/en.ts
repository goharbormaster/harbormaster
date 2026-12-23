// English language pack (key-based).































// STRINGS: dotted key -> English source text. This pack is also the































// fallback for other languages and builds the reverse index used































// for runtime text lookup. See docs/translations.md.































































export const STRINGS = {
  "about.documentation": "Documentation",
  "about.feature.autoscaler": "Node autoscaler (Experimental)",
  "about.feature.blueprints": "Cluster blueprints",
  "about.feature.domains": "Domains & app repositories",
  "about.feature.oidc": "Identity for clusters (OIDC)",
  "about.feature.updates": "Updates & vulnerability scanning",
  "about.flow.apps.desc": "Installed from the catalog",
  "about.flow.drydock.desc": "Provisions VMs on your platform",
  "about.flow.infra.desc": "Hypervisor, cloud, or bare metal",
  "about.flow.kubernetes.desc": "Bootstrapped and ready to use",
  "about.flow.operator.desc": "Requests a cluster from the UI or CLI",
  "apps.app": "App",
  "apps.app.name": "App Name",
  "apps.app.version": "App Version",
  "apps.available.applications": "Available Applications",
  "apps.browse": "Browse...",
  "apps.bulk.delete.confirm": "Delete all labeled objects of {count} manifest app group(s)? This cannot be undone.",
  "apps.chart": "Chart",
  "apps.cluster.is.installed.helm.releases.unavailable.status": "Cluster is {status} — installed Helm releases unavailable",
  "apps.cluster.is.manifest.apps.unavailable.status": "Cluster is {status} — manifest apps unavailable",
  "apps.delete": "Delete",
  "apps.delete.application": "Delete Application",
  "apps.deleted.name": "Deleted \"{name}\"",
  "apps.deleted.object.s.for.count.app": "Deleted {count} object(s) for \"{app}\"",
  "apps.error.uninstall.failed.message": "[ERROR] Uninstall failed: {message}",
  "apps.failed.to.load.apps.message": "Failed to load apps: {message}",
  "apps.failed.to.load.catalog.message": "Failed to load catalog: {message}",
  "apps.harbormaster.io.app": "harbormaster.io/app",
  "apps.helm.values.override.values.yaml": "Helm Values Override (values.yaml)",
  "apps.info.release.uninstalled.successfully.rel": "[INFO] Release \"{rel}\" uninstalled successfully!",
  "apps.info.uninstalling.release.from.namespace.rel.ns": "[INFO] Uninstalling release \"{rel}\" from namespace \"{ns}\"...",
  "apps.install.fields": "App fields",
  "apps.install.helm.charts.kustomize.bundles.or": "Install Helm charts, Kustomize bundles, or manifests directly into this cluster",
  "apps.installation.failed": "Installation failed",
  "apps.installed": "Installed",
  "apps.installed.applications": "Installed Applications",
  "apps.loading.applications": "Loading applications...",
  "apps.loading.catalog": "Loading catalog...",
  "apps.loading.installed.releases": "Loading installed releases...",
  "apps.loading.manifest.apps": "Loading manifest apps...",
  "apps.manifest.groups.deleted": "{count} manifest app group(s) deleted",
  "apps.namespace": "Namespace",
  "apps.no.applications.found": "No applications found.",
  "apps.objects": "Objects",
  "apps.open.web.ui": "Open Web UI",
  "apps.picker.add": "Add",
  "apps.picker.configure": "Configure",
  "apps.picker.empty": "No apps selected yet.",
  "apps.picker.fields": "fields: {count}",
  "apps.picker.no.more": "Every installable app is already selected.",
  "apps.picker.remove": "Remove app",
  "apps.picker.search": "Search apps",
  "apps.picker.values": "values: {count}",
  "apps.picker.view": "View",
  "apps.preview.empty": "Nothing to install with these values.",
  "apps.preview.need.cluster": "Open this dialog from a cluster to preview its structure.",
  "apps.preview.title": "Structure preview",
  "apps.readme.md": "README.md",
  "apps.release": "Release",
  "apps.release.name": "Release Name",
  "apps.remove.custom.application.from.harbormaster.name": "Remove custom application \"{name}\" from HarborMaster?",
  "apps.search.apps": "Search apps…",
  "apps.source.remote": "Remote",
  "apps.target.namespace": "Target Namespace",
  "apps.uninstall": "Uninstall",
  "apps.uninstall.application": "Uninstall Application",
  "apps.uninstall.release.from.namespace.rel.ns": "Uninstall release \"{rel}\" from namespace \"{ns}\"?",
  "apps.uninstall.selected.action": "Uninstall selected ({count})",
  "apps.uninstall.selected.confirm": "Uninstall {count} application(s)? Their workloads are removed.",
  "apps.uninstalled.count": "{count} applications uninstalled",
  "apps.uninstalled.rel": "Uninstalled \"{rel}\"",
  "apps.upload": "Upload",
  "apps.upload.app": "Upload App",
  "apps.upload.application": "Upload Application",
  "apps.upload.icon.png.optional.512.512": "Upload icon.png (Optional, 512×512)",
  "apps.upload.path.tgz.tar.gz.or": "Upload Path (.tgz, .tar.gz, or app.yaml)",
  "apps.upload.readme.md.optional": "Upload README.md (Optional)",
  "apps.uploaded.name": "Uploaded \"{name}\"",
  "apps.values.edit": "Edit values",
  "apps.values.saved": "Values update started",
  "apps.values.title": "Values",
  "apps.view.readme": "View README",
  "apps.wizard.finish": "Finish",
  "apps.wizard.next": "Next",
  "apps.wizard.previous": "Previous",
  "autoscaler.cooldown": "Scale cooldown (min)",
  "autoscaler.cooldown.hint": "0 = default (global/built-in)",
  "autoscaler.description": "Experimental: adds or removes worker VMs based on unschedulable Pods, node pressure, and sustained cluster load (CPU/memory, Pod capacity). Every node is represented as a placeholder Pod in the target cluster. Behavior and settings may change between releases.",
  "autoscaler.enabled": "Enable node autoscaling for this cluster",
  "autoscaler.enabled.default": "Enable node autoscaling by default for new clusters",
  "autoscaler.experimental": "Experimental",
  "autoscaler.global.hint": "Global defaults prefill new clusters and supply fallback thresholds for clusters whose per-cluster thresholds are 0. Per-cluster settings (Cluster Settings tab) override them.",
  "autoscaler.invalid.bounds": "Minimum workers must not exceed maximum workers (0 = unlimited)",
  "autoscaler.max.workers": "Maximum workers",
  "autoscaler.max.workers.hint": "0 = unlimited",
  "autoscaler.min.workers": "Minimum workers",
  "autoscaler.pending.threshold": "Pending threshold (min)",
  "autoscaler.pending.threshold.hint": "0 = default (global/built-in)",
  "autoscaler.scale.down": "Allow scale-down of idle workers",
  "autoscaler.scale.down.util": "Scale-down at (%)",
  "autoscaler.scale.down.util.hint": "CPU and memory both below this; 0 = default",
  "autoscaler.scale.up.util": "Scale-up at (%)",
  "autoscaler.scale.up.util.hint": "Sustained CPU/memory or Pod fill; 0 = default",
  "autoscaler.title": "Node Autoscaler",
  "baremetal.add.host": "Add host",
  "baremetal.added": "Bare-metal host {name} added",
  "baremetal.address": "Address (IP or DNS)",
  "baremetal.cluster": "Cluster",
  "baremetal.delete": "Delete",
  "baremetal.delete.confirm": "Delete bare-metal host {name} from the inventory?",
  "baremetal.deleted": "Bare-metal host deleted",
  "baremetal.description": "Physical hosts that can be added to a cluster manually as bare-metal worker nodes (Nodes tab \u2192 Add bare-metal host). A host is renamed to its inventory hostname and kubeadm-joined over SSH; deleting the node cleans it and returns it to the free pool. Bare-metal hosts are fixed capacity \u2014 the node autoscaler never adds or removes them.",
  "baremetal.empty": "No bare-metal hosts registered yet. Add a host to make it available for bare-metal autoscaling.",
  "baremetal.hostname": "Hostname (planned node name)",
  "baremetal.labels": "Labels",
  "baremetal.labels.hint": "key=value, comma-separated",
  "baremetal.maintenance": "Maintenance",
  "baremetal.node": "Node",
  "baremetal.notes": "Notes",
  "baremetal.restore": "Return to pool",
  "baremetal.ssh.credentials": "SSH credentials",
  "baremetal.ssh.keep.hint": "Leave a field empty to keep the stored value.",
  "baremetal.ssh.key": "SSH private key — PEM (optional)",
  "baremetal.ssh.password": "SSH password (optional)",
  "baremetal.ssh.save": "Save credentials",
  "baremetal.ssh.source.host": "Host SSH configuration",
  "baremetal.ssh.user": "SSH user (optional)",
  "baremetal.state.error": "Error",
  "baremetal.state.free": "Free",
  "baremetal.state.in-use": "In use",
  "baremetal.state.maintenance": "Maintenance",
  "baremetal.state.reserved": "Reserved",
  "baremetal.title": "Bare-metal host inventory",
  "baremetal.updated": "Bare-metal host updated",
  "barrelmen.actions": "Job actions",
  "barrelmen.actionsHint": "Empty = all actions (as in the Jobs view). Combine with the event state above, e.g. job.failed + deploy.",
  "barrelmen.addBarrelman": "Add barrelman",
  "barrelmen.addToScope": "Add to this scope",
  "barrelmen.builtin": "Built-in",
  "barrelmen.clusterScopeHint": "This cluster's own barrelmen settings. Unique to this cluster — domain and global settings are not inherited or rewritten.",
  "barrelmen.clusterScopeTitle": "Cluster barrelmen (this cluster only)",
  "barrelmen.domainScopeHint": "This domain's own barrelmen settings for every cluster in the domain. Unique to this domain — global settings are not inherited, and cluster settings are never rewritten.",
  "barrelmen.domainScopeTitle": "Domain barrelmen (all clusters in this domain)",
  "barrelmen.domains": "Domains",
  "barrelmen.domainsHint": "Domain names, comma-separated; empty = all domains.",
  "barrelmen.empty": "No barrelmen found for the current OS/Arch. The built-in log barrelman is always available. Click Install barrelman to upload a compiled plugin binary.",
  "barrelmen.fieldsTitle": "Connection fields",
  "barrelmen.filterBuiltin": "Built-in",
  "barrelmen.filterCluster": "Cluster scope",
  "barrelmen.filterDomain": "Domain scope",
  "barrelmen.filterGlobal": "Global scope",
  "barrelmen.inScope": "Barrelmen in this scope",
  "barrelmen.install": "Install barrelman",
  "barrelmen.install.name.placeholder": "e.g. telegram or webhook",
  "barrelmen.installTitle": "Install Barrelman Plugin",
  "barrelmen.installed": "Installed barrelmen",
  "barrelmen.installedToast": "Barrelman plugin installed successfully",
  "barrelmen.installing": "Validating & Installing...",
  "barrelmen.loadingScope": "Loading scope settings…",
  "barrelmen.noBarrelmenInScope": "No barrelmen added to this scope yet — enable the scope and add a barrelman to route its events.",
  "barrelmen.noResults": "No barrelmen match your search.",
  "barrelmen.reminderHint": "Minutes between repeated deliveries of warning/critical alerts in this scope, until a clearing info alert arrives (job completed, cluster recovered, …). 0 = off. Pending reminders are kept in memory only.",
  "barrelmen.reminderInterval": "Reminder interval (minutes)",
  "barrelmen.remove": "Remove Barrelman",
  "barrelmen.removeFromScope": "Remove from this scope",
  "barrelmen.removeMessage": "Remove installed barrelman '{name}' from HarborMaster?",
  "barrelmen.removeTitle": "Remove Barrelman Plugin",
  "barrelmen.removed": "Barrelman '{name}' removed.",
  "barrelmen.saveScope": "Save barrelmen settings",
  "barrelmen.scopeEnabled": "Enable barrelmen in this scope",
  "barrelmen.scopeHint": "Each scope is unique: settings never inherit between scopes. This scope delivers only through barrelmen added and configured here.",
  "barrelmen.scopeSaved": "Barrelmen scope settings saved.",
  "barrelmen.search": "Search barrelmen…",
  "barrelmen.subtitle": "Alerting plugins that deliver HarborMaster events to notification channels (Telegram, email, webhooks, log).",
  "barrelmen.title": "Barrelmen",
  "bilge.auto": "Automatic cleanup",
  "bilge.auto.hint": "Safe categories only, every interval",
  "bilge.category.orphans": "Orphans",
  "bilge.category.workloads": "Workloads",
  "bilge.delete": "Delete",
  "bilge.delete.confirm": "Permanently delete {count} stale objects in cluster {cluster}? This cannot be undone.",
  "bilge.delete.selected": "Delete selected ({count})",
  "bilge.delete.title": "Delete {count} objects",
  "bilge.deleted": "{count} objects deleted",
  "bilge.deleted.partial": "{done} deleted, {failed} failed",
  "bilge.empty": "No stale objects found.",
  "bilge.hint": "Stale and unused objects - reviewed before anything is removed.",
  "bilge.interval": "Cleanup interval",
  "bilge.kind": "Kind",
  "bilge.last.run": "Last run: {time}",
  "bilge.minage": "Protection window",
  "bilge.name": "Name",
  "bilge.reason": "Reason",
  "bilge.rescan": "Rescan",
  "bilge.risk": "Risk",
  "bilge.risk.dangerous": "Dangerous",
  "bilge.risk.safe": "Safe",
  "bilge.rules": "Scanned object types",
  "bilge.save": "Save",
  "bilge.saved": "Bilge settings saved",
  "bilge.scanning": "Scanning the cluster...",
  "bilge.title": "Bilge",
  "bilge.type.crds": "CRDs (unused)",
  "bilge.type.cronjobs": "CronJobs",
  "bilge.type.jobs": "Jobs",
  "bilge.type.orphans": "Orphans",
  "bilge.type.pods": "Pods",
  "bilge.type.replicasets": "ReplicaSets",
  "bilge.unavailable": "The cluster is not inspectable in its current status.",
  "blueprints.apps.count": "{count} app(s)",
  "blueprints.apps.hint": "Saved with the blueprint and preselected in the create-cluster view.",
  "blueprints.builtin": "Built-in",
  "blueprints.cluster.domain": "Cluster domain",
  "blueprints.cluster.name": "Cluster name",
  "blueprints.delete": "Delete",
  "blueprints.delete.confirm": "Delete blueprint \"{name}\"?",
  "blueprints.deleted": "Blueprint deleted",
  "blueprints.description": "Description",
  "blueprints.edit": "Edit",
  "blueprints.empty": "No blueprints yet. Create one to reuse a cluster spec.",
  "blueprints.export": "Export YAML",
  "blueprints.import": "Import Blueprint",
  "blueprints.imported": "Blueprint imported",
  "blueprints.invalid.yaml": "Invalid YAML:",
  "blueprints.k8s.version": "Kubernetes version",
  "blueprints.loading": "Loading blueprints...",
  "blueprints.name": "Name",
  "blueprints.new": "New blueprint",
  "blueprints.node.pools": "Node pools",
  "blueprints.platform": "Drydock platform",
  "blueprints.platform.pick": "Pick a drydock",
  "blueprints.save": "Save",
  "blueprints.save.as": "Save as blueprint",
  "blueprints.save.as.hint": "Saves the stored cluster configuration and drydock connection as a reusable blueprint.",
  "blueprints.saved": "Blueprint saved",
  "blueprints.subtitle": "Saved cluster specifications - start a new cluster from one, review it, then deploy.",
  "blueprints.title": "Cluster Blueprints",
  "blueprints.use": "Create cluster",
  "blueprints.view": "View",
  "bundles.applications": "Applications",
  "bundles.apps.count": "{count} apps",
  "bundles.empty": "No bundles defined yet.",
  "bundles.extends": "extends",
  "bundles.filter.builtin": "Builtin",
  "bundles.filter.uploaded": "Uploaded",
  "bundles.install": "Install",
  "bundles.install.choose": "Choose one:",
  "bundles.install.done": "Bundle {name} installed.",
  "bundles.install.failed": "Installation failed",
  "bundles.install.hint": "Install an ordered app set step by step.",
  "bundles.install.nothing": "Every app in this bundle is already installed.",
  "bundles.install.progress": "Installing bundle: {done} of {total} apps",
  "bundles.install.running": "Installing bundle apps ({count} left)",
  "bundles.install.started": "Bundle {name} installation started",
  "bundles.install.step": "Step {index} of {count}",
  "bundles.install.title": "Installing bundle",
  "bundles.noResults": "No bundles match your search.",
  "bundles.order": "Order",
  "bundles.preview": "Structure preview",
  "bundles.search": "Search bundles...",
  "bundles.subtitle": "Curated app sets with a resolved install order - each bundle builds on the bundles it extends.",
  "bundles.title": "Bundles",
  "bundles.upload": "Upload Bundle",
  "bundles.uploaded": "Bundle uploaded",
  "cluster.1.init": "1. Init",
  "cluster.10s": "10s",
  "cluster.1m": "1m",
  "cluster.2.create.vms": "2. Create VMs",
  "cluster.2.upgrade.primary.cp": "2. Upgrade Primary CP",
  "cluster.3.resolve.ips": "3. Resolve IPs",
  "cluster.3.upgrade.control.planes": "3. Upgrade Control Planes",
  "cluster.30s": "30s",
  "cluster.4.bootstrap.k8s": "4. Bootstrap K8s",
  "cluster.4.upgrade.workers": "4. Upgrade Workers",
  "cluster.5.ready": "5. Ready",
  "cluster.5s": "5s",
  "cluster.applying": "Applying...",
  "cluster.applying.new.settings.to.name": "Applying new settings to \"{name}\"...",
  "cluster.auto.refresh": "Auto-refresh:",
  "cluster.cancelling.active.job.for.name": "Cancelling active job for \"{name}\"...",
  "cluster.choice.existing": "Create on existing nodes",
  "cluster.choice.existing.hint": "Bootstrap Kubernetes on VMs you already have",
  "cluster.choice.hint": "Two paths to a running cluster. Choose wisely — you can still change your mind in the form.",
  "cluster.choice.scratch": "Create from scratch",
  "cluster.choice.scratch.hint": "A drydock creates fresh VMs for you",
  "cluster.choice.title": "Wake up, operator...",
  "cluster.choice.title.default": "How do you want to create the cluster?",
  "cluster.clean.kubernetes.cluster": "Clean Kubernetes Cluster",
  "cluster.clean.nodes": "Clean Nodes",
  "cluster.cleaning.kubernetes.on.name": "Cleaning Kubernetes on \"{name}\"...",
  "cluster.cluster.imported.successfully.name": "Cluster \"{name}\" imported successfully",
  "cluster.cluster.is.inspection.unavailable.status": "Cluster is {status} - inspection unavailable",
  "cluster.cluster.name.is.required": "Cluster Name is required",
  "cluster.cluster.registered.name": "Cluster \"{name}\" registered",
  "cluster.cluster.settings.saved": "Cluster settings saved",
  "cluster.cluster.with.this.name.already.exists": "Cluster with this name already exists",
  "cluster.completed": "Completed",
  "cluster.connect.oidc": "Connect via OIDC",
  "cluster.deploy.cluster": "Deploy Cluster",
  "cluster.deployment.started.for.name": "Deployment started for \"{name}\"",
  "cluster.destroy.all.vms.and.unregister.cluster.name": "Destroy all VMs and unregister cluster \"{name}\"? This action cannot be undone.",
  "cluster.destroy.clean.nodes.first": "Clean nodes first (kubeadm reset, optional)",
  "cluster.destroy.cluster": "Destroy Cluster",
  "cluster.destroying.cluster.name": "Destroying cluster \"{name}\"...",
  "cluster.disk.layout": "Layout",
  "cluster.disk.layout.custom": "Custom mount",
  "cluster.disk.layout.default": "Default (grow /)",
  "cluster.disk.manager": "Disk manager",
  "cluster.disk.manager.lvm": "LVM",
  "cluster.disk.manager.parted": "parted",
  "cluster.disk.mountpoint.add": "Add mount point",
  "cluster.disk.mountpoint.duplicate": "Duplicate mount point {path}",
  "cluster.disk.mountpoint.invalid": "Mount point must be an absolute path other than /",
  "cluster.disk.mountpoint.remove": "Remove mount point",
  "cluster.disk.mountpoint.required": "Specify a mount point for custom-layout disks",
  "cluster.disk.mountpoints": "Mount points",
  "cluster.dns.button": "DNS",
  "cluster.dns.domain": "DNS domain",
  "cluster.dns.domain.hint": "Registers this cluster in that DNS zone; leave empty to group it as external.",
  "cluster.dns.domain.optional": "DNS domain (optional)",
  "cluster.dns.ingress": "Ingress address",
  "cluster.dns.ingress.hint": "Address app ingress hosts resolve to; empty auto-detects the ingress controller LoadBalancer, then the control VIP.",
  "cluster.dns.saved": "DNS settings saved",
  "cluster.dns.title": "DNS settings",
  "cluster.drydock.hint": "Dynamic fields of this cluster's drydock, as set at creation. Changes apply to future deploy/add-node operations; secret values are write-only (leave blank to keep the stored one).",
  "cluster.drydock.missing": "The {platform} drydock plugin is not installed on this server, so its connection/additional fields are unavailable here.",
  "cluster.drydock.settings": "Drydock settings",
  "cluster.drydock.template": "VM template",
  "cluster.drydock.templateHint": "Template/image used for new VMs from this cluster (all node pools).",
  "cluster.drydock.templateMixed": "Node pools currently use different templates — saving applies this one to all pools.",
  "cluster.existing.node.ip": "IP address",
  "cluster.existing.node.name": "Node name (optional)",
  "cluster.existing.nodes": "Existing nodes",
  "cluster.existing.nodes.duplicate.ip": "Duplicate IP addresses are not allowed",
  "cluster.existing.nodes.ip.required": "Enter an IP address for every existing node",
  "cluster.existing.nodes.need.cp": "Existing-VM deploy needs at least one control-plane node",
  "cluster.existing.vms.hint": "Skip VM creation: HarborMaster bootstraps Kubernetes on nodes you already have (SSH access required).",
  "cluster.existing.vms.use": "Deploy on existing VMs",
  "cluster.failed": "Failed",
  "cluster.filter.all.domains": "All domains",
  "cluster.filter.all.statuses": "All statuses",
  "cluster.healthy": "Healthy",
  "cluster.idle": "Idle",
  "cluster.inspect": "Inspect",
  "cluster.install.apps.hint": "Installed once the cluster is up (requires apps:install). A blueprint's apps are preselected - add or remove any before deploying.",
  "cluster.install.apps.title": "Apps to install after deploy",
  "cluster.k8s.resources.crds": "K8s Resources & CRDs",
  "cluster.kubernetes.version": "Kubernetes version",
  "cluster.loaded.ssh.key.name": "Loaded SSH key \"{name}\"",
  "cluster.logs": "Logs",
  "cluster.nodes.compute": "Nodes & Compute",
  "cluster.oidc.apply.note": "OIDC settings take effect on the next deploy / Apply & Re-deploy (kubeadm init), not on a running apiserver.",
  "cluster.oidc.broker.hint": "Complete the sign-in in the opened tab; the cluster connects automatically afterwards.",
  "cluster.oidc.ca": "CA certificate (PEM, optional)",
  "cluster.oidc.client.id": "Client ID",
  "cluster.oidc.connected": "Cluster {name} connected via OIDC",
  "cluster.oidc.description": "Register an existing cluster whose API server trusts an OIDC issuer. HarborMaster brokers the login and refreshes tokens via its credential helper (exec plugin).",
  "cluster.oidc.domain.hint": "defaults to the issuer host",
  "cluster.oidc.enable": "Enable OIDC for the cluster API",
  "cluster.oidc.groups.claim": "Groups claim",
  "cluster.oidc.insecure": "Skip TLS verification (insecure)",
  "cluster.oidc.issuer": "OIDC issuer URL",
  "cluster.oidc.issuer.url": "Issuer URL",
  "cluster.oidc.provider": "OIDC provider app",
  "cluster.oidc.provider.none": "Custom (manual values)",
  "cluster.oidc.section": "Cluster OIDC authentication",
  "cluster.oidc.section.hint": "Let users sign in to this cluster's API with OIDC tokens from an issuer (Keycloak, Dex, Entra ID, \u2026). Applied at kubeadm init; HarborMaster keeps using the admin kubeconfig.",
  "cluster.oidc.server": "API server URL",
  "cluster.oidc.submit": "Connect",
  "cluster.oidc.title": "Connect cluster via OIDC",
  "cluster.oidc.username.claim": "Username claim",
  "cluster.overview.health": "Overview & Health",
  "cluster.platform.pod.cidr": "Platform & Pod CIDR",
  "cluster.power.off.all.vms.in.cluster.name": "Power off all VMs in cluster \"{name}\"?",
  "cluster.power.on.all.stopped.vms.in.name": "Power on all stopped VMs in cluster \"{name}\"?",
  "cluster.provision.vms.and.bootstrap.kubernetes.for.name": "Provision VMs and bootstrap Kubernetes for \"{name}\"?",
  "cluster.reboot.all.vms.in.cluster.name": "Reboot all VMs in cluster \"{name}\"?",
  "cluster.reboot.cluster": "Reboot Cluster",
  "cluster.rebooting.vms.for.name": "Rebooting VMs for \"{name}\"...",
  "cluster.remove": "Remove",
  "cluster.remove.external.cluster": "Remove External Cluster",
  "cluster.remove.from.harbormaster.your.external.cluster.name": "Remove \"{name}\" from HarborMaster? Your external cluster will not be modified.",
  "cluster.removed.external.cluster.name": "Removed external cluster \"{name}\"",
  "cluster.reset.kubeadm.and.wipe.kubernetes.from.name": "Reset kubeadm and wipe Kubernetes from nodes in \"{name}\"? Virtual machines will remain running.",
  "cluster.running.percent": "Running • {percent}%",
  "cluster.saving": "Saving...",
  "cluster.search.clear.filters": "Clear filters",
  "cluster.search.no.matches": "No clusters match your filters.",
  "cluster.search.placeholder": "Search clusters…",
  "cluster.start.cluster": "Start Cluster",
  "cluster.start.deploy": "Start Deploy",
  "cluster.starting.vms.for.name": "Starting VMs for \"{name}\"...",
  "cluster.stop.cluster": "Stop Cluster",
  "cluster.stopping.vms.for.name": "Stopping VMs for \"{name}\"...",
  "cluster.vm.vcpus.gb.ram.gb.disk.count.vmPlural": "{count} VM{vmPlural} • {cpu} vCPUs • {ram} GB RAM • {disk} GB Disk{diskPlural}",
  "cluster.vulnerabilities": "Vulnerabilities",
  "cluster.webhook.apply.note": "Webhook settings take effect on the next deploy / Apply & Re-deploy (kubeadm init). The shared secret is generated once and never shown.",
  "cluster.webhook.ca": "Webhook server CA certificate (PEM, optional)",
  "cluster.webhook.enable": "Enable webhook authentication for the cluster API",
  "cluster.webhook.insecure": "Skip webhook TLS verification (insecure)",
  "cluster.webhook.kubeconfig": "Webhook kubeconfig (24h token)",
  "cluster.webhook.kubeconfig.downloaded": "Webhook kubeconfig downloaded (token valid 24h)",
  "cluster.webhook.section": "Webhook token authentication",
  "cluster.webhook.section.hint": "Let HarborMaster itself validate cluster API tokens (TokenReview webhook): any HarborMaster identity (local, managed, LDAP, OIDC) can sign in to this cluster. A per-cluster shared secret is generated automatically at deploy.",
  "cluster.webhook.url": "TokenReview endpoint URL",
  "common.1.save.config": "1. Save Config",
  "common.2.check.vms": "2. Check VMs",
  "common.2.create.vm": "2. Create VM",
  "common.2.drain.node": "2. Drain Node",
  "common.2.reset.control.plane": "2. Reset Control Plane",
  "common.2.reset.old.k8s": "2. Reset Old K8s",
  "common.2.stop.nodes": "2. Stop Nodes",
  "common.3.delete.vm": "3. Delete VM",
  "common.3.delete.vms": "3. Delete VMs",
  "common.3.install.packages": "3. Install Packages",
  "common.3.power.off.nodes": "3. Power Off Nodes",
  "common.3.power.on.nodes": "3. Power On Nodes",
  "common.3.reset.workers": "3. Reset Workers",
  "common.3.resolve.ip": "3. Resolve IP",
  "common.4.cleanup.state": "4. Cleanup State",
  "common.4.flush.cni.rules": "4. Flush CNI & Rules",
  "common.4.join.cluster": "4. Join Cluster",
  "common.4.sync.status": "4. Sync Status",
  "common.5.cleaned": "5. Cleaned",
  "common.5.destroyed": "5. Destroyed",
  "common.5.removed": "5. Removed",
  "common.5.stopped": "5. Stopped",
  "common.about": "About",
  "common.about.harbormaster": "About HarborMaster",
  "common.add": "Add",
  "common.add.cluster": "Add Cluster",
  "common.add.cluster.2": "Add Cluster",
  "common.add.disk": "Add Disk",
  "common.add.external.kubernetes.cluster": "Add External Kubernetes Cluster",
  "common.add.node": "add-node",
  "common.all": "All",
  "common.allocated.compute": "Allocated Compute",
  "common.app.catalog.dependencies": "App Catalog & Dependencies",
  "common.application.workloads": "Application Workloads",
  "common.applications.add.ons": "Applications & Add-ons",
  "common.apps": "Apps",
  "common.auth.rbac": "Auth & RBAC",
  "common.authentication.roles": "Authentication & Groups",
  "common.auto.detect.path.then.download.cache": "Auto-detect: PATH, then download cache",
  "common.base.template": "Base Template",
  "common.browse.apps": "Browse Apps",
  "common.bulk.node.actions": "Bulk node actions",
  "common.cancel": "Cancel",
  "common.cancelled": "cancelled",
  "common.capacity.live": "Capacity (live)",
  "common.clean": "clean",
  "common.cleaned": "cleaned",
  "common.close": "Close",
  "common.cluster.bootstrapping": "Cluster Bootstrapping",
  "common.cluster.display.name": "Cluster Display Name",
  "common.cluster.domain": "Cluster Domain",
  "common.cluster.domain.hint": "Pick an existing domain or type a new one.",
  "common.cluster.identity": "CLUSTER IDENTITY",
  "common.cluster.inspector.app.catalog": "Cluster Inspector & App Catalog",
  "common.cluster.name": "Cluster Name",
  "common.cluster.network.configuration": "Cluster & Network Configuration",
  "common.cni.network.plugin": "CNI Network Plugin",
  "common.completed": "completed",
  "common.control.plane.pool": "Control Plane Pool",
  "common.control.vip": "Control VIP",
  "common.control.vip.cidr": "Control VIP / CIDR",
  "common.create.cluster": "Create Cluster",
  "common.create.register.new.cluster": "Create & Register New Cluster",
  "common.cri.container.runtime": "Container Runtime (CRI)",
  "common.csi.none": "None",
  "common.csi.storage.driver": "Storage (CSI)",
  "common.csi.values.yaml": "Values override (YAML)",
  "common.custom.cni.manifest.url.or.inline": "Custom CNI Manifest URL or Inline YAML",
  "common.custom.manifest.url.yaml": "Custom Manifest (URL / YAML)",
  "common.degraded": "degraded",
  "common.deploy": "deploy",
  "common.derived.scheme.host.auth.callback": "Derived: <scheme>://<host>/auth/callback",
  "common.destroy": "destroy",
  "common.destroying": "destroying",
  "common.domain": "Domain",
  "common.download.log": "Download Log",
  "common.downloads.the.latest.fairwinds.pluto.release": "Downloads the latest Fairwinds Pluto release (SHA-256 verified) into <data-dir>/tools/pluto on the first scan. The HARBORMASTER_PLUTO_NO_DOWNLOAD environment variable always disables this.",
  "common.downloads.the.latest.trivy.release.sha": "Downloads the latest Trivy release (SHA-256 verified) into <data-dir>/tools/trivy on the first scan. The HARBORMASTER_TRIVY_NO_DOWNLOAD environment variable always disables this.",
  "common.drydock.connection.settings": "DRYDOCK & CONNECTION SETTINGS",
  "common.drydock.platform": "Drydock Platform",
  "common.drydock.plugin": "Drydock plugin",
  "common.drydocks": "Drydocks",
  "common.drydocks.external.clusters": "Drydocks & External Clusters",
  "common.failed": "failed",
  "common.field.hint": "Field help",
  "common.filter.by.cluster": "Filter by cluster…",
  "common.filter.by.domain": "Filter by domain...",
  "common.filter.by.user": "Filter by user…",
  "common.force.recreate.existing.vms": "Force Recreate Existing VMs",
  "common.hide": "Hide",
  "common.how.it.works": "How it works",
  "common.idle": "idle",
  "common.info": "Info",
  "common.install": "install",
  "common.installation": "Installation",
  "common.k8s.upgrade": "k8s-upgrade",
  "common.kubeconfig.2": "kubeconfig",
  "common.kubernetes.cluster": "Kubernetes cluster",
  "common.kubernetes.network.ssh": "KUBERNETES NETWORK & SSH",
  "common.kubernetes.version": "Kubernetes Version",
  "common.leave.empty.for.the.pool.default": "Leave empty for the pool default",
  "common.leave.redacted.value.to.keep.existing": "Leave redacted value to keep existing",
  "common.live.estimate": "Live Estimate",
  "common.load.balancer.pool": "Load Balancer Pool",
  "common.load.key.file": "Load Key File",
  "common.loading": "Loading...",
  "common.manifest.kustomize.apps": "Manifest & Kustomize Apps",
  "common.no.file.selected": "No file selected...",
  "common.no.permission": "You don't have permission to view this page. Ask an administrator if you think this is an error.",
  "common.no.permission.title": "Access denied",
  "common.node.name": "Node Name",
  "common.node.pools.compute.sizing": "NODE POOLS COMPUTE SIZING",
  "common.nodes": "Nodes",
  "common.operator.2": "Operator",
  "common.optional.0.1.2": "Optional: 0 / 1 / 2",
  "common.or.paste.kubeconfig.yaml": "Or Paste Kubeconfig YAML",
  "common.password": "Password",
  "common.platform.k8s": "Platform & K8s",
  "common.plugins": "Plugins",
  "common.pod.cidr": "Pod CIDR",
  "common.pods": "Pods",
  "common.provisioning": "provisioning",
  "common.quorum": "Quorum: 1 / 3 / 5 / 7 / 9",
  "common.ram.mb": "RAM (MB)",
  "common.ready.2": "ready",
  "common.reboot": "reboot",
  "common.reconfiguring": "reconfiguring",
  "common.register.cluster": "Register Cluster",
  "common.registered": "registered",
  "common.registered.clusters": "Registered Clusters",
  "common.remove": "Remove",
  "common.remove.node": "remove-node",
  "common.reset.re.apply.configuration.to.cluster": "Reset & re-apply configuration to cluster nodes immediately",
  "common.resource.kind.built.in.crds": "Resource Kind (Built-in & CRDs)",
  "common.role": "Role",
  "common.running": "running",
  "common.search.object.name": "Search object name...",
  "common.select.all.nodes": "Select all nodes",
  "common.select.icon.png.jpg.svg": "Select icon.png / jpg / svg...",
  "common.select.readme.md": "Select README.md...",
  "common.self.hosted.kubernetes.cluster.manager": "Self-Hosted Kubernetes Cluster Manager",
  "common.server.logging": "Server & Logging",
  "common.settings": "Settings",
  "common.settings.categories": "Settings categories",
  "common.settings.plugins.themes": "Settings, Drydocks & Themes",
  "common.show": "Show",
  "common.sign.in": "Sign in",
  "common.sign.in.to.continue": "Sign in to continue.",
  "common.sign.in.with.sso": "Sign in with SSO",
  "common.sort": "Sort",
  "common.ssh.password": "SSH Password",
  "common.ssh.private.key": "SSH Private Key",
  "common.ssh.user": "SSH User",
  "common.start": "start",
  "common.stop": "stop",
  "common.stopped": "stopped",
  "common.the.requested.resource.or.page.does": "The requested resource or page does not exist or has been removed.",
  "common.total.cluster.footprint": "Total Cluster Footprint",
  "common.update.action": "update",
  "common.upload.install": "Upload & Install",
  "common.upload.kubeconfig.file": "Upload Kubeconfig File",
  "common.username.or.email": "Username or email",
  "common.users.groups": "Users & Groups",
  "common.vcpus": "vCPUs",
  "common.vms.infrastructure": "VMs & infrastructure",
  "common.vuln.scan": "vuln-scan",
  "common.worker.pool": "Worker Pool",
  "console.close": "Close console",
  "console.empty": "No commands yet — try \"harbormaster help\".",
  "console.hint": "Runs server-side as the harbormaster CLI with your credentials. Tab completes.",
  "console.pin": "Keep console open",
  "console.placeholder": "Type a harbormaster command, press Enter",
  "console.title": "Console",
  "console.unpin": "Unpin console",
  "docs.app.repositories": "App repositories",
  "docs.architecture": "Architecture",
  "docs.as-code.title": "HarborMaster-as-Code",
  "docs.auth.guide": "Authentication & groups",
  "docs.cli.title": "CLI reference",
  "docs.copied": "Copied!",
  "docs.copyLink": "Copy link",
  "docs.diagram.zoom.in": "Zoom in",
  "docs.diagram.zoom.out": "Zoom out",
  "docs.diagram.zoom.reset": "Reset zoom",
  "docs.gettingStarted": "Getting started",
  "docs.guides": "Guides",
  "docs.ha.title": "High availability & operations",
  "docs.next": "Next",
  "docs.noResults": "No documents match your search.",
  "docs.onThisPage": "On this page",
  "docs.openOnGitHub": "Open on GitHub",
  "docs.previous": "Previous",
  "docs.retry": "Retry",
  "docs.searchDocs": "Search documentation…",
  "docs.themes": "Themes",
  "docs.translations": "Translations",
  "domains.app": "Application",
  "domains.back": "All domains",
  "domains.chart": "Chart",
  "domains.cluster": "Cluster",
  "domains.clusters": "Clusters",
  "domains.create": "Create domain",
  "domains.created": "Domain {name} created",
  "domains.delete": "Delete domain",
  "domains.delete.confirm": "Delete managed domain {name}? Its DNS zone, records and address pools are removed too. Domains with clusters cannot be deleted.",
  "domains.deleted": "Domain {name} deleted",
  "domains.derived": "derived",
  "domains.description": "Clusters grouped by domain. Inspect a domain to see its clusters, installed applications, and the users who operate them.",
  "domains.description.label": "Description",
  "domains.dns.generated.records": "Generated",
  "domains.dns.manual.records": "Manual records",
  "domains.dns.primary.ns": "Primary NS",
  "domains.dns.ptr.zones": "DNS PTR Zones",
  "domains.dns.serial": "Serial",
  "domains.dns.zone": "Zone",
  "domains.dns.zones": "DNS Forward Zones",
  "domains.empty": "No domains yet \u2014 domains appear once clusters are registered or imported.",
  "domains.gateway": "Gateway",
  "domains.global": "global",
  "domains.groups.hint": "Identity-provider group names bound to this domain (Keycloak groups claim values or LDAP group CNs/DNs) - matching users count as members. Group mapping stays in Authentication & Groups.",
  "domains.groups.label": "IdP groups",
  "domains.inspected": "Inspect",
  "domains.inspection.errors": "Some clusters could not be inspected",
  "domains.installed.apps": "Installed applications",
  "domains.jobs": "Jobs",
  "domains.kind": "Kind",
  "domains.last.active": "Last active",
  "domains.local.groups.hint": "HarborMaster groups (Users & Groups) whose managed members belong to this domain.",
  "domains.local.groups.label": "Local groups",
  "domains.managed": "Managed",
  "domains.mapped.groups": "Mapped groups",
  "domains.members": "Domain members",
  "domains.name": "Domain name",
  "domains.namespace": "Namespace",
  "domains.networks": "Networks",
  "domains.new": "New domain",
  "domains.no.apps": "No installed applications found.",
  "domains.no.dns.ptr.zones": "No PTR zones for this domain.",
  "domains.no.dns.zones": "No DNS zones for this domain.",
  "domains.no.networks": "No address pools apply to this domain.",
  "domains.no.users": "No job history recorded for this domain yet.",
  "domains.nodes": "Nodes",
  "domains.operating.users": "Users operating this domain (from job history)",
  "domains.scope": "Scope",
  "domains.scoped": "domain",
  "domains.settings.button": "Settings",
  "domains.settings.save": "Save settings",
  "domains.settings.saved": "Domain {name} settings saved",
  "domains.settings.title": "Domain settings",
  "domains.status": "Status",
  "domains.title": "Domains",
  "domains.users.empty": "No managed users yet — create users in Settings → Users & Groups first.",
  "domains.users.hint": "Managed users assigned to this domain. Shown in their user info; membership alone grants no extra permissions.",
  "domains.users.label": "Users",
  "domains.version": "Version",
  "drydocks.compiled.plugin.binary": "Compiled Plugin Binary (.hdp / .hbp / .exe) *",
  "drydocks.documentation.file.readme.md.optional": "Documentation File (README.md, optional)",
  "drydocks.drydock.plugin.installed.successfully": "Drydock plugin installed successfully",
  "drydocks.drydock.removed.name": "Drydock \"{name}\" removed",
  "drydocks.failed.to.remove.drydock": "Failed to remove drydock",
  "drydocks.fields.additional": "Additional",
  "drydocks.fields.connection": "Connection",
  "drydocks.fields.count": "{count} fields",
  "drydocks.fields.default": "Default",
  "drydocks.fields.noFields": "This plugin declares no fields.",
  "drydocks.fields.options": "Options",
  "drydocks.fields.perNode": "Per-node",
  "drydocks.fields.placeholder": "Placeholder",
  "drydocks.fields.required": "Required",
  "drydocks.fields.settings": "Settings",
  "drydocks.fields.showDetails": "Show field details",
  "drydocks.fields.title": "Plugin fields",
  "drydocks.filterWithPerNode": "With per-node fields",
  "drydocks.filterWithReadme": "With README",
  "drydocks.filterWithSettings": "With settings",
  "drydocks.install.drydock": "Install Drydock",
  "drydocks.install.drydock.plugin": "Install Drydock Plugin",
  "drydocks.install.name.placeholder": "e.g. vmware-workstation or proxmox",
  "drydocks.installed.drydock.plugins": "Installed Drydock Plugins",
  "drydocks.noResults": "No plugins match your search.",
  "drydocks.plugin.name.optional.defaults.to.filename": "Plugin Name (optional, defaults to filename)",
  "drydocks.searchPlugins": "Search plugins…",
  "drydocks.subtitle": "Installed drydock plugins for the current platform — connection, additional, per-node and operator settings schemas.",
  "error.boundary.reload": "Reload",
  "error.boundary.retry": "Try again",
  "error.boundary.title": "Something went wrong",
  "inspector.age": "Age",
  "inspector.all.kinds": "All kinds",
  "inspector.are.you.sure.you.want.to.label.cluster": "Are you sure you want to delete \"{label}\" from cluster \"{cluster}\"?",
  "inspector.cluster.cpu.usage": "Cluster CPU Usage",
  "inspector.cluster.memory.usage": "Cluster Memory Usage",
  "inspector.custom.resource.definitions.crds": "Custom Resource Definitions (CRDs)",
  "inspector.delete.kind": "Delete {kind}",
  "inspector.delete.resource": "Delete Resource",
  "inspector.delete.selected.action": "Delete selected ({count})",
  "inspector.delete.selected.confirm": "Delete {count} selected objects in {cluster}? This cannot be undone.",
  "inspector.delete.selected.title": "Delete {count} objects",
  "inspector.deleted.count": "{count} objects deleted",
  "inspector.deleted.kind.name": "{kind} \"{name}\" deleted",
  "inspector.discovered.kinds.core.crds": "Discovered Kinds (Core + CRDs)",
  "inspector.failed.to.delete.kind": "Failed to delete {kind}",
  "inspector.failed.to.update.resource": "Failed to update resource",
  "inspector.filter.by.name": "Filter by Name",
  "inspector.kind": "Kind",
  "inspector.loading.kind": "Loading {kind}...",
  "inspector.loading.resources": "Loading resources...",
  "inspector.name": "Name",
  "inspector.namespaces": "Namespaces",
  "inspector.save.changes": "Save Changes",
  "inspector.select.all": "Select all objects",
  "inspector.status.summary": "Status / Summary",
  "inspector.updated.kind.name": "{kind} \"{name}\" updated",
  "jobs.action": "Action",
  "jobs.all.results": "All results",
  "jobs.cancelled": "Cancelled",
  "jobs.close": "Close",
  "jobs.cluster": "Cluster",
  "jobs.copied": "Copied",
  "jobs.copy.logs": "Copy logs",
  "jobs.disabled": "Disabled",
  "jobs.display.name": "Display name",
  "jobs.domain": "Domain",
  "jobs.duration": "Duration",
  "jobs.email": "Email",
  "jobs.error": "Error",
  "jobs.export.csv": "Export CSV",
  "jobs.export.json": "Export JSON",
  "jobs.failed.to.load.jobs": "Failed to load jobs",
  "jobs.finished": "Finished",
  "jobs.from": "From",
  "jobs.groups": "Groups",
  "jobs.history.of.cluster.workflows.and.app": "History of cluster workflows and app installs run through HarborMaster. Visibility is group-based: you see jobs you ran and jobs run by members of your groups (privileged groups see everything).",
  "jobs.job.id": "Job ID",
  "jobs.job.log": "Job log",
  "jobs.jobs": "Jobs",
  "jobs.loading.jobs": "Loading jobs…",
  "jobs.no.directory.record.available.external.identity": "No directory record available (external identity or missing permission).",
  "jobs.no.jobs.found": "No jobs found.",
  "jobs.no.logs.recorded": "No logs recorded.",
  "jobs.page.of.jobs.page.totalPages.count": "Page {page} of {totalPages} · {count} jobs",
  "jobs.per.page": "Per page",
  "jobs.permissions": "Permissions",
  "jobs.provider": "Provider",
  "jobs.refresh": "Refresh",
  "jobs.result": "Result",
  "jobs.running": "Running",
  "jobs.started": "Started",
  "jobs.subject": "Subject",
  "jobs.to": "To",
  "jobs.user": "User",
  "jobs.user.information": "User information",
  "jobs.username": "Username",
  "jobs.view.job.log": "View job log",
  "jobs.view.user.information": "View user information",
  "logs.apps": "Apps operations",
  "logs.close.tab": "Close log tab",
  "logs.cluster.operations": "Cluster operations",
  "logs.no.app.logs": "No app activity yet - install, update or uninstall an app and its log tab appears here.",
  "logs.no.cluster.logs": "No cluster operations yet - deploy, power or destroy a cluster and its log tab appears here.",
  "monitoring.byDomain": "Clusters by domain",
  "monitoring.byPlatform": "Clusters by platform",
  "monitoring.byStatus": "Clusters by status",
  "monitoring.clustersTable": "Clusters in scope",
  "monitoring.col.cluster": "Cluster",
  "monitoring.col.cpu": "CPU",
  "monitoring.col.domain": "Domain",
  "monitoring.col.memory": "Memory",
  "monitoring.col.nodes": "Nodes",
  "monitoring.col.platform": "Platform",
  "monitoring.col.status": "Status",
  "monitoring.failed": "Failed to load monitoring data",
  "monitoring.jobsByStatus": "Job history by result",
  "monitoring.kpi.clusters": "Clusters",
  "monitoring.kpi.cpu": "CPU capacity",
  "monitoring.kpi.memory": "Memory capacity",
  "monitoring.kpi.nodes": "Nodes",
  "monitoring.kpi.runningJobs": "Running jobs",
  "monitoring.live": "Live",
  "monitoring.liveCpu": "Live CPU",
  "monitoring.liveMemory": "Live memory",
  "monitoring.livePods": "Pods",
  "monitoring.noLiveData": "No live metrics available for this cluster (apiserver unreachable or metrics-server not reporting).",
  "monitoring.nodesByRole": "Nodes by role",
  "monitoring.nodesLive": "Live nodes",
  "monitoring.range": "Time range",
  "monitoring.scope.cluster": "Cluster",
  "monitoring.scope.domain": "Domain",
  "monitoring.scope.whole": "Whole HarborMaster",
  "monitoring.select.cluster": "Select cluster",
  "monitoring.select.domain": "Select domain",
  "monitoring.subtitle": "Fleet resources and capacity across HarborMaster, a domain, or a single cluster. Data refreshes every 10 seconds.",
  "monitoring.title": "Monitoring",
  "monitoring.trend.capacity": "Capacity trend",
  "monitoring.trend.collecting": "Collecting samples — the trend appears after a few refreshes",
  "monitoring.trend.utilization": "Live utilization trend",
  "networks.dns.adminEmail": "Admin email",
  "networks.dns.back": "All zones",
  "networks.dns.delete.selected": "Delete selected",
  "networks.dns.entries": "Zone entries",
  "networks.dns.entries.hint": "generated, derived from clusters and apps, and manual",
  "networks.dns.expire": "Expire (s)",
  "networks.dns.export": "Export zone file",
  "networks.dns.flags": "Flags",
  "networks.dns.hint": "Authoritative zones per domain with generated and manual records, reverse zones, and the ExternalDNS webhook.",
  "networks.dns.ingress.running": "Ingress relay listening on {addr}",
  "networks.dns.minimum": "Minimum TTL (s)",
  "networks.dns.name": "Name",
  "networks.dns.open": "Open",
  "networks.dns.port": "Port",
  "networks.dns.primaryNs": "Primary NS",
  "networks.dns.priority": "Priority",
  "networks.dns.record.add": "Add record",
  "networks.dns.record.delete": "Delete record",
  "networks.dns.record.deleted": "Record deleted",
  "networks.dns.record.edit": "Edit record",
  "networks.dns.record.saved": "Record saved",
  "networks.dns.records": "Manual records",
  "networks.dns.records.deleted": "Records deleted",
  "networks.dns.records.empty": "No manual records in this zone.",
  "networks.dns.records.hint": "stored entries you edit here; derived records are read-only",
  "networks.dns.refresh": "Refresh (s)",
  "networks.dns.retry": "Retry (s)",
  "networks.dns.search": "Search zones...",
  "networks.dns.select.all": "Select all",
  "networks.dns.server.off": "DNS server is not running - records are still managed and exportable.",
  "networks.dns.server.off.hint": "Start it with --dns-addr (or the env var), then delegate the zones from your main DNS:",
  "networks.dns.server.running": "DNS server is listening on {addr}",
  "networks.dns.server.running.hint": "Authoritative for the zones below; other queries are forwarded for allow-listed clients.",
  "networks.dns.soa": "SOA parameters",
  "networks.dns.source": "Source",
  "networks.dns.tag": "Tag",
  "networks.dns.ttl": "TTL",
  "networks.dns.type": "Type",
  "networks.dns.value": "Value",
  "networks.dns.weight": "Weight",
  "networks.dns.zone.add": "Add zone",
  "networks.dns.zone.created": "Zone {name} created",
  "networks.dns.zone.delete": "Delete zone",
  "networks.dns.zone.delete.confirm": "Delete zone {name}? Its manual records are removed too.",
  "networks.dns.zone.deleted": "Zone {name} deleted",
  "networks.dns.zone.domain": "Domain",
  "networks.dns.zone.ptr": "Create PTR records for this zone",
  "networks.dns.zone.saved": "Zone saved",
  "networks.dns.zone.type.forward": "Forward",
  "networks.dns.zone.type.ptr": "PTR",
  "networks.dns.zones": "Zones",
  "networks.dns.zones.empty": "No DNS zones yet.",
  "networks.noResults": "Nothing matches your search.",
  "networks.pool.add": "Add pool",
  "networks.pool.address": "Address",
  "networks.pool.addresses": "Used addresses",
  "networks.pool.back": "All pools",
  "networks.pool.capacity": "Capacity",
  "networks.pool.cidr": "CIDR",
  "networks.pool.cluster": "Cluster",
  "networks.pool.created": "Pool created",
  "networks.pool.delete": "Delete pool",
  "networks.pool.delete.confirm": "Delete pool \"{name}\"? Addresses still used by clusters block deletion.",
  "networks.pool.deleted": "Pool deleted",
  "networks.pool.dns": "DNS servers",
  "networks.pool.domain": "Domain",
  "networks.pool.edit": "Edit pool",
  "networks.pool.excluded": "Excluded addresses",
  "networks.pool.free": "Free",
  "networks.pool.gateway": "Gateway",
  "networks.pool.global": "Global",
  "networks.pool.global.placeholder": "empty = global",
  "networks.pool.inspect.empty": "No addresses from this pool are in use.",
  "networks.pool.name": "Name",
  "networks.pool.next": "Next free",
  "networks.pool.open": "Open",
  "networks.pool.purpose": "Purpose",
  "networks.pool.range": "Allocation range",
  "networks.pool.range.placeholder": "10.0.0.10-10.0.0.100",
  "networks.pool.saved": "Pool saved",
  "networks.pool.used": "Used",
  "networks.pool.vlan": "VLAN",
  "networks.pools.empty": "No address pools yet.",
  "networks.pools.hint": "Underlay address pools clusters take VIPs and node addresses from.",
  "networks.pools.search": "Search pools...",
  "networks.save": "Save",
  "networks.settings.autoZones": "Create zones with domains",
  "networks.settings.autoZones.hint": "Creating a domain also creates its DNS zone (clusters always ensure their cluster domain zone).",
  "networks.settings.dns": "Run DNS server",
  "networks.settings.dns.addr": "DNS listen address",
  "networks.settings.dns.hint": "Serves the managed zones and forwards other queries for allow-listed clients. Applies immediately, no restart.",
  "networks.settings.externalDnsToken": "ExternalDNS webhook token",
  "networks.settings.externalDnsToken.hint": "Authorizes ExternalDNS at /api/webhook/externaldns/<token>. Empty disables the webhook.",
  "networks.settings.externalDnsToken.pick": "Use a Quartermaster credential",
  "networks.settings.externalDnsToken.placeholder": "token, or qm:<quartermaster-id>",
  "networks.settings.ptr": "Create PTR records",
  "networks.settings.ptr.hint": "Generate reverse (in-addr.arpa / ip6.arpa) zones for pool addresses.",
  "networks.subtitle": "Manage underlay address pools and the authoritative DNS zones of your fleet.",
  "networks.tab.dns": "DNS",
  "networks.tab.pools": "Address pools",
  "networks.title": "Networks",
  "nodes.add.baremetal": "Add bare-metal host",
  "nodes.add.network.interface": "Add network interface",
  "nodes.add.node": "Add Node",
  "nodes.add.node.2": "Add node",
  "nodes.add.node.3": "Add Node",
  "nodes.adding.node.watch.the.job.status.node.role": "Adding node \"{node}\" ({role})... watch the job status",
  "nodes.baremetal.added": "Bare-metal node {name} is being added",
  "nodes.baremetal.badge": "bare-metal",
  "nodes.baremetal.delete.title": "Remove node and clean the bare-metal host",
  "nodes.baremetal.description": "Join a free inventory host (managed in the inventory below on this tab) as a worker node. The host is renamed to its inventory hostname and kubeadm-joined over SSH. Bare-metal hosts are fixed capacity — the node autoscaler never adds or removes them.",
  "nodes.baremetal.none.free": "No free bare-metal hosts. Register one in the inventory below on this tab.",
  "nodes.baremetal.select": "Bare-metal host",
  "nodes.cluster.nodes": "Cluster Nodes",
  "nodes.completed.for.node.s.verb.count": "{verb} completed for {count} node(s)",
  "nodes.control.plane": "Control Plane",
  "nodes.cordon.selected": "Cordon Selected",
  "nodes.cordon.selected.nodes": "Cordon Selected Nodes",
  "nodes.cordoned": "Cordoned",
  "nodes.cpu.must.be.at.least.1": "CPU must be at least 1",
  "nodes.cpu.ram": "CPU / RAM",
  "nodes.cpu.vcpus": "CPU (vCPUs) *",
  "nodes.delete.node.vm": "Delete Node VM",
  "nodes.delete.node.vm.s.permanently.each.count.targets": "Delete {count} node VM(s) permanently (each will be drained first): {targets}?",
  "nodes.delete.selected.node.vms": "Delete Selected Node VMs",
  "nodes.delete.vm": "Delete VM",
  "nodes.delete.vm.the.node.will.be.node": "Delete VM \"{node}\"? The node will be drained and the virtual machine permanently deleted via the drydock plugin.",
  "nodes.delete.vms": "Delete VMs",
  "nodes.deleting.node.vm.s.watch.the.count": "Deleting {count} node VM(s)... watch the job status",
  "nodes.deleting.node.watch.the.job.status.node": "Deleting node \"{node}\"... watch the job status",
  "nodes.disks": "Disks",
  "nodes.drain.selected": "Drain Selected",
  "nodes.drain.selected.nodes": "Drain Selected Nodes",
  "nodes.drained": "Drained",
  "nodes.execute.on.node.action.node": "Execute \"{action}\" on node \"{node}\"?",
  "nodes.failed.on.node.message": "Failed on {node}: {message}",
  "nodes.failed.to.add.node": "Failed to add node",
  "nodes.failed.to.delete.node": "Failed to delete node",
  "nodes.failed.to.delete.nodes": "Failed to delete nodes",
  "nodes.failed.to.node.action": "Failed to {action} node",
  "nodes.internal.ip": "Internal IP",
  "nodes.kubelet": "Kubelet",
  "nodes.load.balancer": "Load Balancer",
  "nodes.loading.nodes": "Loading nodes...",
  "nodes.network.interface": "Network interface",
  "nodes.network.ip": "IP address",
  "nodes.node.action.action": "Node Action: {action}",
  "nodes.node.completed.node.action": "Node \"{node}\" {action} completed",
  "nodes.node.role": "Node Role *",
  "nodes.ram.mb": "RAM (MB) *",
  "nodes.ram.must.be.at.least.256": "RAM must be at least 256 MB",
  "nodes.remove.network": "Remove network interface",
  "nodes.remove.selected": "Remove Selected",
  "nodes.run.action": "Run {action}",
  "nodes.selected.node.s.verb.count.targets": "{verb} {count} selected node(s): {targets}?",
  "nodes.ssh.hint": "Per-node SSH credentials override the cluster SSH credentials; leave empty to inherit them.",
  "nodes.ssh.source.node": "Node SSH configuration",
  "nodes.template.optional": "Template (optional)",
  "nodes.total.cpu.capacity": "Total CPU Capacity",
  "nodes.total.crds.count.crds": "{count} total ({crds} CRDs)",
  "nodes.total.memory.capacity": "Total Memory Capacity",
  "nodes.uncordon.selected": "Uncordon Selected",
  "nodes.uncordon.selected.nodes": "Uncordon Selected Nodes",
  "nodes.uncordoned": "Uncordoned",
  "nodes.unknown": "unknown",
  "nodes.worker": "Worker",
  "pools.networks": "Networks",
  "quartermaster.create": "Add entry",
  "quartermaster.created": "Entry created",
  "quartermaster.delete": "Delete",
  "quartermaster.delete.confirm": "Delete entry {name}? SSH configs referencing it will stop working until updated.",
  "quartermaster.deleted": "Entry deleted",
  "quartermaster.description": "HarborMaster's encrypted credential vault for SSH passwords, private keys and other secrets. Values are write-only — they can never be read back.",
  "quartermaster.empty": "No entries yet.",
  "quartermaster.entries": "{count} entries",
  "quartermaster.expired": "Expired",
  "quartermaster.expires": "Expires",
  "quartermaster.expires.in.days": "Expires in {days} day(s)",
  "quartermaster.kind": "Kind",
  "quartermaster.kind.api-token": "API token",
  "quartermaster.kind.generic-secret": "Generic secret",
  "quartermaster.kind.ssh-password": "SSH password",
  "quartermaster.kind.ssh-private-key": "SSH private key",
  "quartermaster.last.used": "Last used",
  "quartermaster.manual": "Type manually",
  "quartermaster.metadata.rotate.after": "Rotate after (days)",
  "quartermaster.metadata.save": "Save metadata",
  "quartermaster.metadata.saved": "Credential metadata saved",
  "quartermaster.name": "Name",
  "quartermaster.pick": "Use entry from Quartermaster",
  "quartermaster.read.required": "You need the quartermaster:read permission to view Quartermaster.",
  "quartermaster.references.hide": "Hide references",
  "quartermaster.references.none": "Not referenced anywhere.",
  "quartermaster.references.show": "Show references",
  "quartermaster.rotate": "Rotate",
  "quartermaster.rotate.after.days": "Rotate after {days} day(s)",
  "quartermaster.rotated": "Entry rotated",
  "quartermaster.rotation.due": "Rotation due",
  "quartermaster.secret": "Secret",
  "quartermaster.system": "System",
  "quartermaster.title": "Quartermaster",
  "quartermaster.updated": "Updated",
  "resources.filterKinds": "Filter kinds…",
  "resources.group.access": "Access Control",
  "resources.group.cluster": "Cluster",
  "resources.group.config": "Configuration",
  "resources.group.custom": "Custom Resources",
  "resources.group.networking": "Networking",
  "resources.group.other": "Other Resources",
  "resources.group.storage": "Storage",
  "resources.group.workloads": "Workloads",
  "resources.refresh": "Refresh",
  "settings.1.hour": "1 hour",
  "settings.30.minutes": "30 minutes",
  "settings.add.group": "Add group",
  "settings.add.repository": "Add repository",
  "settings.add.user": "Add user",
  "settings.api.tokens": "API tokens",
  "settings.api.tokens.for.name": "API tokens for \"{name}\"",
  "settings.app.catalog": "App Catalog",
  "settings.app.repo.add": "Add repository",
  "settings.app.repo.apps": "{count} apps",
  "settings.app.repo.branch": "Branch (optional)",
  "settings.app.repo.last.synced": "Last synced",
  "settings.app.repo.name": "Name (optional)",
  "settings.app.repo.path": "Path in repository",
  "settings.app.repo.remove": "Remove repository",
  "settings.app.repo.source": "Source (git URL or local path)",
  "settings.app.repo.state.error": "Error",
  "settings.app.repo.state.ok": "Synced",
  "settings.app.repo.state.pending": "Not synced",
  "settings.app.repo.sync": "Sync repositories",
  "settings.app.repo.synced": "Repositories synced",
  "settings.app.repositories": "App repositories",
  "settings.app.repositories.hint": "Additional catalog sources. Source is a git URL (cloned into the data dir) or a local directory; Path is the subdirectory inside it that contains apps (each app a directory with app.yaml). Save settings, then Sync. Repository apps are read-only in the catalog.",
  "settings.applied.to.new.deploys.when.the": "Applied to new deploys when the cluster doesn't specify one.",
  "settings.applies.immediately": "Applies immediately.",
  "settings.applies.to.oidc.ldap.users.whose": "Applies to OIDC/LDAP users whose groups map to no local group.",
  "settings.apply.new.settings": "Apply New Settings",
  "settings.auth.roles.summary.body": "Built-in groups: admin (all permissions), operator (day-2 operations — deploy, power, nodes, apps, resources — but not kubeconfig download, plugin management, global settings, or shutdown), user (read-only), network-admin (address pools, DNS and domain records) and developer (app installs and cluster inspection). Identity-provider (OIDC/LDAP) groups are mapped onto HarborMaster groups in the Group mapping section below: mapped users inherit that group's permissions. The bearer token group applies to the static API token (that group needs the api:access permission), and the default group applies to OIDC/LDAP users whose groups map to no local group.",
  "settings.auth.roles.summary.title": "How groups are resolved",
  "settings.auto.download.pluto.when.missing": "Auto-download Pluto when missing",
  "settings.auto.download.trivy.when.missing": "Auto-download Trivy when missing",
  "settings.barrelmen": "Barrelmen",
  "settings.barrelmen.addRule": "Add rule",
  "settings.barrelmen.allEvents": "All events",
  "settings.barrelmen.builtin": "Built-in",
  "settings.barrelmen.clusters": "Clusters",
  "settings.barrelmen.clustersHint": "Cluster IDs or names, comma-separated; empty = all clusters.",
  "settings.barrelmen.event": "Event",
  "settings.barrelmen.hint": "When enabled, job and cluster events are dispatched to barrelman plugins (alert channels) whose rules match. The built-in log barrelman always works; plugin barrelmen need their connection fields below.",
  "settings.barrelmen.minSeverity": "Minimum severity",
  "settings.barrelmen.noRules": "No rules yet — no alerts will be delivered. Add a rule to route events to barrelmen.",
  "settings.barrelmen.removeRule": "Remove rule",
  "settings.barrelmen.ruleName": "Rule name",
  "settings.barrelmen.rules": "Routing rules",
  "settings.barrelmen.targets": "Targets",
  "settings.barrelmen.template": "Message template (Go template, optional)",
  "settings.barrelmen.templateHint": "Rendered against the alert before delivery and replaces the message body. Variables: .ID .Title .Body .Severity .Event .ClusterID .ClusterName .Domain .JobID .Action .Error .Timestamp .Labels (state, action, scope=global|domain|cluster, domain). Functions: upper, lower, title, trim, quote, join, default.",
  "settings.barrelmen.test": "Send test alert",
  "settings.barrelmen.testSent": "Test alert sent.",
  "settings.base.dn.hint": "DN where user searches start, e.g. ou=users,dc=example,dc=com.",
  "settings.base.dn.user.search": "Base DN (user search)",
  "settings.bearer.token.group": "Bearer token group",
  "settings.binary.resolved.hint": "Where the binary was found (configured path, system PATH, or the download cache); read-only.",
  "settings.bind.dn.optional": "Bind DN (optional)",
  "settings.bind.password.write.only": "Bind password (write-only)",
  "settings.bio": "Bio",
  "settings.built.in.and.custom.apps.with": "Built-in and custom apps with their types and default values. Per-install values are edited in each app's install dialog.",
  "settings.builtin.group.permissions.hint": "Builtin group: permissions come from the server preset and cannot be edited here.",
  "settings.by.repo.name.wins.over.the": "By repo name — wins over the catalog's bundled URL at install time (mirrors/proxies). Leave empty to use catalog defaults.",
  "settings.cancel": "Cancel",
  "settings.checks.github.releases.for.a.newer": "Checks GitHub releases for a newer HarborMaster version and shows a badge when one is available. Nothing is downloaded or applied automatically.",
  "settings.cli.connection.body": "Point the harbormaster CLI at this server once and switch between servers with `harbormaster config use-context`. Use a personal API token (Users) or the static HARBORMASTER_TOKEN bearer token. Flags and HARBORMASTER_SERVER / HARBORMASTER_TOKEN env still override the saved context.",
  "settings.cli.connection.title": "CLI connection (kubectl-style contexts)",
  "settings.client.id": "Client ID",
  "settings.client.id.hint": "Public OAuth2 client identifier registered with the provider (not a secret).",
  "settings.client.secret.write.only": "Client secret (write-only)",
  "settings.configuration": "Configuration",
  "settings.container.image.registry.mirror": "Container image registry mirror",
  "settings.created": "Created",
  "settings.custom.oidc.provider": "Custom OIDC provider",
  "settings.default.group.unmapped.users": "Default group (unmapped users)",
  "settings.default.kube.vip.image": "Default kube-vip image",
  "settings.delete.group": "Delete group",
  "settings.delete.group.members.will.lose.this.name": "Delete group \"{name}\"? Members will lose this membership and its permissions.",
  "settings.delete.selected.groups.confirm": "Delete {count} selected group(s)? Members will lose their memberships and permissions.",
  "settings.delete.selected.users.confirm": "Delete {count} selected user(s)? Their API tokens will be revoked.",
  "settings.delete.user": "Delete user",
  "settings.delete.user.their.api.tokens.will.name": "Delete user \"{name}\"? Their API tokens will be revoked.",
  "settings.deny.ldap.logins.whose.groups.map": "Deny LDAP logins whose groups map to no local group (and no default group).",
  "settings.deny.oidc.logins.whose.groups.map": "Deny OIDC logins whose groups map to no local group (and no default group).",
  "settings.description.optional": "Description (optional)",
  "settings.disabled.block.sign.in.and.tokens": "Disabled (block sign-in and tokens)",
  "settings.discovery.well.known.openid.configuration.is": "Discovery (.well-known/openid-configuration) is validated before saving.",
  "settings.download.latest.pluto": "Download latest Pluto",
  "settings.download.latest.trivy": "Download latest Trivy",
  "settings.downloading.pluto": "Downloading Pluto…",
  "settings.downloading.trivy": "Downloading Trivy…",
  "settings.e.g.select.account.login.consent": "e.g. select_account, login, consent, none.",
  "settings.edit": "Edit",
  "settings.email.attribute": "Email attribute",
  "settings.email.attribute.hint": "LDAP attribute holding the email address, usually mail.",
  "settings.email.optional": "Email (optional)",
  "settings.explicit.path.to.a.pluto.binary": "Explicit path to a pluto binary on the server host. Empty = auto-detect. Takes precedence over PATH and the download cache.",
  "settings.explicit.path.to.a.trivy.binary": "Explicit path to a trivy binary on the server host. Empty = auto-detect. Takes precedence over PATH and the download cache.",
  "settings.failed.to.delete.group": "Failed to delete group",
  "settings.failed.to.delete.user": "Failed to delete user",
  "settings.failed.to.load.users": "Failed to load users",
  "settings.failed.to.revoke.token": "Failed to revoke token",
  "settings.failed.to.save.group": "Failed to save group",
  "settings.failed.to.save.user": "Failed to save user",
  "settings.falls.back.to.email.then.name": "Falls back to email, then name, then subject.",
  "settings.fetches.the.newest.pluto.release.into": "Fetches the newest Pluto release into the download cache.",
  "settings.fetches.the.newest.trivy.release.into": "Fetches the newest Trivy release into the download cache.",
  "settings.file.path.or.database.url": "File path or database URL.",
  "settings.first.name": "First name",
  "settings.full.access": "Full access",
  "settings.group.attribute.on.user": "Group attribute (on user)",
  "settings.group.deleted": "Group deleted.",
  "settings.group.dns.or.names.both.the": "Group DNs or names; both the full DN and its CN map to groups below.",
  "settings.group.filter": "Group filter",
  "settings.group.mapping": "Group mapping (OIDC / LDAP → local)",
  "settings.group.mapping.add": "Add mapping",
  "settings.group.mapping.empty": "No mappings yet.",
  "settings.group.mapping.external": "Identity-provider group",
  "settings.group.mapping.hint": "Map identity-provider groups onto HarborMaster groups: mapped users inherit the local group's permissions.",
  "settings.group.mapping.local": "Local group",
  "settings.group.mapping.pick": "Pick a local group…",
  "settings.group.mapping.remove": "Remove mapping",
  "settings.group.memberships": "Group memberships",
  "settings.group.name": "Group name",
  "settings.group.name.attribute": "Group name attribute",
  "settings.group.name.attribute.hint": "LDAP attribute holding the group name, usually cn.",
  "settings.group.saved": "Group saved.",
  "settings.group.search.base.dn.optional": "Group search base DN (optional)",
  "settings.groups.claim.name": "Groups claim name",
  "settings.helm.repository.overrides": "Helm repository overrides",
  "settings.how.long.finished.job.records.are": "How long finished job records are kept in the store (0 = forever). Older records are pruned automatically.",
  "settings.id.token.userinfo.claim.carrying.group": "ID-token/userinfo claim carrying group names.",
  "settings.installed.drydock.binaries.and.the.connection": "Installed drydock binaries and the connection/additional fields they expose. Per-deployment drydock values are entered in the cluster deploy dialog; drydock settings below are server-wide and apply to every deployment.",
  "settings.issuer.url": "Issuer URL",
  "settings.job.history.retention.days": "Job history retention (days)",
  "settings.job.title": "Job title",
  "settings.lab.only.prefer.a.directory.certificate": "Lab only — prefer a directory certificate chained to a trusted CA.",
  "settings.lab.only.prefer.a.populated.known": "Lab only — prefer a populated known_hosts file.",
  "settings.last.login": "Last login",
  "settings.last.name": "Last name",
  "settings.last.used": "Last used",
  "settings.ldap.directory": "LDAP (Directory)",
  "settings.ldap.or.ldaps.comma.separate.multiples": "ldap:// or ldaps://; comma-separate multiples for failover. Reachability is verified before saving.",
  "settings.leave.empty.to.keep.current.password": "Leave empty to keep current password",
  "settings.loading.apps": "Loading apps…",
  "settings.loading.drydocks": "Loading drydocks…",
  "settings.loading.users": "Loading users…",
  "settings.log.level": "Log level",
  "settings.members": "members",
  "settings.metrics": "Metrics",
  "settings.metrics.enableExporter": "Enable Prometheus exporter",
  "settings.metrics.endpoint": "Endpoint",
  "settings.metrics.hint": "Serves GET /metrics in Prometheus text format (clusters, nodes, jobs, HTTP request metrics, process stats). Applies immediately; when off the endpoint answers 404.",
  "settings.metrics.historyDays": "Monitoring history (days)",
  "settings.metrics.historyDays.hint": "Server-side metric samples behind the Monitoring charts (one per cluster and minute); 0 disables it.",
  "settings.metrics.scrapeHint": "Scrape with any authenticated identity (session cookie or HARBORMASTER_TOKEN bearer token), e.g. Prometheus authorization credentials.",
  "settings.network.interface": "Network Interface",
  "settings.never.used": "Never used",
  "settings.new.password.optional": "New password (optional)",
  "settings.no.api.tokens.for.this.user": "No API tokens for this user yet.",
  "settings.no.apps.in.the.catalog": "No apps in the catalog.",
  "settings.no.drydock.plugins.installed.for.this": "No drydock plugins installed for this platform.",
  "settings.no.groups.yet.create.one.to": "No groups yet. Create one to organize users by permission.",
  "settings.no.managed.users.yet.create.one": "No managed users yet. Create one above.",
  "settings.no.pluto.binary.found.scans.will": "No Pluto binary found — scans will try to download it (if enabled) or fail with instructions.",
  "settings.no.trivy.binary.found.scans.will": "No Trivy binary found — scans will try to download it (if enabled) or fail with instructions.",
  "settings.node.autoscaler": "Node Autoscaler",
  "settings.non.loopback.binds.need.authentication.configured": "Non-loopback binds need authentication configured.",
  "settings.off": "Off",
  "settings.oidc.provider.sso": "OIDC Provider (SSO)",
  "settings.open.apps": "Open Apps",
  "settings.open.drydocks": "Open Drydocks",
  "settings.password": "Password",
  "settings.password.min.8.characters": "Password (min. 8 characters)",
  "settings.persisted.values.differ.from.the.running.items": "Persisted values differ from the running server; restart required for: {items}.",
  "settings.plugin.settings.name": "Drydock settings — {name}",
  "settings.pluto": "Pluto",
  "settings.pluto.binary.path": "Pluto binary path",
  "settings.pluto.downloaded.version": "Pluto {version} downloaded",
  "settings.pluto.found.source.path": "Pluto found ({source}) — {path}",
  "settings.pluto.version.source.path": "Pluto {version} ({source}) — {path}",
  "settings.prompt.parameter": "Prompt parameter",
  "settings.provider.preset": "Provider preset",
  "settings.redirect.url.optional": "Redirect URL (optional)",
  "settings.register.this.exact.uri.with.the": "Register this exact URI with the provider.",
  "settings.remove.selected": "Remove selected",
  "settings.repositories": "Repositories",
  "settings.require.a.mapped.role": "Require a mapped group",
  "settings.resolved.pluto.binary": "Resolved Pluto binary",
  "settings.resolved.trivy.binary": "Resolved Trivy binary",
  "settings.revoke": "Revoke",
  "settings.revoked": "Revoked",
  "settings.role.granted.to.the.static.api": "Group granted to the static API/CLI token.",
  "settings.s.is.replaced.with.the.escaped": "%s is replaced with the escaped login identifier (username or email).",
  "settings.s.is.replaced.with.the.escaped.2": "%s is replaced with the escaped user DN.",
  "settings.save.group": "Save group",
  "settings.save.settings": "Save settings",
  "settings.save.user": "Save user",
  "settings.scopes.comma.separated": "Scopes",
  "settings.select.all": "Select all",
  "settings.server.url.s": "Server URL(s)",
  "settings.service.account.for.searches.empty.anonymous": "Service account for searches; empty = anonymous search.",
  "settings.sessions.body": "Sessions persist in the selected entity store, or in Redis when a Redis URL is configured. The lifetime applies to new sessions immediately; Redis settings take effect after a restart.",
  "settings.sessions.redis.ping": "Redis ping timeout (seconds)",
  "settings.sessions.redis.ping.hint": "Startup connectivity check timeout for the Redis backend.",
  "settings.sessions.redis.prefix": "Redis key prefix",
  "settings.sessions.redis.prefix.hint": "Namespaces session keys when the Redis is shared (default hm:session:).",
  "settings.sessions.redis.url": "Redis URL",
  "settings.sessions.redis.url.hint": "Optional redis:// or rediss:// URL (password may be embedded). When set, sessions persist in Redis instead of the cluster store.",
  "settings.sessions.title": "Login sessions",
  "settings.sessions.ttl": "Session lifetime (minutes)",
  "settings.sessions.ttl.hint": "How long a login stays valid. 720 = 12 hours. Existing sessions keep their expiry.",
  "settings.set.to.also.discover.groups.by": "Set to also discover groups by searching group objects.",
  "settings.settings": "Settings",
  "settings.settings.saved.and.applied": "Settings saved and applied.",
  "settings.settings.saved.restart.required.for.items": "Settings saved. Restart required for: {items}.",
  "settings.skip.ssh.host.key.verification": "Skip SSH host-key verification",
  "settings.skip.tls.certificate.verification": "Skip TLS certificate verification",
  "settings.ssh.node.credentials": "SSH Node Credentials",
  "settings.ssh.password.leave.blank.to.keep": "SSH Password (leave blank to keep current)",
  "settings.ssh.private.key.leave.blank.to": "SSH Private Key (leave blank to keep existing)",
  "settings.stored.in.settings.json.0600.never": "Stored in settings.json (0600), never shown back.",
  "settings.tab.apps.body": "The application catalog available for installation on clusters, with each app's type and default values. Per-install values are edited in the install dialog.",
  "settings.tab.autoscaler.body": "Global defaults for automatically adding and removing worker nodes. Individual clusters can override them in Cluster Settings. Experimental.",
  "settings.tab.barrelmen.body": "Notification rules and delivery targets. Barrelmen send alerts - for example about failed jobs or rejected sign-ins - to the channels you configure.",
  "settings.tab.drydocks.body": "Installed infrastructure plugins and their settings. Installing or removing a Drydock runs third-party code, so it needs the drydocks:manage permission.",
  "settings.tab.ldap.body": "Sign people in against Active Directory or any LDAPv3 directory and read their groups from it. The server checks reachability before applying.",
  "settings.tab.networks.body": "DNS zones and the embedded DNS server: automatic zones per domain, reverse (PTR) records, the listener address and the ExternalDNS webhook token.",
  "settings.tab.oidc.body": "Connect an identity provider for single sign-on. Once configured, the login page shows a Sign in with SSO button, and provider groups map onto local groups in Authentication & Groups.",
  "settings.tab.pluto.body": "Deprecated-API scanning for clusters: where the Pluto binary lives, whether HarborMaster may download it, and its current status.",
  "settings.tab.repositories.body": "Where app and plugin content comes from: Helm chart repositories, the container image registry mirror, and the default kube-vip image used when deploying clusters.",
  "settings.tab.server.body": "Listen address, log level, data store, job-history retention and the Prometheus metrics exporter. Address and store changes need a restart; the others apply immediately.",
  "settings.tab.trivy.body": "Vulnerability scanning for images and manifests: where the Trivy binary lives, whether HarborMaster may download it, and its current status.",
  "settings.tab.updates.body": "How often HarborMaster checks for a newer release and whether a badge appears when one is available. Nothing is downloaded or applied automatically.",
  "settings.tab.users.body": "Managed accounts and groups. A person's permissions come from the local groups they belong to; groups carry permission grants, and each user can have personal API tokens.",
  "settings.tls.cert.file": "Certificate (PEM)",
  "settings.tls.critical.days": "Critical threshold (days)",
  "settings.tls.days.left": "{count} day(s) left",
  "settings.tls.expired": "Certificate expired",
  "settings.tls.expires": "Expires",
  "settings.tls.import": "Import certificate",
  "settings.tls.import.hint": "Written to the data directory and applied on the next server start.",
  "settings.tls.issuer": "Issuer",
  "settings.tls.key.file": "Private key (PEM)",
  "settings.tls.off": "TLS is off - the server speaks plain HTTP. Import a certificate below to enable HTTPS on the next start.",
  "settings.tls.pending.restart": "restart to apply",
  "settings.tls.save.thresholds": "Save thresholds",
  "settings.tls.saved": "TLS settings saved",
  "settings.tls.subject": "Subject",
  "settings.tls.thresholds.hint": "Barrelman alerts fire below these windows (warning first, then critical).",
  "settings.tls.title": "TLS certificate",
  "settings.tls.warn.days": "Warning threshold (days)",
  "settings.token.revoked": "Token revoked.",
  "settings.trivy": "Trivy",
  "settings.trivy.binary.path": "Trivy binary path",
  "settings.trivy.downloaded.version": "Trivy {version} downloaded",
  "settings.trivy.found.source.path": "Trivy found ({source}) — {path}",
  "settings.trivy.version.source.path": "Trivy {version} ({source}) — {path}",
  "settings.update.check.interval": "Update check interval",
  "settings.updates": "Updates",
  "settings.upgrade.ldap.connections.to.tls.not": "Upgrade ldap:// connections to TLS (not needed for ldaps://).",
  "settings.use.starttls": "Use StartTLS",
  "settings.user.deleted": "User deleted.",
  "settings.user.filter": "User filter",
  "settings.user.saved": "User saved.",
  "settings.user.sessions": "User Sessions",
  "settings.username.attribute": "Username attribute",
  "settings.username.attribute.hint": "LDAP attribute holding the login name, usually cn or uid.",
  "settings.username.claim": "Username claim",
  "settings.users": "Users",
  "settings.your.role.cannot.change.settings.settings": "Your group cannot change settings (settings:write required). Values are read-only.",
  "ssh.source": "SSH authentication",
  "ssh.source.cluster": "Cluster SSH configuration",
  "structure.apps.scope": "App dependency graph",
  "structure.back": "Back to apps",
  "structure.copied": "YAML copied",
  "structure.copy.yaml": "Copy YAML",
  "structure.install.busy": "Another operation is running on this cluster - try again when it finishes.",
  "structure.legend.catalog": "in catalog",
  "structure.legend.deploying": "deploying",
  "structure.legend.error": "error",
  "structure.legend.healthy": "deployed, healthy",
  "structure.legend.missing": "missing",
  "structure.legend.owns": "owns",
  "structure.legend.required": "required",
  "structure.legend.suggested": "suggested",
  "structure.legend.unknown": "unknown",
  "structure.loading.objects": "Loading objects…",
  "structure.no.apps": "No applications installed in this cluster yet.",
  "structure.no.objects": "No objects match the filter.",
  "structure.search": "Filter objects",
  "structure.search.apps": "Search apps",
  "structure.subtitle": "App dependencies and owned Kubernetes objects - installed applications only (CNI/CRI/LB/OIDC are built in at cluster creation).",
  "structure.title": "Structure",
  "structure.view.graph": "Graph",
  "structure.view.list": "List",
  "structure.zoom.fit": "Fit",
  "structure.zoom.in": "Zoom in",
  "structure.zoom.out": "Zoom out",
  "tutorial.add.text": "Import an existing cluster from its kubeconfig: it is registered first and inspected in the background, then its nodes and apps appear.",
  "tutorial.add.title": "Add a cluster",
  "tutorial.apps.text": "The app catalog: bundled and repository apps (plus curated app bundles) you can install into any cluster, with requirements and field-driven install dialogs.",
  "tutorial.apps.title": "Apps catalog",
  "tutorial.back": "Back",
  "tutorial.badge": "Guided tour",
  "tutorial.clusters.text": "Everything about your fleet in one menu: clusters (and their settings, apps and logs), blueprints, domains and networks with DNS.",
  "tutorial.clusters.title": "Clusters",
  "tutorial.console.text": "Hover or tap this bottom handle to open the in-browser console — it runs the real harbormaster CLI with your credentials, with Tab completion and suggestions.",
  "tutorial.console.title": "Web console",
  "tutorial.create.text": "Start here: create a new cluster (pick a drydock and sizing), connect an existing one via OIDC, or import a kubeconfig.",
  "tutorial.create.title": "Create a cluster",
  "tutorial.docs.text": "The operator guides bundled with this build - installation, CLI, apps, DNS, Quartermaster and more.",
  "tutorial.docs.title": "Documentation",
  "tutorial.finish": "Finish",
  "tutorial.finish.text": "That's the tour. Create your first cluster above, or explore Drydocks and Apps. You can replay this tutorial any time from User Settings.",
  "tutorial.finish.title": "You're all set",
  "tutorial.jobs.text": "Every deploy, upgrade, app install and node action runs as a job - live logs, progress and history per cluster, with one running job per cluster.",
  "tutorial.jobs.title": "Jobs",
  "tutorial.monitoring.text": "Fleet, domain and cluster resource dashboards: capacity, utilization trends and node health, fed by the same snapshot as the Prometheus exporter.",
  "tutorial.monitoring.title": "Monitoring",
  "tutorial.next": "Next",
  "tutorial.oidc.text": "Broker an OIDC login for a cluster: the refresh token is kept in Quartermaster and exchanged for short-lived exec credentials.",
  "tutorial.oidc.title": "Connect via OIDC",
  "tutorial.plugins.text": "Extend HarborMaster here: drydocks provision node VMs on your platforms, barrelmen deliver alerts to Telegram, email, webhooks and the log.",
  "tutorial.plugins.title": "Plugins",
  "tutorial.profile.text": "Your profile menu: view your identity and permissions, change your avatar, and open User Settings (language, default page, theme family).",
  "tutorial.profile.title": "Your profile",
  "tutorial.quartermaster.text": "The encrypted credential vault: SSH passwords and keys, API tokens and generic secrets, referenced by id from cluster, plugin and app configs.",
  "tutorial.quartermaster.title": "Quartermaster",
  "tutorial.replay": "Replay tutorial",
  "tutorial.settings.text": "Server settings live here: authentication, repositories, barrelmen, metrics, plugin settings, users and groups — most apply live without a restart.",
  "tutorial.settings.title": "Settings",
  "tutorial.skip": "Skip tutorial",
  "tutorial.theme.text": "Toggle dark/light here; pick a different theme family (Default, Lens, Windows, Ubuntu, or your own runtime theme) in User Settings.",
  "tutorial.theme.title": "Appearance",
  "tutorial.welcome.text": "HarborMaster provisions and steers self-managed Kubernetes clusters: drydock plugins create the VMs, barrelmen watch events and send alerts. This short tour shows the key places — you can skip it any time.",
  "tutorial.welcome.title": "Welcome to HarborMaster",
  "ui.avatar.change": "Change avatar",
  "ui.avatar.invalid": "Please choose a PNG, JPEG or WebP image",
  "ui.avatar.remove": "Remove avatar",
  "ui.avatar.removed": "Avatar removed",
  "ui.avatar.too.large": "Avatar image is too large (max 512 KB)",
  "ui.avatar.updated": "Avatar updated",
  "ui.blueprints": "Blueprints",
  "ui.cluster.list": "Clusters",
  "ui.cluster.management": "Cluster Management",
  "ui.default": "Default",
  "ui.default.page": "Default page",
  "ui.failed.to.save.profile": "Failed to save profile",
  "ui.language": "Language",
  "ui.logout": "Logout",
  "ui.preferences": "Preferences",
  "ui.preferences.are.stored.in.this.browser": "Preferences are stored in this browser for your user (same place as the theme).",
  "ui.profile": "Profile",
  "ui.profile.fields.are.managed.by.your": "Profile fields are managed by your identity provider (OIDC/LDAP) and can't be edited here.",
  "ui.profile.saved": "Profile saved.",
  "ui.roles": "Roles",
  "ui.save.profile": "Save profile",
  "ui.show.console": "Show web console",
  "ui.show.console.hint": "When unchecked, the in-browser console (bottom drawer) is hidden for your user. The harbormaster CLI and the console API stay available.",
  "ui.show.password": "Show password",
  "ui.theme": "Theme",
  "ui.theme.family": "Theme",
  "ui.user.settings": "User Settings",
  "update.acknowledge.the.removed.apiversions.above.to": "Acknowledge the removed apiVersions above to continue",
  "update.actions": "Actions",
  "update.application.updates": "Application Updates",
  "update.apply.update": "Apply update",
  "update.binary.not.available": "binary not available",
  "update.change.apiversion.from.to.from.to": "Change apiVersion from {from} to {to}",
  "update.current.apiversion": "Current apiVersion",
  "update.current.kubernetes.version": "Current Kubernetes Version",
  "update.deprecated.in.v": "Deprecated in {v}",
  "update.external.cluster.in.place.kubernetes.upgrade": "External cluster: in-place Kubernetes upgrade is not available (no SSH-managed nodes). App updates and Pluto scans still work.",
  "update.failed.to.load.update.information": "Failed to load update information",
  "update.failed.to.start.app.update": "Failed to start app update",
  "update.failed.to.start.kubernetes.upgrade": "Failed to start Kubernetes upgrade",
  "update.in.place.kubeadm.upgrade.one.minor": "In-place kubeadm upgrade (one minor version at a time). Selecting a newer target version automatically scans the cluster with Pluto for deprecated or removed apiVersions.",
  "update.in.place.kubernetes.upgrade.is.not": "In-place Kubernetes upgrade is not available for this cluster",
  "update.installed.helm.charts.kustomize.bundles.and": "Installed Helm charts, Kustomize bundles and manifests compared against the latest available version (chart repository index or catalog version).",
  "update.installed.version": "Installed Version",
  "update.kubernetes.upgrade": "Kubernetes Upgrade",
  "update.kubernetes.upgrade.to.started.progress.in.tgt": "Kubernetes upgrade to {tgt} started — progress in the Logs tab",
  "update.kubernetes.upgrades.go.one.minor.version.maj.next": "Kubernetes upgrades go one minor version at a time: upgrade to v{maj}.{next} first.",
  "update.latest.patch": "latest patch",
  "update.latest.version": "Latest Version",
  "update.loading.update.information": "Loading update information…",
  "update.major.version.changes.are.not.supported": "Major version changes are not supported — upgrade minor versions one at a time.",
  "update.manual.fix.required": "Manual fix required",
  "update.no.deprecated.or.removed.apiversions.found.tgt": "No deprecated or removed apiVersions found for Kubernetes {tgt}.",
  "update.no.installed.applications.found.in.this": "No installed applications found in this cluster yet.",
  "update.no.replacement.apiversion.is.known.the": "No replacement apiVersion is known — the resource must be replaced or removed before upgrading.",
  "update.not.in.catalog": "Not in catalog",
  "update.operation.completed.refreshing": "Operation completed — refreshing",
  "update.operation.failed.message": "Operation failed: {message}",
  "update.or.update.app.to.its.latest.app": "or update app \"{app}\" to its latest version.",
  "update.pluto.ready.version.source": "Pluto {version} ready ({source})",
  "update.pluto.scan.against.kubernetes.deprecated.removed.tgt.dep": "Pluto scan against Kubernetes {tgt}: {dep} deprecated, {rem} removed",
  "update.pluto.scan.failed.message": "Pluto scan failed: {message}",
  "update.pluto.scan.unavailable.message": "Pluto scan unavailable: {message}",
  "update.pluto.version.source": "Pluto {version} ({source})",
  "update.pluto.will.be.downloaded.automatically.on": "Pluto will be downloaded automatically on the first scan (or set HARBORMASTER_PLUTO_BIN).",
  "update.removed.in.v": "Removed in {v}",
  "update.resource": "Resource",
  "update.scanning.with.pluto.against.kubernetes.the.tgt": "Scanning with Pluto against Kubernetes {tgt}… (the first scan may download Pluto)",
  "update.select.a.newer.target.kubernetes.version": "Select a newer target Kubernetes version to enable the upgrade",
  "update.select.a.newer.target.version.a": "Select a newer target version — a Pluto scan starts automatically.",
  "update.select.target.version": "Select target version…",
  "update.selecting.a.newer.target.automatically.runs": "Selecting a newer target automatically runs a Pluto scan against it.",
  "update.status": "Status",
  "update.suggested.correction": "Suggested correction",
  "update.target.kubernetes.version": "Target Kubernetes Version",
  "update.unknown": "Unknown",
  "update.up.to.date": "Up to date",
  "update.update": "Update",
  "update.update.application": "Update Application",
  "update.update.available": "Update available",
  "update.update.release.to.the.latest.catalog.app.rel": "Update \"{app}\" (release \"{rel}\") to the latest catalog version? Existing Helm values are preserved; manifests are re-applied.",
  "update.update.release.to.version.existing.helm.app.rel": "Update \"{app}\" (release \"{rel}\") to version {ver}? Existing Helm values are preserved; manifests are re-applied.",
  "update.updating.progress.in.the.logs.tab.app": "Updating \"{app}\"… progress in the Logs tab",
  "update.upgrade.anyway.cluster.contains.resources.using": "Upgrade anyway — cluster contains resources using apiVersions removed in the target version",
  "update.upgrade.cluster.kubernetes.from.to.in.cur.tgt": "Upgrade cluster Kubernetes from {cur} to {tgt} in place (kubeadm)? Workloads keep running; each node restarts its kubelet. One minor at a time.",
  "update.upgrade.kubernetes": "Upgrade Kubernetes",
  "update.wait.for.the.pluto.scan.of": "Wait for the Pluto scan of the selected target version to finish",
  "user.domains": "Domains",
  "user.domains.via.groups": "Also a member via groups: {domains}",
  "vuln.2.collect.images": "2. Collect Images",
  "vuln.24.hours": "24 hours",
  "vuln.3.scan.images": "3. Scan Images",
  "vuln.4.summarize": "4. Summarize",
  "vuln.6.hours": "6 hours",
  "vuln.auto.scan.interval": "Auto-scan interval",
  "vuln.auto.scan.interval.updated": "Auto-scan interval updated",
  "vuln.automatic.scans.run.in.the.background": "Automatic scans run in the background at the selected interval.",
  "vuln.back.to.vulnerabilities": "Back to vulnerabilities",
  "vuln.critical": "Critical",
  "vuln.cvss": "CVSS",
  "vuln.cvss.score.source": "CVSS {score} ({source})",
  "vuln.description": "Description",
  "vuln.error.message": "Error: {message}",
  "vuln.every.unique.container.image.used.by": "Every unique container image used by pods in this cluster, scanned with Trivy for known vulnerabilities. Click an image to inspect its findings; click a CVE for details.",
  "vuln.failed.to.load.vulnerability.scan.results": "Failed to load vulnerability scan results",
  "vuln.failed.to.start.vulnerability.scan": "Failed to start vulnerability scan",
  "vuln.failed.to.update.auto.scan.interval": "Failed to update auto-scan interval",
  "vuln.fixed.in": "Fixed in",
  "vuln.high": "High",
  "vuln.image": "Image",
  "vuln.image.id": "Image ID",
  "vuln.image.vulnerabilities": "Image Vulnerabilities",
  "vuln.image.vulnerabilities.2": "Image vulnerabilities",
  "vuln.images.with.vulnerabilities": "Images with vulnerabilities",
  "vuln.installed": "Installed",
  "vuln.installed.version": "Installed version",
  "vuln.last.modified": "Last modified",
  "vuln.last.scan.image.s.scanned.trivy.when.images": "Last scan: {when} · {images} image(s) scanned · Trivy {version} ({source})",
  "vuln.loading.vulnerability.scan.results": "Loading vulnerability scan results…",
  "vuln.low": "Low",
  "vuln.medium": "Medium",
  "vuln.no.container.images.found.in.this": "No container images found in this cluster.",
  "vuln.no.fix.available": "No fix available",
  "vuln.no.scan.results.yet.click.scan": "No scan results yet — click “Scan images” to scan every image used by this cluster.",
  "vuln.no.vulnerabilities.found.in.this.image": "No vulnerabilities found in this image.",
  "vuln.package": "Package",
  "vuln.primary.link": "Primary link",
  "vuln.published": "Published",
  "vuln.references": "References",
  "vuln.scan.failed.message": "Scan failed: {message}",
  "vuln.scanning.images.with.trivy.first.scan": "Scanning images with Trivy… (first scan also downloads Trivy and its vulnerability database)",
  "vuln.scanning.stage": "Scanning: {stage}",
  "vuln.severity": "Severity",
  "vuln.title": "Title",
  "vuln.total": "Total",
  "vuln.total.vulnerabilities": "Total vulnerabilities",
  "vuln.trivy.ready.no.scan.results.yet.version.source": "Trivy {version} ready ({source}). No scan results yet — click “Scan images”.",
  "vuln.trivy.will.be.downloaded.automatically.on": "Trivy will be downloaded automatically on the first scan (or set HARBORMASTER_TRIVY_BIN). No scan results yet — click “Scan images”.",
  "vuln.used.by": "Used By",
  "vuln.used.by.2": "Used by",
  "vuln.vulnerabilities.critical.high.medium.low.unknown.total.critical": "{total} vulnerabilities — critical {critical}, high {high}, medium {medium}, low {low}, unknown {unknown}",
  "vuln.vulnerability": "Vulnerability",
  "vuln.vulnerability.details": "Vulnerability details",
  "vuln.vulnerability.scan.completed": "Vulnerability scan completed",
  "vuln.vulnerability.scan.failed.message": "Vulnerability scan failed: {message}",
  "vuln.vulnerability.scan.started.progress.in.the": "Vulnerability scan started — progress in the Logs tab",
};































































