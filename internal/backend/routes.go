package backend

import (
	"encoding/json"
	"net/http"

	"github.com/goharbormaster/harbormaster/internal/auth"
)

// route is one row of the single routing table. It drives mux registration,
// OpenAPI generation, and authorization: protected routes (public=false)
// require authentication and, when permission is set, that permission
// (see internal/auth RBAC and middleware.go).
type route struct {
	pattern    string
	handler    http.HandlerFunc
	public     bool
	permission auth.Permission
}

// routes is the complete HTTP route table (formerly the apis package's
// per-resource maps; now plain method values on the handlers server).
func (s *Server) routes() []route {
	h := s.h
	return []route{
		// In-app documentation (embedded markdown; authenticated-only)
		{pattern: "GET /api/docs", handler: s.handleListDocs},
		{pattern: "GET /api/docs/assets/{path...}", handler: s.handleGetDocAsset},
		{pattern: "GET /api/docs/{path...}", handler: s.handleGetDoc},
		// Apps catalog
		{pattern: "GET /api/apps", permission: auth.PermAppsRead, handler: h.HandleListApps},
		{pattern: "GET /api/apps/repositories/status", permission: auth.PermAppsRead, handler: h.HandleGetAppRepositoryStatuses},
		{pattern: "POST /api/apps/repositories/sync", permission: auth.PermAppsCatalog, handler: h.HandleSyncAppRepositories},
		{pattern: "POST /api/apps/upload", permission: auth.PermAppsCatalog, handler: h.HandleUploadApp},
		{pattern: "POST /api/apps/install", permission: auth.PermAppsInstall, handler: h.HandleInstallApp},
		{pattern: "DELETE /api/apps/{id}", permission: auth.PermAppsCatalog, handler: h.HandleDeleteApp},
		// Per-cluster apps / Helm releases
		{pattern: "GET /api/clusters/{id}/apps", permission: auth.PermAppsRead, handler: h.HandleListClusterApps},
		{pattern: "GET /api/clusters/{id}/apps/status", permission: auth.PermAppsRead, handler: h.HandleClusterAppStatus},
		{pattern: "POST /api/clusters/{id}/apps/cancel", permission: auth.PermJobsCancel, handler: h.HandleCancelClusterAppJob},
		{pattern: "DELETE /api/clusters/{id}/apps/{namespace}/{release}", permission: auth.PermAppsUninstall, handler: h.HandleUninstallClusterApp},
		{pattern: "GET /api/clusters/{id}/apps/manifests", permission: auth.PermAppsRead, handler: h.HandleListManifestApps},
		{pattern: "GET /api/clusters/{id}/apps/links", permission: auth.PermAppsRead, handler: h.HandleListClusterAppLinks},
		{pattern: "POST /api/clusters/{id}/apps/uninstall", permission: auth.PermAppsUninstall, handler: h.HandleUninstallApp},
		// Cluster Update tab: app update availability, Pluto
		// deprecation scan, app updates, in-place Kubernetes upgrade
		{pattern: "GET /api/clusters/{id}/updates", permission: auth.PermAppsRead, handler: h.HandleClusterUpdatesOverview},
		{pattern: "POST /api/clusters/{id}/updates/pluto-scan", permission: auth.PermAppsRead, handler: h.HandlePlutoScan},
		{pattern: "POST /api/clusters/{id}/updates/app", permission: auth.PermAppsInstall, handler: h.HandleUpdateClusterApp},
		{pattern: "POST /api/clusters/{id}/updates/kubernetes", permission: auth.PermClustersDeploy, handler: h.HandleUpgradeClusterK8s},
		// Cluster Vulnerabilities tab (Trivy image scans)
		{pattern: "GET /api/clusters/{id}/vulnerabilities", permission: auth.PermResourcesRead, handler: h.HandleGetClusterVulnerabilities},
		{pattern: "POST /api/clusters/{id}/vulnerabilities/scan", permission: auth.PermResourcesWrite, handler: h.HandleStartClusterVulnScan},
		{pattern: "POST /api/clusters/{id}/vulnerabilities/auto-scan", permission: auth.PermResourcesWrite, handler: h.HandleSetVulnAutoScan},
		// Cluster inspection & dynamic k8s resources
		{pattern: "GET /api/clusters/{id}/inspect", permission: auth.PermClustersRead, handler: h.HandleInspectCluster},
		{pattern: "GET /api/clusters/{id}/resources", permission: auth.PermResourcesRead, handler: h.HandleListK8sResources},
		{pattern: "GET /api/clusters/{id}/resources/all", permission: auth.PermResourcesRead, handler: h.HandleListAllK8sKindsResources},
		{pattern: "DELETE /api/clusters/{id}/resources", permission: auth.PermResourcesWrite, handler: h.HandleDeleteK8sResource},
		{pattern: "GET /api/clusters/{id}/pods/{namespace}/{pod}/logs", permission: auth.PermResourcesRead, handler: h.HandleGetPodLogs},
		{pattern: "POST /api/clusters/{id}/nodes/{node}/{action}", permission: auth.PermNodesManage, handler: h.HandleNodeAction},
		{pattern: "PUT /api/clusters/{id}/resources", permission: auth.PermResourcesWrite, handler: h.HandleUpdateK8sResource},
		{pattern: "GET /api/clusters/{id}/logs", permission: auth.PermResourcesRead, handler: h.HandleGetResourceLogs},
		{pattern: "POST /api/clusters/{id}/start", permission: auth.PermClustersPower, handler: h.HandleStartCluster},
		{pattern: "POST /api/clusters/{id}/stop", permission: auth.PermClustersPower, handler: h.HandleStopCluster},
		{pattern: "GET /api/clusters/{id}/power", permission: auth.PermClustersRead, handler: h.HandleClusterPower},
		// Clusters
		{pattern: "GET /api/defaults", permission: auth.PermClustersCreate, handler: h.HandleDefaults},
		{pattern: "GET /api/clusters", permission: auth.PermClustersRead, handler: h.HandleListClusters},
		{pattern: "POST /api/clusters", permission: auth.PermClustersCreate, handler: h.HandleRegisterCluster},
		{pattern: "POST /api/clusters/{id}/clean", permission: auth.PermClustersDeploy, handler: h.HandleCleanCluster},
		{pattern: "POST /api/clusters/{id}/deploy", permission: auth.PermClustersDeploy, handler: h.HandleDeployByName},
		{pattern: "GET /api/clusters/{id}/quick", permission: auth.PermClustersRead, handler: h.HandleQuickInspect},
		{pattern: "POST /api/clusters/{id}/nodes", permission: auth.PermNodesManage, handler: h.HandleAddNode},
		{pattern: "DELETE /api/clusters/{id}/nodes/{node}", permission: auth.PermNodesManage, handler: h.HandleDeleteNode},
		{pattern: "POST /api/clusters/{id}/nodes/bulk-delete", permission: auth.PermNodesManage, handler: h.HandleBulkDeleteNodes},
		{pattern: "PUT /api/clusters/{id}/settings", permission: auth.PermClustersSettings, handler: h.HandleUpdateClusterSettings},
		{pattern: "POST /api/deploy", permission: auth.PermClustersDeploy, handler: h.HandleDeploy},
		{pattern: "DELETE /api/clusters/{id}", permission: auth.PermClustersDelete, handler: h.HandleDeleteCluster},
		{pattern: "GET /api/kubeconfig/{id}", permission: auth.PermClustersKubeconfig, handler: h.HandleKubeconfigByName},
		{pattern: "POST /api/clusters/import", permission: auth.PermClustersCreate, handler: h.HandleImportCluster},
		// Cluster blueprints (saved reusable cluster specs)
		{pattern: "GET /api/blueprints", permission: auth.PermBlueprintsRead, handler: h.HandleListBlueprints},
		{pattern: "POST /api/blueprints", permission: auth.PermBlueprintsWrite, handler: h.HandleCreateBlueprint},
		{pattern: "GET /api/blueprints/{id}", permission: auth.PermBlueprintsRead, handler: h.HandleGetBlueprint},
		{pattern: "PUT /api/blueprints/{id}", permission: auth.PermBlueprintsWrite, handler: h.HandleUpdateBlueprint},
		{pattern: "DELETE /api/blueprints/{id}", permission: auth.PermBlueprintsWrite, handler: h.HandleDeleteBlueprint},
		// Drydocks (plugins)
		{pattern: "GET /api/drydocks", permission: auth.PermDrydocksRead, handler: h.HandleListDrydocks},
		{pattern: "POST /api/drydocks", permission: auth.PermDrydocksManage, handler: h.HandleInstallDrydock},
		{pattern: "DELETE /api/drydocks/{name}", permission: auth.PermDrydocksManage, handler: h.HandleRemoveDrydock},
		// Authentication
		{pattern: "POST /api/auth/login", public: true, handler: s.handleLogin},
		{pattern: "GET /api/auth/providers", public: true, handler: s.handleProviders},
		{pattern: "GET /api/auth/me", handler: s.handleMe},
		{pattern: "PUT /api/auth/me", handler: s.handleUpdateMeProfile},
		{pattern: "POST /api/auth/me/avatar", handler: s.handleUploadAvatar},
		{pattern: "DELETE /api/auth/me/avatar", handler: s.handleDeleteAvatar},
		{pattern: "GET /api/auth/me/avatar", handler: s.handleServeAvatar},
		{pattern: "POST /api/auth/logout", handler: s.handleLogout},
		{pattern: "POST /api/auth/tokens", handler: s.handleCreateToken},
		{pattern: "GET /api/auth/tokens", handler: s.handleListTokens},
		{pattern: "DELETE /api/auth/tokens/{id}", handler: s.handleRevokeToken},
		// Managed directory (internal users/groups; users:read/write)
		{pattern: "GET /api/permissions", permission: auth.PermUsersRead, handler: s.handleListPermissions},
		{pattern: "GET /api/users", permission: auth.PermUsersRead, handler: s.handleListUsers},
		{pattern: "POST /api/users", permission: auth.PermUsersWrite, handler: s.handleCreateUser},
		{pattern: "PUT /api/users/{id}", permission: auth.PermUsersWrite, handler: s.handleUpdateUser},
		{pattern: "DELETE /api/users/{id}", permission: auth.PermUsersWrite, handler: s.handleDeleteUser},
		{pattern: "GET /api/users/{id}/tokens", permission: auth.PermUsersRead, handler: s.handleListUserTokens},
		{pattern: "DELETE /api/users/{id}/tokens/{tokenId}", permission: auth.PermUsersWrite, handler: s.handleRevokeUserToken},
		{pattern: "GET /api/groups", permission: auth.PermUsersRead, handler: s.handleListGroups},
		{pattern: "POST /api/groups", permission: auth.PermUsersWrite, handler: s.handleCreateGroup},
		{pattern: "PUT /api/groups/{name}", permission: auth.PermUsersWrite, handler: s.handleUpdateGroup},
		{pattern: "DELETE /api/groups/{name}", permission: auth.PermUsersWrite, handler: s.handleDeleteGroup},
		{pattern: "GET /auth/login", public: true, handler: s.handleOIDCLogin},
		{pattern: "GET /auth/callback", public: true, handler: s.handleOIDCCallback},
		// OIDC broker for cluster connections (session required)
		{pattern: "POST /api/auth/oidc/broker/start", handler: s.handleOIDCBrokerStart},
		{pattern: "GET /api/auth/oidc/broker/start", handler: s.handleOIDCBrokerStart},
		{pattern: "GET /api/auth/oidc/broker/callback", handler: s.handleOIDCBrokerCallback},
		{pattern: "GET /api/auth/oidc/info", handler: s.handleOIDCInfo},
		// Connect a cluster via OIDC exec credential (brokered)
		{pattern: "POST /api/clusters/oidc/connect", permission: auth.PermClustersCreate, handler: h.HandleConnectOIDCCluster},
		// Webhook token authentication (apiserver TokenReview + mint)
		{pattern: "POST /api/webhook/tokenreview", public: true, handler: s.handleWebhookTokenReview},
		{pattern: "POST /api/clusters/{id}/webhook-kubeconfig", permission: auth.PermClustersKubeconfig, handler: s.handleMintWebhookKubeconfig},
		// Global settings (persisted; see backend/settings.go)
		{pattern: "GET /api/settings", permission: auth.PermSettingsRead, handler: s.handleGetSettings},
		{pattern: "PUT /api/settings", permission: auth.PermSettingsWrite, handler: s.handlePutSettings},
		// Bare-metal host inventory (cluster Nodes tab; fixed
		// physical hosts added to clusters manually, never autoscaled)
		{pattern: "GET /api/baremetal-hosts", permission: auth.PermBareMetalRead, handler: h.HandleListBareMetalHosts},
		{pattern: "POST /api/baremetal-hosts", permission: auth.PermBareMetalWrite, handler: h.HandleCreateBareMetalHost},
		{pattern: "PUT /api/baremetal-hosts/{id}", permission: auth.PermBareMetalWrite, handler: h.HandleUpdateBareMetalHost},
		{pattern: "DELETE /api/baremetal-hosts/{id}", permission: auth.PermBareMetalWrite, handler: h.HandleDeleteBareMetalHost},
		// Manual bare-metal node add (hosts are never autoscaled)
		{pattern: "POST /api/clusters/{id}/baremetal-nodes", permission: auth.PermNodesManage, handler: h.HandleAddBaremetalNode},
		// Domains: list + per-domain inspection (clusters, installed
		// apps, operating users) and managed domain records
		{pattern: "GET /api/domains", permission: auth.PermDomainsRead, handler: h.HandleListDomains},
		{pattern: "POST /api/domains", permission: auth.PermDomainsWrite, handler: h.HandleCreateDomain},
		{pattern: "GET /api/domains/{domain}", permission: auth.PermDomainsRead, handler: h.HandleGetDomain},
		{pattern: "PUT /api/domains/{domain}", permission: auth.PermDomainsWrite, handler: h.HandleUpdateDomain},
		{pattern: "DELETE /api/domains/{domain}", permission: auth.PermDomainsWrite, handler: h.HandleDeleteDomain},
		// Job control
		{pattern: "GET /api/jobs", permission: auth.PermJobsRead, handler: s.handleListJobs},
		{pattern: "GET /api/jobs/export", permission: auth.PermJobsRead, handler: s.handleExportJobs},
		{pattern: "GET /api/quartermasters", permission: auth.PermQuartermasterRead, handler: s.handleListQuartermasters},
		{pattern: "POST /api/quartermasters", permission: auth.PermQuartermasterWrite, handler: s.handleCreateQuartermaster},
		{pattern: "GET /api/quartermasters/{id}", permission: auth.PermQuartermasterRead, handler: s.handleGetQuartermaster},
		{pattern: "POST /api/quartermasters/{id}/rotate", permission: auth.PermQuartermasterWrite, handler: s.handleRotateQuartermaster},
		{pattern: "DELETE /api/quartermasters/{id}", permission: auth.PermQuartermasterWrite, handler: s.handleDeleteQuartermaster},
		{pattern: "GET /api/jobs/{id}", permission: auth.PermJobsRead, handler: s.handleGetJob},
		{pattern: "GET /api/status", permission: auth.PermClustersRead, handler: h.HandleStatus},
		{pattern: "POST /api/jobs/{id}/cancel", permission: auth.PermJobsCancel, handler: s.handleCancelJob},
		{pattern: "POST /api/shutdown", permission: auth.PermServerShutdown, handler: h.HandleShutdown},
		// Health (public probe)
		{pattern: "GET /healthz", public: true, handler: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		}},
		// Prometheus exporter (authenticated; 404 unless enabled in
		// Settings → Metrics — see metrics.go)
		{pattern: "GET /metrics", handler: s.handleMetrics},
		// Monitoring view aggregate snapshot (same cached data as
		// the exporter; clusters:read — see handlers/metrics.go)
		{pattern: "GET /api/monitoring/overview", permission: auth.PermClustersRead, handler: h.HandleMonitoringOverview},
		// UI console: run harbormaster CLI subcommands server-side with
		// the caller's credentials forwarded (see console.go)
		{pattern: "POST /api/console/exec", handler: s.handleConsoleExec},
		// Barrelmen (alerting plugins; see handlers/barrelmen.go).
		// Plugin management + the HarborMaster-global scope are gated
		// by barrelmen:read/write; per-cluster and per-domain scopes
		// have their own permissions (the global ones imply them).
		{pattern: "GET /api/barrelmen", permission: auth.PermBarrelmenRead, handler: h.HandleListBarrelmen},
		{pattern: "POST /api/barrelmen", permission: auth.PermBarrelmenManage, handler: h.HandleInstallBarrelman},
		{pattern: "DELETE /api/barrelmen/{name}", permission: auth.PermBarrelmenManage, handler: h.HandleRemoveBarrelman},
		{pattern: "POST /api/barrelmen/{name}/test", permission: auth.PermBarrelmenWrite, handler: h.HandleTestBarrelman},
		{pattern: "GET /api/clusters/{id}/barrelmen", permission: auth.PermBarrelmenClusterRead, handler: h.HandleGetClusterBarrelmen},
		{pattern: "PUT /api/clusters/{id}/barrelmen", permission: auth.PermBarrelmenClusterWrite, handler: h.HandlePutClusterBarrelmen},
		{pattern: "POST /api/clusters/{id}/barrelmen/{name}/test", permission: auth.PermBarrelmenClusterWrite, handler: h.HandleTestClusterBarrelman},
		{pattern: "GET /api/domains/{domain}/barrelmen", permission: auth.PermBarrelmenDomainRead, handler: h.HandleGetDomainBarrelmen},
		{pattern: "PUT /api/domains/{domain}/barrelmen", permission: auth.PermBarrelmenDomainWrite, handler: h.HandlePutDomainBarrelmen},
		{pattern: "POST /api/domains/{domain}/barrelmen/{name}/test", permission: auth.PermBarrelmenDomainWrite, handler: h.HandleTestDomainBarrelman},
		// Web UI (public shell; all data stays behind authenticated /api)
		{pattern: "GET /", public: true, handler: h.HandleIndex},
		{pattern: "GET /cluster", public: true, handler: h.HandleIndex},
		{pattern: "GET /login", public: true, handler: h.HandleIndex},
		{pattern: "GET /v2", public: true, handler: h.HandleIndex},
		{pattern: "GET /v2/", public: true, handler: h.HandleIndex},
		{pattern: "GET /assets/", public: true, handler: h.HandleReactAssets},
		{pattern: "GET /v2/assets/", public: true, handler: h.HandleReactAssets},
		{pattern: "GET /favicon.ico", public: true, handler: h.HandleFaviconPNG},
		{pattern: "GET /favicon.png", public: true, handler: h.HandleFaviconPNG},
		{pattern: "GET /favicon.svg", public: true, handler: h.HandleFaviconSVG},
		{pattern: "GET /favicon-dark.svg", public: true, handler: h.HandleFaviconDarkSVG},
		{pattern: "GET /favicon-dark.png", public: true, handler: h.HandleFaviconDarkPNG},
		{pattern: "GET /logo-128-dark.png", public: true, handler: h.HandleLogo128Dark},
		{pattern: "GET /api/themes", public: true, handler: s.handleListThemes},
		{pattern: "GET /api/i18n/languages", public: true, handler: h.HandleListLanguages},
		{pattern: "GET /api/update-check", permission: auth.PermClustersRead, handler: s.handleUpdateCheck},
		{pattern: "GET /api/pluto/status", permission: auth.PermSettingsRead, handler: h.HandleGetPlutoStatus},
		// Binary downloads fetch executable code: same bar as plugin
		// installation (drydocks:manage), not plain settings edits.
		{pattern: "POST /api/pluto/download", permission: auth.PermDrydocksManage, handler: h.HandleDownloadPluto},
		{pattern: "GET /api/pluto/download/progress", permission: auth.PermSettingsRead, handler: h.HandleGetPlutoDownloadProgress},
		{pattern: "GET /api/trivy/status", permission: auth.PermSettingsRead, handler: h.HandleGetTrivyStatus},
		{pattern: "POST /api/trivy/download", permission: auth.PermDrydocksManage, handler: h.HandleDownloadTrivy},
		{pattern: "GET /api/trivy/download/progress", permission: auth.PermSettingsRead, handler: h.HandleGetTrivyDownloadProgress},
		{pattern: "GET /themes/{folder}/theme.css", public: true, handler: s.handleThemeCSS},
		{pattern: "GET /js/i18n/", public: true, handler: h.HandleI18nPacks},
	}
}

// apiRoutes filters the table to /api routes for OpenAPI generation.
func apiRoutes(routes []route) []route {
	out := make([]route, 0, len(routes))
	for _, rt := range routes {
		if _, path, ok := parseRoutePattern(rt.pattern); ok && len(path) >= len("/api/") && path[:len("/api/")] == "/api/" {
			out = append(out, rt)
		}
	}
	return out
}
