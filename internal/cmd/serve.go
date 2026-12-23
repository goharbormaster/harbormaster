package cmd

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/goharbormaster/harbormaster/internal/backend"
	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/settings"
)

func RunServe(args []string) error {
	cfg := config.FromEnv()
	dnsUpstreamFlag := strings.Join(cfg.DNSUpstream, ",")
	dnsAllowFlag := strings.Join(cfg.DNSAllow, ",")
	dnsTSIGFlag := strings.Join(cfg.DNSTSIG, ",")

	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.StringVar(&cfg.Addr, "addr", cfg.Addr, "Listen address (default :8080, or :8443 when TLS is configured)")
	fs.StringVar(&cfg.DNSAddr, "dns-addr", cfg.DNSAddr, "Listen address of the embedded DNS server (e.g. 127.0.0.1:53; env HARBORMASTER_DNS_ADDR). Unset = DNS server off (zones/records are still managed)")
	fs.StringVar(&cfg.IngressAddr, "ingress-addr", cfg.IngressAddr, "Listen address(es) of the app ingress relay, comma-separated (e.g. :80,:443; env HARBORMASTER_INGRESS_ADDR). Port 443 serves TLS; unset = relay off")
	fs.StringVar(&cfg.IngressTLSCertFile, "ingress-tls-cert", cfg.IngressTLSCertFile, "TLS certificate for the ingress relay (PEM; a self-signed one is generated when the relay port is 443; env HARBORMASTER_INGRESS_TLS_CERT_FILE)")
	fs.StringVar(&cfg.IngressTLSKeyFile, "ingress-tls-key", cfg.IngressTLSKeyFile, "TLS private key for the ingress relay (PEM, paired with --ingress-tls-cert; env HARBORMASTER_INGRESS_TLS_KEY_FILE)")
	fs.StringVar(&dnsUpstreamFlag, "dns-upstream", dnsUpstreamFlag, "Upstream resolvers for non-authoritative DNS queries, comma-separated (env HARBORMASTER_DNS_UPSTREAM; default: the host resolvers)")
	fs.StringVar(&dnsAllowFlag, "dns-allow", dnsAllowFlag, "Clients allowed to recurse or transfer, comma-separated IPs/CIDRs (env HARBORMASTER_DNS_ALLOW; default: none - never an open resolver)")
	fs.StringVar(&dnsTSIGFlag, "dns-tsig", dnsTSIGFlag, "AXFR TSIG keys as name:secret[:algorithm], comma-separated (env HARBORMASTER_DNS_TSIG)")
	fs.StringVar(&cfg.ExternalDNSToken, "external-dns-token", cfg.ExternalDNSToken, "Token for the ExternalDNS webhook provider at /api/webhook/externaldns/<token> (env HARBORMASTER_EXTERNAL_DNS_TOKEN; empty = disabled)")
	fs.StringVar(&cfg.TLSCertFile, "tls-cert", cfg.TLSCertFile, "TLS certificate file (PEM). With --tls-key the server speaks HTTPS; unset serves plain HTTP (env HARBORMASTER_TLS_CERT_FILE)")
	fs.StringVar(&cfg.TLSKeyFile, "tls-key", cfg.TLSKeyFile, "TLS private key file (PEM), paired with --tls-cert (env HARBORMASTER_TLS_KEY_FILE)")
	fs.StringVar(&cfg.StoreDSN, "store", cfg.StoreDSN, "Entity store DSN for all stores (settings, clusters, users, groups, domains, jobs, tokens, bare-metal hosts): file path, postgres://..., or mysql://...")
	fs.StringVar(&cfg.RedisURL, "redis-url", cfg.RedisURL, "Optional Redis/Valkey URL for login sessions (redis:// or rediss://; env HARBORMASTER_REDIS_URL). Default: sessions use the entity store")
	fs.StringVar(&cfg.RedisKeyPrefix, "redis-key-prefix", cfg.RedisKeyPrefix, "Key prefix for session keys in Redis (env HARBORMASTER_REDIS_KEY_PREFIX)")
	fs.DurationVar(&cfg.RedisPingTimeout, "redis-ping-timeout", cfg.RedisPingTimeout, "Startup Redis connectivity check timeout (env HARBORMASTER_REDIS_PING_TIMEOUT)")
	fs.DurationVar(&cfg.SessionTTL, "session-ttl", cfg.SessionTTL, "Login-session lifetime (env HARBORMASTER_SESSION_TTL; Settings → User Sessions)")
	fs.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "Data directory holding apps/, kubeconfigs/, plugins/ and relative store paths")
	fs.StringVar(&cfg.LogLevel, "log-level", cfg.LogLevel, "Log level (debug, info, warn, error)")
	fs.StringVar(&cfg.AuthToken, "auth-token", cfg.AuthToken, "Bearer token for API/CLI auth (prefer env HARBORMASTER_TOKEN)")
	fs.StringVar(&cfg.AuthUsername, "auth-username", cfg.AuthUsername, "Login username for the Web UI (env HARBORMASTER_AUTH_USERNAME)")
	fs.StringVar(&cfg.AuthPassword, "auth-password", cfg.AuthPassword, "Login password for the Web UI (prefer env HARBORMASTER_AUTH_PASSWORD)")
	fs.StringVar(&cfg.QuartermasterKey, "quartermaster-key", cfg.QuartermasterKey, "Quartermaster credential-vault master key, 32 bytes base64/hex — REQUIRED unless --quartermaster-key-file or env HARBORMASTER_QUARTERMASTER_KEY is set (prefer env; flags are visible in the process list)")
	fs.StringVar(&cfg.QuartermasterKeyFile, "quartermaster-key-file", cfg.QuartermasterKeyFile, "File holding the Quartermaster credential-vault master key (hex/base64) — alternative to --quartermaster-key / env HARBORMASTER_QUARTERMASTER_KEY_FILE")
	fs.BoolVar(&cfg.InsecureSSHHostKey, "insecure-ssh-hostkey", cfg.InsecureSSHHostKey, "Skip SSH host-key verification (lab only; prefer a populated known_hosts)")
	fs.StringVar(&cfg.OIDCIssuerURL, "oidc-issuer-url", cfg.OIDCIssuerURL, "OIDC issuer URL, e.g. https://keycloak.example.com/realms/harbormaster (env HARBORMASTER_OIDC_ISSUER_URL)")
	fs.StringVar(&cfg.OIDCClientID, "oidc-client-id", cfg.OIDCClientID, "OIDC client ID (env HARBORMASTER_OIDC_CLIENT_ID; secret via env only)")
	fs.StringVar(&cfg.OIDCRedirectURL, "oidc-redirect-url", cfg.OIDCRedirectURL, "OIDC redirect URL (default: <scheme>://<host>/auth/callback)")
	fs.StringVar(&cfg.DefaultGroup, "default-group", cfg.DefaultGroup, "Group for authenticated users whose groups grant nothing (env HARBORMASTER_DEFAULT_GROUP, default user)")
	fs.StringVar(&cfg.TokenGroup, "token-group", cfg.TokenGroup, "Group whose grants the bearer token receives (env HARBORMASTER_TOKEN_GROUP, default admin)")
	detached := envBoolFlag("HARBORMASTER_DETACHED")
	fs.BoolVar(&detached, "detached", detached, "Run in the background: re-exec detached, log to <data-dir>/harbormaster.log, wait for /healthz")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg.DNSUpstream = splitCommaList(dnsUpstreamFlag)
	cfg.DNSAllow = splitCommaList(dnsAllowFlag)
	cfg.DNSTSIG = splitCommaList(dnsTSIGFlag)
	if detached && os.Getenv(detachedChildEnv) != "1" {
		return runDetached(args)
	}
	cfg.Normalize()

	// Persisted settings (managed via the Settings UI) are applied on top
	// of env values, then explicit command-line flags are re-applied on
	// top of that (flags win). They live on the selected store backend
	// (settings.OpenStore): the settings.json file for JSON DSNs, the
	// hm_settings table for SQL DSNs — the startup DSN (env/flag)
	// locates them.
	loadedSettings := false
	settingsStore, err := settings.OpenStore(cfg.StoreDSN, settings.Path(cfg.DataDir))
	if err != nil {
		return err
	}
	defer settingsStore.Close()
	if st, exists, err := settingsStore.Load(); err != nil {
		return err
	} else if exists {
		bootstrapDSN := cfg.StoreDSN
		st.ApplyToConfig(&cfg)
		if settingsStore.SQL() {
			// SQL bootstrap DSN is authoritative for every store;
			// a persisted storage.storeDSN must not relocate them.
			cfg.StoreDSN = bootstrapDSN
		}
		cfg.Normalize()
		loadedSettings = true
	}

	// Explicit command-line flags win over persisted settings: re-apply
	// them on the config the settings produced. The first parse located
	// the settings; the file still supplies everything the flags don't set.
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg.Normalize()

	if err := validateServeAuth(cfg); err != nil {
		return err
	}
	if err := validateTLS(cfg); err != nil {
		return err
	}
	// TLS serves on 8443 by default: an address still on the plain-HTTP
	// port 8080 is moved over.
	cfg.Addr = tlsAddr(cfg.Addr, strings.TrimSpace(cfg.TLSCertFile) != "")

	initLogger(cfg.LogLevel)
	if loadedSettings {
		backendName := "json"
		if settingsStore.SQL() {
			backendName = "sql"
		}
		slog.Info("loaded persisted settings", "backend", backendName, "path", settings.Path(cfg.DataDir))
	}

	if cfg.InsecureSSHHostKey {
		setInsecureSSHHostKey()
	}

	cfg.Version = Version
	webSrv, err := backend.NewServer(cfg)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := webSrv.Close(); closeErr != nil {
			slog.Error("failed to close cluster store", "error", closeErr)
		}
	}()

	slog.SetDefault(slog.New(webSrv.WrapLogger(slog.Default().Handler())))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Embedded authoritative DNS: opt-in via --dns-addr (or the Networks
	// settings, which start/stop it live). It answers the managed zones
	// from the shared store and forwards everything else (allow-listed
	// clients only).
	if err := webSrv.StartDNS(cfg.DNSAddr, cfg.DNSUpstream, cfg.DNSAllow, cfg.DNSTSIG); err != nil {
		return err
	}
	webSrv.SetDNSStats(webSrv.DNSStats)
	if strings.TrimSpace(cfg.DNSAddr) != "" {
		slog.Info("DNS server listening", "addr", cfg.DNSAddr,
			"upstreams", cfg.DNSUpstream, "allow", cfg.DNSAllow,
			"tsigKeys", len(cfg.DNSTSIG) > 0)
	}
	// App ingress relay (opt-in): proxies zone hostnames to the owning
	// cluster's ingress controller through the Kubernetes API.
	if err := webSrv.StartIngressRelay(cfg.IngressAddr, cfg.IngressTLSCertFile, cfg.IngressTLSKeyFile); err != nil {
		return err
	}
	if strings.TrimSpace(cfg.IngressAddr) != "" {
		slog.Info("app ingress relay listening", "addr", cfg.IngressAddr)
	}

	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           webSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12},
	}

	// /api/shutdown drains in-flight requests instead of exiting abruptly.
	webSrv.SetShutdownFunc(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), ShutdownTimeout)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			slog.Error("graceful shutdown failed", "error", err)
		}
	})

	errCh := make(chan error, 1)
	scheme := "http"
	if strings.TrimSpace(cfg.TLSCertFile) != "" {
		scheme = "https"
	}
	go func() {
		slog.Info("starting HarborMaster server",
			"version", Version,
			"addr", cfg.Addr,
			"scheme", scheme,
			"store", maskDSN(cfg.StoreDSN),
			"dataDir", cfg.DataDir,
			"authEnabled", cfg.AuthEnabled(),
		)
		var err error
		if scheme == "https" {
			err = httpSrv.ListenAndServeTLS(cfg.TLSCertFile, cfg.TLSKeyFile)
		} else {
			err = httpSrv.ListenAndServe()
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		slog.Info("shutting down HarborMaster server...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), ShutdownTimeout)
		defer cancel()
		return httpSrv.Shutdown(shutdownCtx)
	}
}

// tlsAddr adjusts the listen address when TLS is on: the plain-HTTP
// default port 8080 becomes the TLS default (8443; any other port is kept
// as chosen).
func tlsAddr(addr string, tlsEnabled bool) string {
	if !tlsEnabled {
		return addr
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port != "8080" {
		return addr
	}
	_, tlsPort, err := net.SplitHostPort(config.DefaultTLSAddr)
	if err != nil {
		tlsPort = "8443"
	}
	return net.JoinHostPort(host, tlsPort)
}

// validateTLS enforces the all-or-nothing TLS pair: both files set means
// HTTPS, neither means plain HTTP (the default), one alone is an error.
func validateTLS(cfg config.Config) error {
	cert := strings.TrimSpace(cfg.TLSCertFile)
	key := strings.TrimSpace(cfg.TLSKeyFile)
	if (cert == "") != (key == "") {
		return fmt.Errorf("TLS needs both a certificate and a key: set --tls-cert and --tls-key (or HARBORMASTER_TLS_CERT_FILE / HARBORMASTER_TLS_KEY_FILE)")
	}
	if cert == "" {
		return nil
	}
	for _, f := range []string{cert, key} {
		if _, err := os.Stat(f); err != nil {
			return fmt.Errorf("TLS file %q is not readable: %w", f, err)
		}
	}
	return nil
}

// validateServeAuth enforces the unauthenticated-server rule: an unauthenticated server
// may only bind loopback interfaces. Binding :8080 (all interfaces) or a
// LAN IP without credentials is refused with guidance.
func validateServeAuth(cfg config.Config) error {
	// Password floor for the env local admin: refuse trivially short
	// passwords outright, warn below the recommended length. (12+
	// chars — or a long generated passphrase — is the expectation;
	// managed users are held to a hard 12-char minimum in auth.)
	if cfg.AuthPassword != "" {
		if len(cfg.AuthPassword) < 8 {
			return fmt.Errorf("HARBORMASTER_AUTH_PASSWORD is too short (min 8 characters; 12+ recommended)")
		}
		if len(cfg.AuthPassword) < 12 {
			slog.Warn("HARBORMASTER_AUTH_PASSWORD is shorter than the recommended 12 characters")
		}
	}
	if cfg.AuthEnabled() {
		return nil
	}
	if cfg.IsLoopbackAddr() {
		slog.Warn("authentication is DISABLED; binding loopback only. Set HARBORMASTER_TOKEN or HARBORMASTER_AUTH_USERNAME/HARBORMASTER_AUTH_PASSWORD to require login")
		return nil
	}
	return fmt.Errorf("refusing to serve on non-loopback address %q without authentication: set HARBORMASTER_TOKEN or HARBORMASTER_AUTH_USERNAME + HARBORMASTER_AUTH_PASSWORD (or bind 127.0.0.1)", cfg.Addr)
}

// splitCommaList splits a comma-separated flag value, dropping empties.
func splitCommaList(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}
