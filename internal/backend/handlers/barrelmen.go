package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/api"
	"github.com/goharbormaster/harbormaster/internal/barrelmen"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

// Barrelmen (alerting plugins) HTTP handlers: list (built-in log
// sink + discovered RPC plugins under plugins/barrelmen/), install
// via multipart upload (validated by launching the plugin and
// querying its schema, like drydocks), remove, and test-send.

func (s *Server) barrelmenDir() string {
	return filepath.Join(s.cfg.BarrelmenDir, runtime.GOOS, runtime.GOARCH)
}

// SetBarrelmenConfig swaps the live barrelman configuration
// (enabled flag, per-barrelman connection values, routing rules).
func (s *Server) SetBarrelmenConfig(enabled bool, configs map[string]map[string]string, rules []model.BarrelmanRule, reminderIntervalMinutes int) {
	if s.barrelmen != nil {
		s.barrelmen.SetConfig(enabled, configs, rules, reminderIntervalMinutes)
	}
}

// DispatchAlert routes one alert through the barrelman rules;
// delivery failures are logged, never returned (callers are job
// hooks that must not fail because notification failed). The alert
// is enriched with the cluster's domain (when known) so domain
// scopes and domain rule filters can match it.
func (s *Server) DispatchAlert(alert model.Alert) {
	if s.barrelmen == nil {
		return
	}
	s.enrichAlertDomain(context.Background(), &alert)
	failed := 0
	for _, d := range s.barrelmen.Dispatch(alert) {
		if d.Error != "" {
			failed++
			slog.Warn("barrelman delivery failed", "rule", d.Rule, "target", d.Target, "error", d.Error)
		}
	}
	// Surface delivery failures (once - a failed delivery-failed alert is
	// only logged, never re-dispatched).
	if failed > 0 && alert.Event != "barrelman.delivery-failed" {
		go s.DispatchAlert(model.Alert{
			Event:     "barrelman.delivery-failed",
			Severity:  "warning",
			Title:     "Barrelman delivery failed",
			Body:      fmt.Sprintf("%d delivery attempt(s) failed for %q", failed, alert.Event),
			Timestamp: time.Now().UTC(),
			Labels:    map[string]string{"event": alert.Event},
		})
	}
}

// dispatchEvent raises a barrelman alert for an operational event
// (cluster imported/deleted/degraded, app uninstalled, node action,
// plugin installed/removed, Pluto scan, …). rec may be nil for
// cluster-less events (plugin installs). Delivery is asynchronous
// and failure-silent (see DispatchAlert); the domain is enriched
// at dispatch time from the cluster record.
func (s *Server) dispatchEvent(event, severity, title, body, action string, rec *model.ClusterRecord, labels map[string]string) {
	if s.barrelmen == nil {
		return
	}
	alert := model.Alert{
		Event: event, Severity: severity, Title: title, Body: body,
		Action: action, Timestamp: time.Now().UTC(),
		Labels: map[string]string{"action": action},
	}
	for k, v := range labels {
		alert.Labels[k] = v
	}
	if rec != nil {
		alert.ClusterID = rec.ID
		alert.ClusterName = rec.Name
		alert.Domain = domainOf(*rec)
	}
	go s.DispatchAlert(alert)
}

// enrichAlertDomain fills the alert's domain (and ClusterID/Name
// when only one is known) from the cluster store. Best-effort: a
// lookup failure leaves the alert unchanged.
func (s *Server) enrichAlertDomain(ctx context.Context, alert *model.Alert) {
	if alert.Domain != "" && alert.ClusterID != "" {
		return
	}
	ref := strings.TrimSpace(alert.ClusterID)
	if ref == "" {
		ref = strings.TrimSpace(alert.ClusterName)
	}
	if ref == "" || s.store == nil {
		return
	}
	rec, err := s.resolveCluster(ctx, ref)
	if err != nil {
		return
	}
	if alert.ClusterID == "" {
		alert.ClusterID = rec.ID
	}
	if alert.ClusterName == "" {
		alert.ClusterName = rec.Name
	}
	if alert.Domain == "" {
		alert.Domain = domainOf(rec)
	}
}

// refreshBarrelmenScopes reloads the per-cluster and per-domain
// barrelman scope configs from the stores into the live manager
// (startup; the scoped PUT endpoints update the manager directly).
func (s *Server) refreshBarrelmenScopes(ctx context.Context) {
	if s.barrelmen == nil {
		return
	}
	clusters := map[string]model.BarrelmanScopeConfig{}
	if s.store != nil {
		if recs, err := s.store.List(ctx); err != nil {
			slog.Warn("load cluster barrelmen scopes failed", "error", err)
		} else {
			for _, rec := range recs {
				if !rec.Config.Barrelmen.IsEmpty() {
					clusters[rec.ID] = rec.Config.Barrelmen
				}
			}
		}
	}
	domains := map[string]model.BarrelmanScopeConfig{}
	if s.domains != nil {
		if stored, err := s.domains.List(ctx); err != nil {
			slog.Warn("load domain barrelmen scopes failed", "error", err)
		} else {
			for _, d := range stored {
				if !d.Barrelmen.IsEmpty() {
					domains[d.Name] = d.Barrelmen
				}
			}
		}
	}
	s.barrelmen.SetScopedConfigs(clusters, domains)
}

func (s *Server) HandleListBarrelmen(w http.ResponseWriter, r *http.Request) {
	list := []api.BarrelmanInfo{
		{
			Name:    barrelmen.BuiltinLogName,
			OS:      runtime.GOOS,
			Arch:    runtime.GOARCH,
			Schema:  barrelmen.LogSchema,
			Builtin: true,
		},
	}
	dir := s.barrelmenDir()
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, entry := range entries {
		if !isBarrelmanPluginEntry(entry) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		list = append(list, s.buildBarrelmanInfo(dir, entry.Name(), info.Size()))
	}
	s.annotateBarrelmanScopes(r.Context(), list)
	writeJSON(w, http.StatusOK, list)
}

// annotateBarrelmanScopes fills ConfiguredScopes on each barrelman:
// the global scope, and every domain/cluster scope defining a
// connection config for it ("domain:<name>" / "cluster:<name>").
func (s *Server) annotateBarrelmanScopes(ctx context.Context, list []api.BarrelmanInfo) {
	byName := make(map[string][]string)
	add := func(name, scope string) {
		byName[name] = append(byName[name], scope)
	}
	if s.barrelmen != nil {
		for _, name := range s.barrelmen.GlobalConfigNames() {
			add(name, model.BarrelmanScopeGlobal)
		}
	}
	if s.store != nil {
		if recs, err := s.store.List(ctx); err == nil {
			for _, rec := range recs {
				for name := range rec.Config.Barrelmen.Configs {
					add(name, model.BarrelmanScopeCluster+":"+rec.Name)
				}
			}
		}
	}
	if s.domains != nil {
		if stored, err := s.domains.List(ctx); err == nil {
			for _, d := range stored {
				for name := range d.Barrelmen.Configs {
					add(name, model.BarrelmanScopeDomain+":"+d.Name)
				}
			}
		}
	}
	for i := range list {
		if scopes, ok := byName[list[i].Name]; ok {
			sort.Strings(scopes)
			list[i].ConfiguredScopes = scopes
		}
	}
}

func (s *Server) buildBarrelmanInfo(dir, filename string, size int64) api.BarrelmanInfo {
	name := pluginStem(filename)
	fullPath := filepath.Join(dir, filename)
	var desc string
	if mdBytes, err := os.ReadFile(filepath.Join(dir, name+".md")); err == nil {
		desc = strings.TrimSpace(string(mdBytes))
	}
	schema, err := barrelmen.LoadBarrelmanSchema(s.cfg.BarrelmenDir, name)
	if err != nil {
		slog.Warn("failed to load barrelman schema", "barrelman", name, "error", err)
		schema = []model.ConnFieldSchema{}
	}
	if schema == nil {
		schema = []model.ConnFieldSchema{}
	}
	return api.BarrelmanInfo{
		Name:        name,
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
		Path:        fullPath,
		SizeBytes:   size,
		Description: desc,
		Schema:      schema,
	}
}

func (s *Server) HandleInstallBarrelman(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxDrydockUploadSize)
	if err := r.ParseMultipartForm(maxDrydockUploadSize); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form: "+err.Error())
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	file, header, err := r.FormFile("binary")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing 'binary' file field")
		return
	}
	defer file.Close()

	name, err := resolveDrydockName(r.FormValue("name"), header.Filename)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if name == barrelmen.BuiltinLogName {
		writeError(w, http.StatusBadRequest, "name \"log\" is reserved for the built-in log barrelman")
		return
	}

	dir := s.barrelmenDir()
	dstPath, schema, err := stageAndInstallBarrelman(dir, name, file)
	if err != nil {
		if errors.Is(err, errPluginValidationFail) {
			slog.Warn("rejected invalid barrelman plugin upload", "name", name, "error", err)
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	saveOptionalDrydockReadme(r, dir, name)

	slog.Info("validated and installed barrelman plugin", "name", name, "fields", len(schema))
	s.dispatchEvent("plugin.installed", "info", fmt.Sprintf("Barrelman plugin %q installed", name), "", "plugin", nil,
		map[string]string{"kind": "barrelman", "plugin": name})
	writeJSON(w, http.StatusCreated, map[string]any{
		"status": "installed",
		"name":   name,
		"path":   dstPath,
		"schema": schema,
	})
}

func stageAndInstallBarrelman(dir, name string, src io.Reader) (string, []model.ConnFieldSchema, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", nil, err
	}
	tmpFile, err := os.CreateTemp(dir, tempDrydockPrefix+"validate-*"+model.BarrelmanBinaryExt)
	if err != nil {
		return "", nil, fmt.Errorf("creating temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer func() {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := io.Copy(tmpFile, src); err != nil {
		_ = tmpFile.Close()
		return "", nil, fmt.Errorf("saving upload: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return "", nil, fmt.Errorf("closing temp file: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return "", nil, fmt.Errorf("chmod temp file: %w", err)
	}
	schema, err := barrelmen.ValidateBarrelmanFile(tmpPath)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", errPluginValidationFail, err)
	}
	dstPath := filepath.Join(dir, name+model.BarrelmanBinaryExt)
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return "", nil, fmt.Errorf("activating barrelman plugin: %w", err)
	}
	tmpPath = ""
	if schema == nil {
		schema = []model.ConnFieldSchema{}
	}
	return dstPath, schema, nil
}

func (s *Server) HandleRemoveBarrelman(w http.ResponseWriter, r *http.Request) {
	name, err := sanitizeDrydockName(r.PathValue("name"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if name == barrelmen.BuiltinLogName {
		writeError(w, http.StatusBadRequest, "the built-in log barrelman cannot be removed")
		return
	}
	dir := s.barrelmenDir()
	binPath := filepath.Join(dir, name+model.BarrelmanBinaryExt)
	if _, err := os.Stat(binPath); os.IsNotExist(err) {
		writeError(w, http.StatusNotFound, fmt.Sprintf("barrelman %q not found", name))
		return
	}
	if err := os.Remove(binPath); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = os.Remove(filepath.Join(dir, name+".md"))
	s.dispatchEvent("plugin.removed", "warning", fmt.Sprintf("Barrelman plugin %q removed", name), "", "plugin", nil,
		map[string]string{"kind": "barrelman", "plugin": name})
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed", "name": name})
}

type barrelmanTestRequest struct {
	Title       string `json:"title"`
	Body        string `json:"body"`
	Severity    string `json:"severity"`
	ClusterID   string `json:"clusterId"`
	ClusterName string `json:"clusterName"`
	Domain      string `json:"domain"`
}

func (s *Server) HandleTestBarrelman(w http.ResponseWriter, r *http.Request) {
	name, err := sanitizeDrydockName(r.PathValue("name"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.barrelmen == nil {
		writeError(w, http.StatusBadRequest, "barrelmen are disabled — enable them in Settings → Barrelmen first")
		return
	}
	var req barrelmanTestRequest
	if body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10)); len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON payload: "+err.Error())
			return
		}
	}
	// The scope follows the alert's addressing: a cluster test rides
	// the cluster scope (inheriting domain/global configs), a domain
	// test the domain scope, anything else the global scope.
	scope := model.BarrelmanScopeGlobal
	if req.ClusterID != "" || req.ClusterName != "" {
		scope = model.BarrelmanScopeCluster
	} else if req.Domain != "" {
		scope = model.BarrelmanScopeDomain
	}
	s.sendBarrelmanTest(w, r, name, scope, req, nil)
}

// sendBarrelmanTest delivers one test alert through a scope. When
// scopeRec/cluster or domainOverride is set (the scoped endpoints),
// the alert is pinned to that cluster/domain.
func (s *Server) sendBarrelmanTest(w http.ResponseWriter, r *http.Request, name, scope string, req barrelmanTestRequest, pin *model.ClusterRecord) {
	severity := req.Severity
	if severity == "" {
		severity = "warning"
	}
	title := req.Title
	if title == "" {
		title = "HarborMaster barrelman test"
	}
	body := req.Body
	if body == "" {
		body = fmt.Sprintf("This is a test alert from the %q barrelman.", name)
	}
	alert := model.Alert{
		Event: "test", Severity: severity, Title: title, Body: body,
		ClusterID: req.ClusterID, ClusterName: req.ClusterName, Domain: req.Domain,
		Timestamp: time.Now().UTC(),
	}
	if pin != nil {
		alert.ClusterID = pin.ID
		alert.ClusterName = pin.Name
		alert.Domain = domainOf(*pin)
	}
	s.enrichAlertDomain(r.Context(), &alert)
	if s.barrelmen == nil || !s.barrelmen.ScopeEnabledFor(alert, scope) {
		writeError(w, http.StatusBadRequest, "barrelmen are disabled for this scope — enable the "+scope+" barrelmen first")
		return
	}
	if err := s.barrelmen.DeliverToScoped(name, alert, scope); err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("barrelman %q delivery failed: %v", name, err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "sent", "barrelman": name, "scope": scope})
}

// --- Scoped barrelmen (per-cluster / per-domain) -------------------
//
// Each scope carries its own barrelman settings (enabled flag,
// per-barrelman connection configs — a scope may add a barrelman
// instance of its own — and routing rules), stored on the cluster
// record / the managed domain record. Secrets are write-only here
// exactly like the global settings section: GET returns the
// redaction sentinel, PUT treats empty/sentinel secret values as
// "keep the stored one".

// barrelmanScopeResponse is the wire shape of one scope's config.
// Scopes are unique: the response carries exactly this scope's own
// settings (redacted), never another scope's.
type barrelmanScopeResponse struct {
	Scope     string `json:"scope"`
	ClusterID string `json:"clusterId,omitempty"`
	Domain    string `json:"domain,omitempty"`
	model.BarrelmanScopeConfig
}

func (s *Server) barrelmanScopeJSON(scope, clusterID, domain string, cfg model.BarrelmanScopeConfig) barrelmanScopeResponse {
	return barrelmanScopeResponse{
		Scope:                scope,
		ClusterID:            clusterID,
		Domain:               domain,
		BarrelmanScopeConfig: barrelmen.RedactBarrelmanScopeConfig(cfg),
	}
}

func decodeBarrelmanScopeRequest(w http.ResponseWriter, r *http.Request) (model.BarrelmanScopeConfig, bool) {
	var req model.BarrelmanScopeConfig
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return model.BarrelmanScopeConfig{}, false
	}
	if err := barrelmen.ValidateBarrelmanScopeConfig(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return model.BarrelmanScopeConfig{}, false
	}
	return req, true
}

func (s *Server) HandleGetClusterBarrelmen(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.barrelmanScopeJSON(model.BarrelmanScopeCluster, rec.ID, domainOf(rec), rec.Config.Barrelmen))
}

func (s *Server) HandlePutClusterBarrelmen(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	req, ok := decodeBarrelmanScopeRequest(w, r)
	if !ok {
		return
	}
	rec.Config.Barrelmen = barrelmen.MergeBarrelmanScopeSecrets(req, rec.Config.Barrelmen)
	if err := s.store.Upsert(r.Context(), rec); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save cluster barrelmen: "+err.Error())
		return
	}
	if s.barrelmen != nil {
		s.barrelmen.SetClusterScope(rec.ID, rec.Config.Barrelmen)
	}
	writeJSON(w, http.StatusOK, s.barrelmanScopeJSON(model.BarrelmanScopeCluster, rec.ID, domainOf(rec), rec.Config.Barrelmen))
}

func (s *Server) HandleTestClusterBarrelman(w http.ResponseWriter, r *http.Request) {
	name, err := sanitizeDrydockName(r.PathValue("name"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rec, ok := s.getClusterRecord(w, r)
	if !ok {
		return
	}
	var req barrelmanTestRequest
	if body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10)); len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON payload: "+err.Error())
			return
		}
	}
	s.sendBarrelmanTest(w, r, name, model.BarrelmanScopeCluster, req, &rec)
}

// domainBarrelmenRecord loads the managed domain record for a
// barrelmen scope (creating the in-memory record when the domain
// is only implicit — a PUT then persists it as managed).
func (s *Server) domainBarrelmenRecord(ctx context.Context, want string) (model.Domain, bool) {
	name, err := normalizeDomainName(want)
	if err != nil {
		return model.Domain{}, false
	}
	if s.domains != nil {
		if d, derr := s.domains.GetByName(ctx, name); derr == nil {
			return d, true
		} else if !errors.Is(derr, storage.ErrDomainNotFound) {
			slog.Warn("load domain for barrelmen scope failed", "domain", name, "error", derr)
		}
	}
	now := time.Now()
	return model.Domain{Name: name, CreatedAt: now, UpdatedAt: now}, true
}

func (s *Server) HandleGetDomainBarrelmen(w http.ResponseWriter, r *http.Request) {
	want := strings.TrimSpace(r.PathValue("domain"))
	dom, ok := s.domainBarrelmenRecord(r.Context(), want)
	if !ok {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid domain name %q", want))
		return
	}
	writeJSON(w, http.StatusOK, s.barrelmanScopeJSON(model.BarrelmanScopeDomain, "", dom.Name, dom.Barrelmen))
}

func (s *Server) HandlePutDomainBarrelmen(w http.ResponseWriter, r *http.Request) {
	if s.domains == nil {
		writeError(w, http.StatusInternalServerError, "domain store is not available")
		return
	}
	want := strings.TrimSpace(r.PathValue("domain"))
	dom, ok := s.domainBarrelmenRecord(r.Context(), want)
	if !ok {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid domain name %q", want))
		return
	}
	req, ok := decodeBarrelmanScopeRequest(w, r)
	if !ok {
		return
	}
	dom.Barrelmen = barrelmen.MergeBarrelmanScopeSecrets(req, dom.Barrelmen)
	dom.UpdatedAt = time.Now()
	if err := s.domains.Upsert(r.Context(), dom); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save domain barrelmen: "+err.Error())
		return
	}
	if s.barrelmen != nil {
		s.barrelmen.SetDomainScope(dom.Name, dom.Barrelmen)
	}
	writeJSON(w, http.StatusOK, s.barrelmanScopeJSON(model.BarrelmanScopeDomain, "", dom.Name, dom.Barrelmen))
}

func (s *Server) HandleTestDomainBarrelman(w http.ResponseWriter, r *http.Request) {
	name, err := sanitizeDrydockName(r.PathValue("name"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	want := strings.TrimSpace(r.PathValue("domain"))
	dom, ok := s.domainBarrelmenRecord(r.Context(), want)
	if !ok {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid domain name %q", want))
		return
	}
	var req barrelmanTestRequest
	if body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10)); len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON payload: "+err.Error())
			return
		}
	}
	req.Domain = dom.Name
	s.sendBarrelmanTest(w, r, name, model.BarrelmanScopeDomain, req, nil)
}
