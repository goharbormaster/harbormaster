package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/goharbormaster/harbormaster/internal/auth"
	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/logger"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/settings"
)

// Settings API (settings:read / settings:write permissions):
//
//   GET /api/settings  -> {settings (redacted), requiresRestart:[...]}
//   PUT /api/settings  -> validate, persist via the configured
//                         settings store (settings.json file or the
//                         hm_settings table, per the store DSN),
//                         apply live (auth/RBAC rebuild, OIDC provider
//                         rediscovery, LDAP reachability check,
//                         log level), and report
//                         restart-required fields (addr/store).
//
// The OIDC client secret and LDAP bind password are write-only:
// responses carry the "********" sentinel, and submitting it (or "")
// keeps the stored secret.

type settingsResponse struct {
	Settings        settings.Settings `json:"settings"`
	RequiresRestart []string          `json:"requiresRestart"`
	// Pluto is the currently resolved Pluto binary status (Settings
	// → Pluto tab), when the handlers server is available.
	Pluto any `json:"pluto,omitempty"`
	// Trivy is the currently resolved Trivy binary status (Settings
	// → Trivy tab), when the handlers server is available.
	Trivy any `json:"trivy,omitempty"`
}

func writeSettingsJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// loadPersistedSettings returns the persisted settings, or the effective
// config snapshot when no file exists yet.
func (s *Server) loadPersistedSettings() (settings.Settings, error) {
	cfg := s.configSnapshot()
	if s.settingsStore != nil {
		st, exists, err := s.settingsStore.Load()
		if err != nil {
			return settings.Settings{}, err
		}
		if !exists {
			return settings.FromConfig(cfg), nil
		}
		return st, nil
	}
	st, exists, err := settings.Load(settings.Path(cfg.DataDir))
	if err != nil {
		return settings.Settings{}, err
	}
	if !exists {
		return settings.FromConfig(cfg), nil
	}
	return st, nil
}

func (s *Server) requiresRestart(st settings.Settings) []string {
	cfg := s.configSnapshot()
	out := []string{}
	if st.Server.Addr != "" && st.Server.Addr != cfg.Addr {
		out = append(out, "server.addr")
	}
	if st.Server.TLSCertFile != "" && st.Server.TLSCertFile != cfg.TLSCertFile {
		out = append(out, "server.tlsCertFile")
	}
	if st.Server.TLSKeyFile != "" && st.Server.TLSKeyFile != cfg.TLSKeyFile {
		out = append(out, "server.tlsKeyFile")
	}
	if st.Storage.StoreDSN != "" {
		if config.ResolveStoreDSN(cfg.DataDir, st.Storage.StoreDSN) != cfg.StoreDSN {
			out = append(out, "storage.storeDSN")
		}
	}
	if st.Sessions.RedisURL != "" && st.Sessions.RedisURL != settings.RedactedSecret && st.Sessions.RedisURL != cfg.RedisURL {
		out = append(out, "sessions.redisURL")
	}
	if st.Sessions.RedisKeyPrefix != "" && st.Sessions.RedisKeyPrefix != cfg.RedisKeyPrefix {
		out = append(out, "sessions.redisKeyPrefix")
	}
	if st.Sessions.RedisPingTimeoutSeconds > 0 && time.Duration(st.Sessions.RedisPingTimeoutSeconds)*time.Second != cfg.RedisPingTimeout {
		out = append(out, "sessions.redisPingTimeoutSeconds")
	}
	return out
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	st, err := s.loadPersistedSettings()
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeSettingsJSON(w, http.StatusOK, settingsResponse{
		Settings:        st.Redacted(),
		RequiresRestart: s.requiresRestart(st),
		Pluto:           s.h.PlutoStatus(),
		Trivy:           s.h.TrivyStatus(),
	})
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var req settings.Settings
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(&req); err != nil {
		writeAuthError(w, http.StatusBadRequest, "invalid JSON settings payload: "+err.Error())
		return
	}

	existing, err := s.loadPersistedSettings()
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, err.Error())
		return
	}
	req.MergeSecretFrom(existing)
	// Sections edited outside this form keep their persisted values: TLS
	// is managed by /api/settings/tls (empty/0 = keep) and rolesJSON is
	// legacy RBAC data the form does not submit.
	if req.Server.TLSCertFile == "" {
		req.Server.TLSCertFile = existing.Server.TLSCertFile
	}
	if req.Server.TLSKeyFile == "" {
		req.Server.TLSKeyFile = existing.Server.TLSKeyFile
	}
	if req.Server.TLSCertWarnDays == 0 {
		req.Server.TLSCertWarnDays = existing.Server.TLSCertWarnDays
	}
	if req.Server.TLSCertCriticalDays == 0 {
		req.Server.TLSCertCriticalDays = existing.Server.TLSCertCriticalDays
	}
	if strings.TrimSpace(req.Auth.RolesJSON) == "" {
		req.Auth.RolesJSON = existing.Auth.RolesJSON
	}
	if req.Version == 0 {
		req.Version = settings.CurrentVersion
	}

	// Build the candidate runtime config for live-applied sections only
	// (auth/RBAC/OIDC/SSH/log). Addr/store are persisted for next startup.
	oldCfg := s.configSnapshot()
	candidate := oldCfg
	req.ApplyAuth(&candidate)
	req.ApplyOIDC(&candidate)
	req.ApplyLDAP(&candidate)
	req.ApplyLocalUser(&candidate)
	req.ApplyPlugins(&candidate)
	req.ApplyRepositories(&candidate)
	req.ApplyAppRepositories(&candidate)
	req.ApplyUpdates(&candidate)
	req.ApplyPluto(&candidate)
	req.ApplyTrivy(&candidate)
	req.ApplyNodeAutoscaler(&candidate)
	req.ApplyMetrics(&candidate)
	req.ApplyBarrelmen(&candidate)
	req.ApplyLogLevel(&candidate)
	req.ApplyJobsRetention(&candidate)
	req.ApplySessions(&candidate)
	req.ApplyNetworks(&candidate)
	candidate.Normalize()

	// Resolve Quartermaster references for the live config: the persisted
	// settings keep the references, only the runtime copy gets the
	// secrets (an invalid reference fails the save).
	if err := resolveConfigSecrets(r.Context(), &candidate, s.quartermaster); err != nil {
		writeAuthError(w, http.StatusBadRequest, err.Error())
		return
	}

	// ExternalDNS webhook token: a Quartermaster reference must resolve
	// before it is stored.
	if tok := strings.TrimSpace(candidate.ExternalDNSToken); strings.HasPrefix(tok, "qm:") && s.quartermaster != nil {
		id := strings.TrimSpace(strings.TrimPrefix(tok, "qm:"))
		if err := s.quartermaster.ValidateRef(r.Context(), id, model.QuartermasterKindGenericSecret); err != nil {
			writeAuthError(w, http.StatusBadRequest, "networks.externalDnsToken: "+err.Error())
			return
		}
	}
	// A literal token must be long enough to resist brute force (it is a
	// URL path segment); a qm:<id> reference is exempt (vault-held secret).
	if err := config.ValidateExternalDNSToken(candidate.ExternalDNSToken); err != nil {
		writeAuthError(w, http.StatusBadRequest, "networks.externalDnsToken: "+err.Error())
		return
	}

	if err := candidate.ValidateOIDC(); err != nil {
		writeAuthError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := candidate.ValidateLDAP(); err != nil {
		writeAuthError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := req.ValidateLocalUser(); err != nil {
		writeAuthError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Storage.JobsRetentionDays != nil && *req.Storage.JobsRetentionDays < 0 {
		writeAuthError(w, http.StatusBadRequest, "jobsRetentionDays must be >= 0")
		return
	}
	if req.Metrics.HistoryRetentionDays != nil && (*req.Metrics.HistoryRetentionDays < 0 || *req.Metrics.HistoryRetentionDays > config.MaxMetricsHistoryRetentionDays) {
		writeAuthError(w, http.StatusBadRequest, fmt.Sprintf("metrics.historyRetentionDays must be between 0 and %d", config.MaxMetricsHistoryRetentionDays))
		return
	}
	if err := req.ValidateUpdates(); err != nil {
		writeAuthError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := req.ValidatePluto(); err != nil {
		writeAuthError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := req.ValidateTrivy(); err != nil {
		writeAuthError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := req.ValidateNodeAutoscaler(); err != nil {
		writeAuthError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := req.ValidateBarrelmen(); err != nil {
		writeAuthError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := req.ValidateAppRepositories(); err != nil {
		writeAuthError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := req.ValidateSessions(); err != nil {
		writeAuthError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := req.ValidateNetworks(); err != nil {
		writeAuthError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Re-inject the shared auth-directory stores: the cluster-store DSN
	// is a restart-required setting, so these backends must not change
	// (or reopen) on a settings save.
	newAuth, err := auth.New(candidate,
		auth.WithTokenStore(s.tokenStore),
		auth.WithUserStore(s.userStore),
		auth.WithGroupStore(s.groupStore),
		auth.WithSessionStore(s.sessionStore),
	)
	if err != nil {
		writeAuthError(w, http.StatusBadRequest, err.Error())
		return
	}
	// LDAP is validated like OIDC discovery: the directory must answer
	// (dial + optional StartTLS + service bind) before saving, so a typo
	// cannot persist a config that breaks directory logins.
	if ldapAuth := auth.NewLDAPAuthenticator(candidate); ldapAuth != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		err := ldapAuth.Ping(ctx)
		cancel()
		if err != nil {
			writeAuthError(w, http.StatusBadRequest, fmt.Sprintf("LDAP connection check failed: %v", err))
			return
		}
	}

	var newProvider *oidc.Provider
	if candidate.OIDCEnabled() {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		provider, err := oidc.NewProvider(ctx, candidate.OIDCIssuerURL)
		cancel()
		if err != nil {
			writeAuthError(w, http.StatusBadRequest, fmt.Sprintf("OIDC discovery at %q failed: %v", candidate.OIDCIssuerURL, err))
			return
		}
		newProvider = provider
	}

	// Persist first; only swap runtime state after a successful save.
	saveErr := error(nil)
	if s.settingsStore != nil {
		saveErr = s.settingsStore.Save(req)
	} else {
		saveErr = settings.Save(settings.Path(oldCfg.DataDir), req)
	}
	if saveErr != nil {
		writeAuthError(w, http.StatusInternalServerError, "save settings: "+saveErr.Error())
		return
	}

	applyLogLevel(candidate.LogLevel, s)
	// Keep existing logins (including the saver's) across the swap.
	newAuth.AdoptSessionsFrom(s.authService())
	s.h.SetAppRepositories(candidate.HelmRepoOverrides, candidate.ImageRegistryMirror)
	s.h.SetCatalogRepositories(candidate.AppRepositories)
	s.h.SetPlutoSettings(candidate.PlutoBinPath, candidate.PlutoAllowDownload)
	s.h.SetTrivySettings(candidate.TrivyBinPath, candidate.TrivyAllowDownload)
	s.h.SetNodeAutoscalerDefaults(req.NodeAutoscaler.ToModel())
	s.h.SetMetricsEnabled(candidate.PrometheusEnabled)
	s.h.SetBarrelmenConfig(candidate.BarrelmenEnabled, candidate.BarrelmenInstances, candidate.BarrelmanRules, candidate.BarrelmenReminderIntervalMinutes)
	s.h.SetPluginSettings(candidate.PluginSettings)
	s.h.SetNetworkSettings(!candidate.DNSAutoZoneDisabled, candidate.DNSPTRRecords)
	s.h.SetMetricsHistoryDays(candidate.MetricsHistoryRetentionDays)
	s.h.SetExternalDNSToken(candidate.ExternalDNSToken)
	if oldCfg.DNSAddr != candidate.DNSAddr {
		if err := s.h.StartDNS(candidate.DNSAddr, candidate.DNSUpstream, candidate.DNSAllow, candidate.DNSTSIG); err != nil {
			slog.Warn("dns listener reconfigure failed", "addr", candidate.DNSAddr, "error", err)
		}
	}
	s.applyRuntimeConfig(candidate, newAuth, newProvider)
	s.pruneJobHistory(candidate.JobsRetentionDays)
	slog.Info("settings updated", "requiresRestart", s.requiresRestart(req))
	s.recordAuditEvent(r, "settings.update", fmt.Sprintf("requiresRestart=%v", s.requiresRestart(req)))
	s.notify("settings.updated", "info", "Settings updated",
		fmt.Sprintf("requiresRestart=%v", s.requiresRestart(req)), nil)
	if !slices.Equal(req.Auth.GroupMappings, oldCfg.GroupMappings) {
		s.notify("oidc.mapping-updated", "info", "Directory group mapping updated", "", nil)
	}

	writeSettingsJSON(w, http.StatusOK, settingsResponse{
		Settings:        req.Redacted(),
		RequiresRestart: requiresRestartAgainst(req, oldCfg),
		Pluto:           s.h.PlutoStatus(),
		Trivy:           s.h.TrivyStatus(),
	})
}

func requiresRestartAgainst(st settings.Settings, cfg config.Config) []string {
	out := []string{}
	if st.Server.Addr != "" && st.Server.Addr != cfg.Addr {
		out = append(out, "server.addr")
	}
	if st.Server.TLSCertFile != "" && st.Server.TLSCertFile != cfg.TLSCertFile {
		out = append(out, "server.tlsCertFile")
	}
	if st.Server.TLSKeyFile != "" && st.Server.TLSKeyFile != cfg.TLSKeyFile {
		out = append(out, "server.tlsKeyFile")
	}
	if st.Storage.StoreDSN != "" && config.ResolveStoreDSN(cfg.DataDir, st.Storage.StoreDSN) != cfg.StoreDSN {
		out = append(out, "storage.storeDSN")
	}
	if st.Sessions.RedisURL != "" && st.Sessions.RedisURL != settings.RedactedSecret && st.Sessions.RedisURL != cfg.RedisURL {
		out = append(out, "sessions.redisURL")
	}
	if st.Sessions.RedisKeyPrefix != "" && st.Sessions.RedisKeyPrefix != cfg.RedisKeyPrefix {
		out = append(out, "sessions.redisKeyPrefix")
	}
	if st.Sessions.RedisPingTimeoutSeconds > 0 && time.Duration(st.Sessions.RedisPingTimeoutSeconds)*time.Second != cfg.RedisPingTimeout {
		out = append(out, "sessions.redisPingTimeoutSeconds")
	}
	return out
}

func applyLogLevel(level string, s *Server) {
	var lvl slog.Level
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn", "warning":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	slog.SetDefault(slog.New(s.WrapLogger(logger.Handler("json", lvl))))
}
