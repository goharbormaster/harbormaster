package backend

import (
	"encoding/json"
	"net/http"

	"github.com/goharbormaster/harbormaster/internal/api"
	"github.com/goharbormaster/harbormaster/internal/apps"
	"github.com/goharbormaster/harbormaster/internal/auth"
	"github.com/goharbormaster/harbormaster/internal/backend/handlers"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/settings"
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
	// query documents the route's query parameters for OpenAPI.
	query []querySpec
	// body documents the route's request body for OpenAPI (nil = none).
	body *bodySpec
}

// querySpec documents one OpenAPI query parameter of a route.
type querySpec struct {
	name     string
	typ      string // "string", "integer", "boolean"
	required bool
}

// bodySpec documents a route's request body for OpenAPI. typ is a zero
// value of a Go request type (reflected into its JSON schema); schema
// carries an explicit schema instead when the request is unexported or
// free-form (typ wins when both are set).
type bodySpec struct {
	typ         any
	schema      map[string]any
	contentType string // "" = application/json
	required    bool
}

// jsonBodyOf documents a JSON body reflected from a Go request type.
func jsonBodyOf(v any) *bodySpec { return &bodySpec{typ: v, required: true} }

// explicitBody documents a JSON body with an explicit schema.
func explicitBody(schema map[string]any, required bool) *bodySpec {
	return &bodySpec{schema: schema, required: required}
}

// multipartBody documents a multipart/form-data upload body.
func multipartBody(schema map[string]any) *bodySpec {
	return &bodySpec{schema: schema, contentType: "multipart/form-data", required: true}
}

// dynamicResourceQuery is the query surface shared by the dynamic
// Kubernetes resource routes.
var dynamicResourceQuery = []querySpec{
	{"group", "string", true},
	{"version", "string", true},
	{"resource", "string", true},
	{"namespace", "string", false},
	{"namespaced", "boolean", false},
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
		{pattern: "GET /api/apps/{id}/versions", permission: auth.PermAppsRead, handler: h.HandleListAppVersions},
		{pattern: "GET /api/bundles", permission: auth.PermAppsRead, handler: h.HandleListAppBundles},
		{pattern: "POST /api/bundles", permission: auth.PermAppsCatalog, handler: h.HandleUploadBundle, body: multipartBody(objSchema(map[string]any{"file": map[string]any{"type": "string", "format": "binary"}}, "file"))},
		{pattern: "GET /api/apps/repositories/status", permission: auth.PermAppsRead, handler: h.HandleGetAppRepositoryStatuses},
		{pattern: "POST /api/apps/repositories/sync", permission: auth.PermAppsCatalog, handler: h.HandleSyncAppRepositories},
		{pattern: "POST /api/apps/upload", permission: auth.PermAppsCatalog, handler: h.HandleUploadApp, body: multipartBody(objSchema(map[string]any{"file": binaryProp(), "name": strProp(), "readme": binaryProp(), "icon": binaryProp()}, "file"))},
		{pattern: "POST /api/apps/install", permission: auth.PermAppsInstall, handler: h.HandleInstallApp, body: jsonBodyOf(apps.InstallRequest{})},
		{pattern: "POST /api/apps/preview", permission: auth.PermAppsRead, handler: h.HandlePreviewApp, body: jsonBodyOf(apps.InstallRequest{})},
		{pattern: "POST /api/clusters/{id}/bundles/install", permission: auth.PermAppsInstall, handler: h.HandleInstallClusterBundle, body: explicitBody(objSchema(map[string]any{"bundleId": strProp(), "name": strProp(), "steps": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}}), true)},
		{pattern: "DELETE /api/apps/{id}", permission: auth.PermAppsCatalog, handler: h.HandleDeleteApp},
		// Per-cluster apps / Helm releases
		{pattern: "GET /api/clusters/{id}/apps", permission: auth.PermAppsRead, handler: h.HandleListClusterApps},
		{pattern: "GET /api/clusters/{id}/apps/status", permission: auth.PermAppsRead, handler: h.HandleClusterAppStatus},
		{pattern: "POST /api/clusters/{id}/apps/cancel", permission: auth.PermJobsCancel, handler: h.HandleCancelClusterAppJob},
		{pattern: "DELETE /api/clusters/{id}/apps/{namespace}/{release}", permission: auth.PermAppsUninstall, handler: h.HandleUninstallClusterApp},
		{pattern: "GET /api/clusters/{id}/apps/{namespace}/{release}/values", permission: auth.PermAppsRead, handler: h.HandleGetClusterAppValues},
		{pattern: "POST /api/clusters/{id}/apps/{namespace}/{release}/values", permission: auth.PermAppsInstall, handler: h.HandleUpdateClusterAppValues, body: explicitBody(objSchema(map[string]any{"appId": strProp(), "valuesYaml": strProp()}, "appId"), true)},
		{pattern: "GET /api/clusters/{id}/apps/manifests", permission: auth.PermAppsRead, handler: h.HandleListManifestApps},
		{pattern: "GET /api/clusters/{id}/apps/{namespace}/{release}/tree", permission: auth.PermResourcesRead, handler: h.HandleGetClusterAppTree}, {pattern: "GET /api/clusters/{id}/apps/links", permission: auth.PermAppsRead, handler: h.HandleListClusterAppLinks},
		{pattern: "POST /api/clusters/{id}/apps/uninstall", permission: auth.PermAppsUninstall, handler: h.HandleUninstallApp, body: jsonBodyOf(apps.UninstallRequest{})},
		// Cluster Update tab: app update availability, Pluto
		// deprecation scan, app updates, in-place Kubernetes upgrade
		{pattern: "GET /api/clusters/{id}/updates", permission: auth.PermAppsRead, handler: h.HandleClusterUpdatesOverview},
		{pattern: "POST /api/clusters/{id}/updates/pluto-scan", permission: auth.PermAppsRead, handler: h.HandlePlutoScan, body: explicitBody(objSchema(map[string]any{"targetVersion": strProp()}, "targetVersion"), true)},
		{pattern: "POST /api/clusters/{id}/updates/app", permission: auth.PermAppsInstall, handler: h.HandleUpdateClusterApp, body: explicitBody(objSchema(map[string]any{"appId": strProp(), "release": strProp(), "namespace": strProp()}, "appId"), true)},
		{pattern: "POST /api/clusters/{id}/updates/kubernetes", permission: auth.PermClustersDeploy, handler: h.HandleUpgradeClusterK8s, body: explicitBody(objSchema(map[string]any{"targetVersion": strProp()}, "targetVersion"), true)},
		// Cluster Vulnerabilities tab (Trivy image scans)
		{pattern: "GET /api/clusters/{id}/vulnerabilities", permission: auth.PermResourcesRead, handler: h.HandleGetClusterVulnerabilities},
		{pattern: "GET /api/clusters/{id}/vulnerabilities/status", permission: auth.PermResourcesRead, handler: h.HandleGetClusterVulnStatus},
		{pattern: "POST /api/clusters/{id}/vulnerabilities/scan", permission: auth.PermResourcesWrite, handler: h.HandleStartClusterVulnScan},
		{pattern: "POST /api/clusters/{id}/vulnerabilities/auto-scan", permission: auth.PermResourcesWrite, handler: h.HandleSetVulnAutoScan, body: explicitBody(objSchema(map[string]any{"intervalMinutes": intProp()}, "intervalMinutes"), true)},
		// Cluster inspection & dynamic k8s resources
		{pattern: "GET /api/clusters/{id}/inspect", permission: auth.PermClustersRead, handler: h.HandleInspectCluster},
		{pattern: "GET /api/clusters/{id}/resources", permission: auth.PermResourcesRead, handler: h.HandleListK8sResources, query: dynamicResourceQuery},
		{pattern: "GET /api/clusters/{id}/resources/all", permission: auth.PermResourcesRead, handler: h.HandleListAllK8sKindsResources, query: []querySpec{{"namespace", "string", false}}},
		{pattern: "GET /api/clusters/{id}/events", permission: auth.PermResourcesRead, handler: h.HandleListResourceEvents, query: []querySpec{{"kind", "string", true}, {"name", "string", true}, {"namespace", "string", false}}},
		{pattern: "DELETE /api/clusters/{id}/resources", permission: auth.PermResourcesWrite, handler: h.HandleDeleteK8sResource, query: append(dynamicResourceQuery, querySpec{"object", "string", true})},
		// Bilge (garbage collector): read-only scan + UID-matched cleanup.
		{pattern: "GET /api/clusters/{id}/garbage", permission: auth.PermResourcesRead, handler: h.HandleScanGarbage, query: []querySpec{{"minAgeHours", "integer", false}, {"minAgeMinutes", "integer", false}}},
		{pattern: "POST /api/clusters/{id}/garbage", permission: auth.PermResourcesWrite, handler: h.HandleDeleteGarbage, body: explicitBody(objSchema(map[string]any{"items": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}}, "items"), true)},
		{pattern: "PUT /api/clusters/{id}/garbage/settings", permission: auth.PermClustersSettings, handler: h.HandlePutGarbageSettings, body: explicitBody(objSchema(map[string]any{"enabled": boolProp(), "intervalMinutes": intProp()}, "enabled"), true)},
		// Backups tab (Velero): read-only listing + on-demand backup job.
		{pattern: "GET /api/clusters/{id}/backups", permission: auth.PermResourcesRead, handler: h.HandleListBackups},
		{pattern: "POST /api/clusters/{id}/backups", permission: auth.PermResourcesWrite, handler: h.HandleCreateBackup, body: explicitBody(objSchema(map[string]any{"includedNamespaces": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "ttl": strProp(), "storageLocation": strProp()}), false)},
		{pattern: "DELETE /api/clusters/{id}/backups/{name}", permission: auth.PermResourcesWrite, handler: h.HandleDeleteBackup, query: []querySpec{{"namespace", "string", false}}},
		{pattern: "GET /api/clusters/{id}/backups/{name}/contents", permission: auth.PermResourcesRead, handler: h.HandleBackupContents, query: []querySpec{{"namespace", "string", false}}},
		{pattern: "POST /api/clusters/{id}/backups/schedule", permission: auth.PermResourcesWrite, handler: h.HandleSetBackupSchedule, body: explicitBody(objSchema(map[string]any{"intervalMinutes": intProp()}, "intervalMinutes"), true)},
		{pattern: "POST /api/clusters/{id}/restores", permission: auth.PermResourcesWrite, handler: h.HandleCreateRestore, body: explicitBody(objSchema(map[string]any{"backupName": strProp(), "includedNamespaces": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "restorePVs": map[string]any{"type": "boolean"}}, "backupName"), true)},
		{pattern: "GET /api/clusters/{id}/pods/{namespace}/{pod}/logs", permission: auth.PermResourcesRead, handler: h.HandleGetPodLogs, query: []querySpec{{"container", "string", false}, {"tail", "integer", false}}},
		{pattern: "POST /api/clusters/{id}/nodes/{node}/{action}", permission: auth.PermNodesManage, handler: h.HandleNodeAction},
		{pattern: "PUT /api/clusters/{id}/resources", permission: auth.PermResourcesWrite, handler: h.HandleUpdateK8sResource, body: explicitBody(map[string]any{"type": "object", "additionalProperties": true}, true)},
		{pattern: "GET /api/clusters/{id}/logs", permission: auth.PermResourcesRead, handler: h.HandleGetResourceLogs, query: append(dynamicResourceQuery, querySpec{"object", "string", true}, querySpec{"pod", "string", false}, querySpec{"container", "string", false}, querySpec{"tail", "integer", false})},
		{pattern: "POST /api/clusters/{id}/start", permission: auth.PermClustersPower, handler: h.HandleStartCluster},
		{pattern: "POST /api/clusters/{id}/stop", permission: auth.PermClustersPower, handler: h.HandleStopCluster},
		{pattern: "GET /api/clusters/{id}/power", permission: auth.PermClustersRead, handler: h.HandleClusterPower},
		// Clusters
		{pattern: "GET /api/defaults", permission: auth.PermClustersCreate, handler: h.HandleDefaults},
		{pattern: "GET /api/clusters", permission: auth.PermClustersRead, handler: h.HandleListClusters},
		{pattern: "POST /api/clusters", permission: auth.PermClustersCreate, handler: h.HandleRegisterCluster, body: jsonBodyOf(api.DeployRequest{})},
		{pattern: "PUT /api/clusters/{id}/dns", permission: auth.PermClustersSettings, handler: h.HandleUpdateClusterDNS, body: explicitBody(objSchema(map[string]any{"domain": strProp(), "ingressAddress": strProp()}), true)},
		{pattern: "POST /api/clusters/{id}/clean", permission: auth.PermClustersDeploy, handler: h.HandleCleanCluster},
		{pattern: "POST /api/clusters/{id}/deploy", permission: auth.PermClustersDeploy, handler: h.HandleDeployByName, body: explicitBody(objSchema(map[string]any{"force": boolProp()}), false)},
		{pattern: "GET /api/clusters/{id}/quick", permission: auth.PermClustersRead, handler: h.HandleQuickInspect},
		{pattern: "GET /api/clusters/{id}/metrics/history", permission: auth.PermClustersRead, handler: h.HandleMetricHistory, query: []querySpec{{"range", "string", false}}},
		{pattern: "POST /api/clusters/{id}/nodes", permission: auth.PermNodesManage, handler: h.HandleAddNode, body: jsonBodyOf(handlers.AddNodeRequest{})},
		{pattern: "DELETE /api/clusters/{id}/nodes/{node}", permission: auth.PermNodesManage, handler: h.HandleDeleteNode},
		{pattern: "POST /api/clusters/{id}/nodes/bulk-delete", permission: auth.PermNodesManage, handler: h.HandleBulkDeleteNodes, body: explicitBody(objSchema(map[string]any{"nodes": map[string]any{"type": "array", "items": strProp()}}, "nodes"), true)},
		{pattern: "PUT /api/clusters/{id}/settings", permission: auth.PermClustersSettings, handler: h.HandleUpdateClusterSettings, body: jsonBodyOf(handlers.UpdateClusterSettingsRequest{})},
		{pattern: "POST /api/deploy", permission: auth.PermClustersDeploy, handler: h.HandleDeploy, body: jsonBodyOf(api.DeployRequest{})},
		{pattern: "DELETE /api/clusters/{id}", permission: auth.PermClustersDelete, handler: h.HandleDeleteCluster, body: explicitBody(objSchema(map[string]any{"cleanNodes": boolProp()}), false)},
		{pattern: "GET /api/kubeconfig/{id}", permission: auth.PermClustersKubeconfig, handler: h.HandleKubeconfigByName},
		{pattern: "POST /api/clusters/import", permission: auth.PermClustersCreate, handler: h.HandleImportCluster, body: jsonBodyOf(handlers.ImportClusterRequest{})},
		// Cluster blueprints (saved reusable cluster specs)
		{pattern: "GET /api/blueprints", permission: auth.PermBlueprintsRead, handler: h.HandleListBlueprints},
		{pattern: "POST /api/blueprints", permission: auth.PermBlueprintsWrite, handler: h.HandleCreateBlueprint, body: jsonBodyOf(model.ClusterBlueprint{})},
		{pattern: "GET /api/blueprints/{id}", permission: auth.PermBlueprintsRead, handler: h.HandleGetBlueprint},
		{pattern: "PUT /api/blueprints/{id}", permission: auth.PermBlueprintsWrite, handler: h.HandleUpdateBlueprint, body: jsonBodyOf(model.ClusterBlueprint{})},
		{pattern: "DELETE /api/blueprints/{id}", permission: auth.PermBlueprintsWrite, handler: h.HandleDeleteBlueprint},
		// Network inventory (underlay address pools)
		{pattern: "GET /api/networks", permission: auth.PermNetworksRead, handler: h.HandleListNetworkPools},
		{pattern: "POST /api/networks", permission: auth.PermNetworksWrite, handler: h.HandleCreateNetworkPool, body: jsonBodyOf(model.NetworkPool{})},
		{pattern: "GET /api/networks/{id}", permission: auth.PermNetworksRead, handler: h.HandleGetNetworkPool},
		{pattern: "PUT /api/networks/{id}", permission: auth.PermNetworksWrite, handler: h.HandleUpdateNetworkPool, body: jsonBodyOf(model.NetworkPool{})},
		{pattern: "DELETE /api/networks/{id}", permission: auth.PermNetworksWrite, handler: h.HandleDeleteNetworkPool},
		{pattern: "GET /api/networks/{id}/usage", permission: auth.PermNetworksRead, handler: h.HandleGetNetworkPoolUsage},
		// DNS zones and records (the same networks:read/write permissions)
		{pattern: "GET /api/dns/zones", permission: auth.PermNetworksRead, handler: h.HandleListDNSZones},
		{pattern: "POST /api/dns/zones", permission: auth.PermNetworksWrite, handler: h.HandleCreateDNSZone, body: explicitBody(objSchema(map[string]any{"domain": strProp(), "primaryNs": strProp(), "adminEmail": strProp()}, "domain"), true)},
		{pattern: "GET /api/dns/zones/{domain}", permission: auth.PermNetworksRead, handler: h.HandleGetDNSZone},
		{pattern: "PUT /api/dns/zones/{domain}", permission: auth.PermNetworksWrite, handler: h.HandleUpdateDNSZone, body: explicitBody(objSchema(map[string]any{"primaryNs": strProp(), "adminEmail": strProp(), "refresh": intProp(), "retry": intProp(), "expire": intProp(), "minimum": intProp(), "ptrEnabled": boolProp()}), false)},
		{pattern: "DELETE /api/dns/zones/{domain}", permission: auth.PermNetworksWrite, handler: h.HandleDeleteDNSZone},
		{pattern: "GET /api/dns/zones/{domain}/export", permission: auth.PermNetworksRead, handler: h.HandleExportDNSZone},
		{pattern: "POST /api/dns/zones/{domain}/sync-app-hosts", permission: auth.PermNetworksWrite, handler: h.HandleSyncDNSAppHosts},
		{pattern: "GET /api/dns/records", permission: auth.PermNetworksRead, handler: h.HandleListDNSRecords, query: []querySpec{{"domain", "string", false}}},
		{pattern: "POST /api/dns/records", permission: auth.PermNetworksWrite, handler: h.HandleCreateDNSRecord, body: jsonBodyOf(model.DNSRecord{})},
		{pattern: "PUT /api/dns/records/{id}", permission: auth.PermNetworksWrite, handler: h.HandleUpdateDNSRecord, body: jsonBodyOf(model.DNSRecord{})},
		{pattern: "DELETE /api/dns/records/{id}", permission: auth.PermNetworksWrite, handler: h.HandleDeleteDNSRecord},
		{pattern: "GET /api/dns/reverse/{id}", permission: auth.PermNetworksRead, handler: h.HandleGetReverseZone},
		{pattern: "GET /api/dns/reverse/{id}/export", permission: auth.PermNetworksRead, handler: h.HandleExportReverseZone},
		// Drydocks (plugins)
		{pattern: "GET /api/drydocks", permission: auth.PermDrydocksRead, handler: h.HandleListDrydocks},
		{pattern: "POST /api/drydocks", permission: auth.PermDrydocksManage, handler: h.HandleInstallDrydock, body: multipartBody(objSchema(map[string]any{"binary": binaryProp(), "name": strProp()}, "binary"))},
		{pattern: "DELETE /api/drydocks/{name}", permission: auth.PermDrydocksManage, handler: h.HandleRemoveDrydock},
		// Authentication
		{pattern: "POST /api/auth/login", public: true, handler: s.handleLogin, body: jsonBodyOf(loginRequest{})},
		{pattern: "GET /api/auth/providers", public: true, handler: s.handleProviders},
		{pattern: "GET /api/auth/me", handler: s.handleMe},
		{pattern: "PUT /api/auth/me", handler: s.handleUpdateMeProfile},
		{pattern: "POST /api/auth/me/avatar", handler: s.handleUploadAvatar},
		{pattern: "DELETE /api/auth/me/avatar", handler: s.handleDeleteAvatar},
		{pattern: "GET /api/auth/me/avatar", handler: s.handleServeAvatar},
		{pattern: "POST /api/auth/logout", handler: s.handleLogout},
		{pattern: "POST /api/auth/tokens", handler: s.handleCreateToken},
		{pattern: "POST /api/auth/exec-token", permission: auth.PermQuartermasterUse, handler: s.handleExecToken, body: explicitBody(objSchema(map[string]any{"issuer": strProp(), "clientId": strProp()}, "issuer"), true)},
		{pattern: "GET /api/auth/tokens", handler: s.handleListTokens},
		{pattern: "DELETE /api/auth/tokens/{id}", handler: s.handleRevokeToken},
		// Managed directory (internal users/groups; users:read/write)
		{pattern: "GET /api/permissions", permission: auth.PermUsersRead, handler: s.handleListPermissions},
		{pattern: "GET /api/users", permission: auth.PermUsersRead, handler: s.handleListUsers},
		{pattern: "POST /api/users", permission: auth.PermUsersWrite, handler: s.handleCreateUser, body: jsonBodyOf(userRequest{})},
		{pattern: "PUT /api/users/{id}", permission: auth.PermUsersWrite, handler: s.handleUpdateUser, body: jsonBodyOf(userRequest{})},
		{pattern: "DELETE /api/users/{id}", permission: auth.PermUsersWrite, handler: s.handleDeleteUser},
		{pattern: "GET /api/users/{id}/tokens", permission: auth.PermUsersRead, handler: s.handleListUserTokens},
		{pattern: "DELETE /api/users/{id}/tokens/{tokenId}", permission: auth.PermUsersWrite, handler: s.handleRevokeUserToken},
		{pattern: "GET /api/groups", permission: auth.PermUsersRead, handler: s.handleListGroups},
		{pattern: "POST /api/groups", permission: auth.PermUsersWrite, handler: s.handleCreateGroup, body: jsonBodyOf(groupRequest{})},
		{pattern: "PUT /api/groups/{name}", permission: auth.PermUsersWrite, handler: s.handleUpdateGroup, body: jsonBodyOf(groupRequest{})},
		{pattern: "DELETE /api/groups/{name}", permission: auth.PermUsersWrite, handler: s.handleDeleteGroup},
		{pattern: "GET /auth/login", public: true, handler: s.handleOIDCLogin},
		{pattern: "GET /auth/callback", public: true, handler: s.handleOIDCCallback, query: []querySpec{{"code", "string", true}, {"state", "string", true}}},
		// OIDC broker for cluster connections (session required)
		{pattern: "POST /api/auth/oidc/broker/start", handler: s.handleOIDCBrokerStart},
		{pattern: "GET /api/auth/oidc/broker/start", handler: s.handleOIDCBrokerStart},
		{pattern: "GET /api/auth/oidc/broker/callback", handler: s.handleOIDCBrokerCallback, query: []querySpec{{"code", "string", true}, {"state", "string", true}}},
		{pattern: "GET /api/auth/oidc/info", handler: s.handleOIDCInfo},
		// Connect a cluster via OIDC exec credential (brokered)
		{pattern: "POST /api/clusters/oidc/connect", permission: auth.PermClustersCreate, handler: h.HandleConnectOIDCCluster, body: explicitBody(objSchema(map[string]any{"name": strProp(), "server": strProp(), "issuer": strProp(), "clientId": strProp(), "domain": strProp(), "certificateAuthorityData": strProp(), "insecureSkipTlsVerify": boolProp()}, "name", "issuer"), true)},
		// Webhook token authentication (apiserver TokenReview + mint)
		{pattern: "POST /api/webhook/tokenreview", public: true, handler: s.handleWebhookTokenReview},
		// ExternalDNS webhook provider: the path token authenticates the
		// client (ExternalDNS sends no custom headers); see
		// handlers/dns_webhook.go.
		{pattern: "GET /api/webhook/externaldns/{token}", public: true, handler: h.HandleExternalDNSNegotiate},
		{pattern: "GET /api/webhook/externaldns/{token}/healthz", public: true, handler: h.HandleExternalDNSHealth},
		{pattern: "GET /api/webhook/externaldns/{token}/records", public: true, handler: h.HandleExternalDNSRecordsList},
		{pattern: "POST /api/webhook/externaldns/{token}/records", public: true, handler: h.HandleExternalDNSRecordsApply, body: explicitBody(objSchema(map[string]any{
			"create":    map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
			"updateOld": map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
			"updateNew": map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
			"delete":    map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
		}), true)},
		{pattern: "POST /api/webhook/externaldns/{token}/adjustendpoints", public: true, handler: h.HandleExternalDNSAdjustEndpoints, body: explicitBody(map[string]any{"type": "array", "items": map[string]any{"type": "object"}}, true)},
		{pattern: "POST /api/clusters/{id}/webhook-kubeconfig", permission: auth.PermClustersKubeconfig, handler: s.handleMintWebhookKubeconfig, body: explicitBody(objSchema(map[string]any{"server": strProp()}), false)},
		// Global settings (persisted; see backend/settings.go)
		{pattern: "GET /api/settings", permission: auth.PermSettingsRead, handler: s.handleGetSettings},
		{pattern: "PUT /api/settings", permission: auth.PermSettingsWrite, handler: s.handlePutSettings, body: jsonBodyOf(settings.Settings{})},
		// TLS management (Settings → Server & Logging)
		{pattern: "GET /api/settings/tls", permission: auth.PermSettingsRead, handler: s.handleGetTLS},
		{pattern: "PUT /api/settings/tls", permission: auth.PermSettingsWrite, handler: s.handlePutTLS, body: explicitBody(objSchema(map[string]any{
			"cert": strProp(), "key": strProp(), "warnDays": intProp(), "criticalDays": intProp(),
		}), false)},
		// Bare-metal host inventory (cluster Nodes tab; fixed
		// physical hosts added to clusters manually, never autoscaled)
		{pattern: "GET /api/baremetal-hosts", permission: auth.PermBareMetalRead, handler: h.HandleListBareMetalHosts},
		{pattern: "POST /api/baremetal-hosts", permission: auth.PermBareMetalWrite, handler: h.HandleCreateBareMetalHost, body: explicitBody(objSchema(map[string]any{"hostname": strProp(), "address": strProp(), "sshUser": strProp(), "sshPassword": strProp(), "sshKey": strProp(), "labels": map[string]any{"type": "object", "additionalProperties": strProp()}, "notes": strProp()}, "hostname", "address"), true)},
		{pattern: "PUT /api/baremetal-hosts/{id}", permission: auth.PermBareMetalWrite, handler: h.HandleUpdateBareMetalHost, body: explicitBody(objSchema(map[string]any{"state": strProp(), "address": strProp(), "sshUser": strProp(), "sshPassword": strProp(), "sshKey": strProp(), "labels": map[string]any{"type": "object", "additionalProperties": strProp()}, "notes": strProp()}), true)},
		{pattern: "DELETE /api/baremetal-hosts/{id}", permission: auth.PermBareMetalWrite, handler: h.HandleDeleteBareMetalHost},
		// Manual bare-metal node add (hosts are never autoscaled)
		{pattern: "POST /api/clusters/{id}/baremetal-nodes", permission: auth.PermNodesManage, handler: h.HandleAddBaremetalNode, body: explicitBody(objSchema(map[string]any{"hostId": strProp()}, "hostId"), true)},
		// Domains: list + per-domain inspection (clusters, installed
		// apps, operating users) and managed domain records
		{pattern: "GET /api/domains", permission: auth.PermDomainsRead, handler: h.HandleListDomains},
		{pattern: "POST /api/domains", permission: auth.PermDomainsWrite, handler: h.HandleCreateDomain, body: explicitBody(objSchema(map[string]any{"name": strProp(), "description": strProp(), "users": map[string]any{"type": "array", "items": strProp()}, "groups": map[string]any{"type": "array", "items": strProp()}, "localGroups": map[string]any{"type": "array", "items": strProp()}}, "name"), true)},
		{pattern: "GET /api/domains/{domain}", permission: auth.PermDomainsRead, handler: h.HandleGetDomain},
		{pattern: "PUT /api/domains/{domain}", permission: auth.PermDomainsWrite, handler: h.HandleUpdateDomain, body: jsonBodyOf(handlers.UpdateDomainRequest{})},
		{pattern: "DELETE /api/domains/{domain}", permission: auth.PermDomainsWrite, handler: h.HandleDeleteDomain},
		// Job control
		{pattern: "GET /api/jobs", permission: auth.PermJobsRead, handler: s.handleListJobs, query: []querySpec{{"cluster", "string", false}, {"domain", "string", false}, {"user", "string", false}, {"state", "string", false}, {"sort", "string", false}, {"dir", "string", false}, {"limit", "integer", false}, {"offset", "integer", false}, {"from", "string", false}, {"to", "string", false}}},
		{pattern: "GET /api/jobs/export", permission: auth.PermJobsRead, handler: s.handleExportJobs, query: []querySpec{{"format", "string", false}, {"cluster", "string", false}, {"domain", "string", false}, {"user", "string", false}, {"state", "string", false}, {"sort", "string", false}, {"dir", "string", false}, {"from", "string", false}, {"to", "string", false}}},
		{pattern: "GET /api/quartermasters", permission: auth.PermQuartermasterRead, handler: s.handleListQuartermasters},
		{pattern: "POST /api/quartermasters", permission: auth.PermQuartermasterWrite, handler: s.handleCreateQuartermaster},
		{pattern: "GET /api/quartermasters/{id}", permission: auth.PermQuartermasterRead, handler: s.handleGetQuartermaster},
		{pattern: "POST /api/quartermasters/{id}/rotate", permission: auth.PermQuartermasterWrite, handler: s.handleRotateQuartermaster},
		{pattern: "PUT /api/quartermasters/{id}/metadata", permission: auth.PermQuartermasterWrite, handler: s.handleSetQuartermasterMetadata, body: explicitBody(objSchema(map[string]any{"expiresAt": strProp(), "rotateAfterDays": intProp()}), false)},
		{pattern: "GET /api/quartermasters/{id}/references", permission: auth.PermQuartermasterRead, handler: s.handleGetQuartermasterReferences},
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
		{pattern: "GET /api/monitoring/history", permission: auth.PermClustersRead, handler: h.HandleMonitoringHistory, query: []querySpec{{"range", "string", false}, {"domain", "string", false}}},
		// UI console: run harbormaster CLI subcommands server-side with
		// the caller's credentials forwarded (see console.go)
		{pattern: "POST /api/console/exec", handler: s.handleConsoleExec},
		// Barrelmen (alerting plugins; see handlers/barrelmen.go).
		// Plugin management + the HarborMaster-global scope are gated
		// by barrelmen:read/write; per-cluster and per-domain scopes
		// have their own permissions (the global ones imply them).
		{pattern: "GET /api/barrelmen", permission: auth.PermBarrelmenRead, handler: h.HandleListBarrelmen},
		{pattern: "POST /api/barrelmen", permission: auth.PermBarrelmenManage, handler: h.HandleInstallBarrelman, body: multipartBody(objSchema(map[string]any{"binary": map[string]any{"type": "string", "format": "binary"}, "readme": map[string]any{"type": "string", "format": "binary"}}, "binary"))},
		{pattern: "DELETE /api/barrelmen/{name}", permission: auth.PermBarrelmenManage, handler: h.HandleRemoveBarrelman},
		{pattern: "POST /api/barrelmen/{name}/test", permission: auth.PermBarrelmenWrite, handler: h.HandleTestBarrelman, body: explicitBody(objSchema(map[string]any{"title": strProp(), "body": strProp(), "severity": strProp(), "clusterId": strProp(), "clusterName": strProp(), "domain": strProp()}), false)},
		{pattern: "GET /api/clusters/{id}/barrelmen", permission: auth.PermBarrelmenClusterRead, handler: h.HandleGetClusterBarrelmen},
		{pattern: "PUT /api/clusters/{id}/barrelmen", permission: auth.PermBarrelmenClusterWrite, handler: h.HandlePutClusterBarrelmen},
		{pattern: "POST /api/clusters/{id}/barrelmen/{name}/test", permission: auth.PermBarrelmenClusterWrite, handler: h.HandleTestClusterBarrelman, body: explicitBody(objSchema(map[string]any{"title": strProp(), "body": strProp(), "severity": strProp(), "clusterId": strProp(), "clusterName": strProp(), "domain": strProp()}), false)},
		{pattern: "GET /api/domains/{domain}/barrelmen", permission: auth.PermBarrelmenDomainRead, handler: h.HandleGetDomainBarrelmen},
		{pattern: "PUT /api/domains/{domain}/barrelmen", permission: auth.PermBarrelmenDomainWrite, handler: h.HandlePutDomainBarrelmen},
		{pattern: "POST /api/domains/{domain}/barrelmen/{name}/test", permission: auth.PermBarrelmenDomainWrite, handler: h.HandleTestDomainBarrelman, body: explicitBody(objSchema(map[string]any{"title": strProp(), "body": strProp(), "severity": strProp(), "clusterId": strProp(), "clusterName": strProp(), "domain": strProp()}), false)},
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
