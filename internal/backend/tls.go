package backend

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/settings"
)

// TLS management (Settings → Server & Logging): report the served
// certificate, import a replacement pair, and alert through the global
// barrelmen before it expires.

const (
	// Defaults for the expiry alert thresholds (days before NotAfter).
	defaultTLSCertWarnDays     = 30
	defaultTLSCertCriticalDays = 14

	// tlsExpiryCheckInterval is how often the certificate is inspected.
	tlsExpiryCheckInterval = 6 * time.Hour

	// Imported certificates are written under <data-dir>/tls/.
	tlsUploadCertFile = "server.crt"
	tlsUploadKeyFile  = "server.key"
)

// tlsInfoResponse is the JSON shape behind GET /api/settings/tls.
type tlsInfoResponse struct {
	Enabled        bool     `json:"enabled"`
	CertFile       string   `json:"certFile,omitempty"`
	KeyFile        string   `json:"keyFile,omitempty"`
	Subject        string   `json:"subject,omitempty"`
	Issuer         string   `json:"issuer,omitempty"`
	NotBefore      string   `json:"notBefore,omitempty"`
	NotAfter       string   `json:"notAfter,omitempty"`
	DNSNames       []string `json:"dnsNames,omitempty"`
	Expired        bool     `json:"expired,omitempty"`
	ExpiresInDays  int      `json:"expiresInDays,omitempty"`
	WarnDays       int      `json:"warnDays"`
	CriticalDays   int      `json:"criticalDays"`
	Severity       string   `json:"severity"` // disabled|ok|warning|critical|expired
	Error          string   `json:"error,omitempty"`
	PendingRestart bool     `json:"pendingRestart,omitempty"`
}

// tlsThresholds resolves the configured warning/critical windows with
// defaults and keeps critical <= warn.
func tlsThresholds(st settings.Settings) (warn, critical int) {
	warn, critical = st.Server.TLSCertWarnDays, st.Server.TLSCertCriticalDays
	if warn <= 0 {
		warn = defaultTLSCertWarnDays
	}
	if critical <= 0 {
		critical = defaultTLSCertCriticalDays
	}
	if critical > warn {
		critical = warn
	}
	return warn, critical
}

// effectiveTLSPaths returns the certificate paths that will be served
// (persisted settings win over the startup env/flag values) plus the
// expiry thresholds.
func (s *Server) effectiveTLSPaths() (cert, key string, warn, critical int) {
	cfg := s.configSnapshot()
	cert, key = cfg.TLSCertFile, cfg.TLSKeyFile
	st, err := s.loadPersistedSettings()
	if err == nil {
		if st.Server.TLSCertFile != "" {
			cert = st.Server.TLSCertFile
		}
		if st.Server.TLSKeyFile != "" {
			key = st.Server.TLSKeyFile
		}
	}
	warn, critical = tlsThresholds(st)
	return cert, key, warn, critical
}

// tlsInfo inspects the certificate that will be served.
func (s *Server) tlsInfo() tlsInfoResponse {
	cfg := s.configSnapshot()
	cert, key, warn, critical := s.effectiveTLSPaths()
	info := tlsInfoResponse{
		CertFile:       cert,
		KeyFile:        key,
		WarnDays:       warn,
		CriticalDays:   critical,
		PendingRestart: cert != cfg.TLSCertFile || key != cfg.TLSKeyFile,
	}
	info.Enabled = cert != "" && key != ""
	if !info.Enabled {
		info.Severity = "disabled"
		return info
	}
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		info.Error = "load certificate: " + err.Error()
		return info
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		info.Error = "parse certificate: " + err.Error()
		return info
	}
	info.Subject = leaf.Subject.String()
	info.Issuer = leaf.Issuer.String()
	info.NotBefore = leaf.NotBefore.UTC().Format(time.RFC3339)
	info.NotAfter = leaf.NotAfter.UTC().Format(time.RFC3339)
	info.DNSNames = leaf.DNSNames
	info.ExpiresInDays = int(time.Until(leaf.NotAfter).Hours() / 24)
	switch {
	case info.ExpiresInDays < 0:
		info.Expired = true
		info.Severity = "expired"
	case info.ExpiresInDays < critical:
		info.Severity = "critical"
	case info.ExpiresInDays < warn:
		info.Severity = "warning"
	default:
		info.Severity = "ok"
	}
	return info
}

func (s *Server) handleGetTLS(w http.ResponseWriter, r *http.Request) {
	writeSettingsJSON(w, http.StatusOK, s.tlsInfo())
}

// tlsUpdateRequest is the PUT /api/settings/tls body: all fields are
// optional - PEMs import a certificate pair, the day counts tune the
// expiry alert thresholds.
type tlsUpdateRequest struct {
	CertPEM      string `json:"cert"`
	KeyPEM       string `json:"key"`
	WarnDays     *int   `json:"warnDays"`
	CriticalDays *int   `json:"criticalDays"`
}

func (s *Server) handlePutTLS(w http.ResponseWriter, r *http.Request) {
	var req tlsUpdateRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeAuthError(w, http.StatusBadRequest, "invalid JSON payload: "+err.Error())
		return
	}
	st, err := s.loadPersistedSettings()
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, err.Error())
		return
	}

	certImported := false
	if strings.TrimSpace(req.CertPEM) != "" || strings.TrimSpace(req.KeyPEM) != "" {
		if strings.TrimSpace(req.CertPEM) == "" || strings.TrimSpace(req.KeyPEM) == "" {
			writeAuthError(w, http.StatusBadRequest, "both the certificate and the key PEM are required")
			return
		}
		pair, err := tls.X509KeyPair([]byte(req.CertPEM), []byte(req.KeyPEM))
		if err != nil {
			writeAuthError(w, http.StatusBadRequest, "certificate and key do not form a valid pair: "+err.Error())
			return
		}
		leaf, err := x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			writeAuthError(w, http.StatusBadRequest, "parse certificate: "+err.Error())
			return
		}
		if time.Now().After(leaf.NotAfter) {
			writeAuthError(w, http.StatusBadRequest, fmt.Sprintf("certificate is already expired (NotAfter %s)", leaf.NotAfter.UTC().Format(time.RFC3339)))
			return
		}

		dir := filepath.Join(s.configSnapshot().DataDir, "tls")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			writeAuthError(w, http.StatusInternalServerError, "create tls directory: "+err.Error())
			return
		}
		certPath := filepath.Join(dir, tlsUploadCertFile)
		keyPath := filepath.Join(dir, tlsUploadKeyFile)
		if err := os.WriteFile(certPath, []byte(req.CertPEM), 0o644); err != nil {
			writeAuthError(w, http.StatusInternalServerError, "write certificate: "+err.Error())
			return
		}
		if err := os.WriteFile(keyPath, []byte(req.KeyPEM), 0o600); err != nil {
			writeAuthError(w, http.StatusInternalServerError, "write key: "+err.Error())
			return
		}
		st.Server.TLSCertFile = certPath
		st.Server.TLSKeyFile = keyPath
		certImported = true
	}

	if req.WarnDays != nil || req.CriticalDays != nil {
		warn, critical := tlsThresholds(st)
		if req.WarnDays != nil {
			warn = *req.WarnDays
		}
		if req.CriticalDays != nil {
			critical = *req.CriticalDays
		}
		if warn < 1 || critical < 1 || critical > warn {
			writeAuthError(w, http.StatusBadRequest, "thresholds must satisfy 1 <= criticalDays <= warnDays")
			return
		}
		st.Server.TLSCertWarnDays = warn
		st.Server.TLSCertCriticalDays = critical
	}

	if err := s.settingsStore.Save(st); err != nil {
		writeAuthError(w, http.StatusInternalServerError, "save settings: "+err.Error())
		return
	}
	info := s.tlsInfo()
	s.recordAuditEvent(r, "settings.tls",
		fmt.Sprintf("imported=%t warnDays=%d criticalDays=%d", certImported, info.WarnDays, info.CriticalDays))
	writeSettingsJSON(w, http.StatusOK, info)
}

// tlsCertExpiryLoop raises barrelman alerts as the served certificate
// approaches expiry: warning below the warn window, critical below the
// critical window (both admin-configurable). One alert per severity per
// day; barrelmen apply their own reminder intervals on top.
func (s *Server) tlsCertExpiryLoop() {
	defer s.tlsWG.Done()
	// Capture the channel: Close only closes it (never rewrites the
	// field), so there is no race on the struct field.
	stop := s.tlsStop

	check := func() {
		info := s.tlsInfo()
		if !info.Enabled || info.Error != "" || info.Expired {
			return
		}
		severity := ""
		switch info.Severity {
		case "critical":
			severity = "critical"
		case "warning":
			severity = "warning"
		default:
			return
		}
		s.tlsMu.Lock()
		if last, ok := s.tlsAlerted[severity]; ok && time.Since(last) < 23*time.Hour {
			s.tlsMu.Unlock()
			return
		}
		s.tlsAlerted[severity] = time.Now()
		s.tlsMu.Unlock()

		alert := model.Alert{
			ID:        "tls-cert-" + severity,
			Event:     "tls.certificate-expiring",
			Severity:  severity,
			Title:     "HarborMaster TLS certificate expires soon",
			Body:      fmt.Sprintf("The served TLS certificate (%s) expires on %s - %d day(s) left.", info.Subject, info.NotAfter, info.ExpiresInDays),
			Timestamp: time.Now().UTC(),
			Labels: map[string]string{
				"notAfter":      info.NotAfter,
				"expiresInDays": fmt.Sprintf("%d", info.ExpiresInDays),
			},
		}
		if s.h != nil {
			s.h.DispatchAlert(alert)
		}
		slog.Warn("TLS certificate expiring", "severity", severity, "notAfter", info.NotAfter, "expiresInDays", info.ExpiresInDays)
	}

	check()
	ticker := time.NewTicker(tlsExpiryCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			check()
		}
	}
}
