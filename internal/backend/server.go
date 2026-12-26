package backend

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/goharbormaster/harbormaster/internal/auth"
	"github.com/goharbormaster/harbormaster/internal/backend/handlers"
	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/dns"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/quartermaster"
	"github.com/goharbormaster/harbormaster/internal/settings"
	"github.com/goharbormaster/harbormaster/internal/storage"

	"github.com/coreos/go-oidc/v3/oidc"
	httpSwagger "github.com/swaggo/http-swagger"
)

// Server is the HTTP front end: it owns the handlers server, the route
// table (routes.go), middleware (middleware.go, auth.go) and OpenAPI
// generation — all driven from the single []route table.
type Server struct {
	h            *handlers.Server
	cfg          config.Config
	mu           sync.RWMutex // guards auth/oidcProvider swaps from settings saves
	auth         *auth.Service
	oidcProvider *oidc.Provider // nil unless OIDC is configured
	// tokenStore/userStore/groupStore are the shared auth-directory
	// stores (same backend as the cluster store), created once here and
	// injected into every auth service instance, including
	// settings-save rebuilds.
	tokenStore storage.TokenStore
	userStore  storage.UserStore
	groupStore storage.GroupStore
	jobStore   storage.JobStore
	// sessionStore persists login sessions (entity store, or Redis when
	// HARBORMASTER_REDIS_URL is set); shared across auth rebuilds.
	sessionStore storage.SessionStore
	// storeBackend is the unified entity-store backend (selected by
	// the store DSN); owns the shared SQL pool when SQL-backed.
	storeBackend *storage.Backend
	// settingsStore persists operator settings on the same DSN
	// (settings.json file or hm_settings table).
	settingsStore settings.Store
	// credStore persists brokered OIDC credentials for cluster
	// exec-plugin authentication (see oidc_broker.go).
	credStore *auth.CredentialStore
	// quartermaster is the encrypted credential manager (SSH/system
	// secrets), resolved server-side at operation time.
	quartermaster *quartermaster.Service
	// updateChecker serves GET /api/update-check (GitHub release
	// checks with a short cache; see updatecheck.go).
	updateChecker *updateChecker
	// httpMetrics counts requests for the Prometheus exporter
	// (GET /metrics; see metrics.go).
	httpMetrics *httpMetricsCollector
	// dnsStats snapshots the embedded DNS listener counters for
	// /metrics (nil when the listener is off; set by the serve command).
	dnsStats func() dns.Stats
	// jobPruneLastNano throttles retention pruning from the record hook.
	jobPruneLastNano atomic.Int64
	// auditMu serializes appends to the audit JSONL log (audit.go).
	auditMu sync.Mutex
	// startedJobs tracks job IDs already dispatched as job.started
	// barrelman alerts (the record hook also fires mid-job, e.g.
	// SetAppInfo); entries are dropped at the terminal state.
	startedJobs sync.Map
	// tlsStop/tlsWG own the certificate-expiry alert loop; tlsStopOnce
	// guards closing it; tlsMu guards tlsAlerted (last alert per severity).
	tlsStop     chan struct{}
	tlsStopOnce sync.Once
	tlsWG       sync.WaitGroup
	tlsMu       sync.Mutex
	tlsAlerted  map[string]time.Time
	// loginThrottle rate-limits failed sign-ins (see auth.go).
	loginThrottle *loginThrottle
}

// authService returns the current auth service (safe during settings swaps).
func (s *Server) authService() *auth.Service {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.auth
}

func (s *Server) oidcProv() *oidc.Provider {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.oidcProvider
}

// applyRuntimeConfig atomically swaps the live auth/OIDC/config used by
// request handlers (settings saves).
func (s *Server) applyRuntimeConfig(cfg config.Config, svc *auth.Service, provider *oidc.Provider) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = cfg
	s.auth = svc
	s.oidcProvider = provider
}

func (s *Server) configSnapshot() config.Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

// SetDNSStats registers the embedded DNS listener's counter snapshot for
// the Prometheus exporter (GET /metrics).
func (s *Server) SetDNSStats(fn func() dns.Stats) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dnsStats = fn
}

// StartIngressRelay starts the optional app ingress relay on addr
// ("" = off): it proxies zone hostnames to the owning cluster's ingress
// controller through the Kubernetes API. TLS is used when a cert pair is
// configured or the port is 443 (self-signed certificate when none is).
func (s *Server) StartIngressRelay(addr, certFile, keyFile string) error {
	return s.h.StartIngressRelay(addr, certFile, keyFile)
}

// StartDNS (re)starts the embedded DNS listener ("" = off).
func (s *Server) StartDNS(addr string, upstreams, allow, tsig []string) error {
	return s.h.StartDNS(addr, upstreams, allow, tsig)
}

// DNSStats returns the embedded DNS listener counters for /metrics.
func (s *Server) DNSStats() dns.Stats {
	return s.h.DNSStats()
}

// seedBundledData copies the image-bundled builtin app catalog
// and reference drydock/barrelman plugins (./apps + ./plugins
// relative to the working directory — the Docker layout,
// WORKDIR /app) into the data dir on first start, when the data
// dir has none yet.
// Without this, Docker/Helm runs (HARBORMASTER_DATA_DIR=/data, a
// fresh volume) would start with an empty catalog and no
// plugins, because the image copies live outside the data dir.
// Source/systemd installs ship these trees inside the data dir
// already, and dev runs with data-dir="." make source ==
// destination, so both are no-ops there.
func seedBundledData(cfg config.Config) {
	seedDirIfMissing(filepath.Join("apps", "builtin"), filepath.Join(cfg.AppsDir, "builtin"))
	seedDirIfMissing(filepath.Join("bundles", "builtin"), filepath.Join(cfg.DataDir, "bundles", "builtin"))
	seedDirIfMissing(filepath.Join("plugins", "drydocks"), cfg.DrydocksDir)
	seedDirIfMissing(filepath.Join("plugins", "barrelmen"), cfg.BarrelmenDir)
}

func seedDirIfMissing(src, dst string) {
	if _, err := os.Stat(dst); err == nil {
		return // already seeded (or operator-provided)
	}
	srcAbs, err := filepath.Abs(src)
	if err != nil {
		return
	}
	dstAbs, err := filepath.Abs(dst)
	if err != nil || srcAbs == dstAbs {
		return
	}
	info, err := os.Stat(src)
	if err != nil || !info.IsDir() {
		return
	}
	if err := copyTree(src, dst); err != nil {
		slog.Warn("failed to seed bundled data dir", "src", src, "dst", dst, "error", err)
		return
	}
	slog.Info("seeded bundled data into data dir", "src", src, "dst", dst)
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
}

func NewServer(cfg config.Config) (*Server, error) {
	cfg.Normalize()
	seedBundledData(cfg)
	// One unified storage backend for every entity store (selected by
	// the store DSN: JSON files or one shared SQL pool), plus the
	// settings store on the same DSN (settings.json or hm_settings).
	storeBackend, err := storage.OpenBackend(cfg.StoreDSN, cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("initialize store backend: %w", err)
	}
	h, err := handlers.NewServerWithBackend(cfg, storeBackend)
	if err != nil {
		_ = storeBackend.Close()
		return nil, err
	}
	tokenStore := storeBackend.Tokens
	userStore := storeBackend.Users
	groupStore := storeBackend.Groups
	jobStore := storeBackend.Jobs

	// The credential vault opens first: persisted settings may hold
	// Quartermaster references that everything below (Redis, auth,
	// OIDC/LDAP) needs resolved. Stored settings keep the references;
	// only the in-memory runtime config gets the secrets.
	quartermasterSvc, err := quartermaster.Open(storeBackend.Quartermasters, cfg.QuartermasterKey, cfg.QuartermasterKeyFile)
	if err != nil {
		_ = storeBackend.Close()
		_ = h.Close()
		return nil, fmt.Errorf("initialize quartermaster: %w", err)
	}
	if err := resolveConfigSecrets(context.Background(), &cfg, quartermasterSvc); err != nil {
		_ = storeBackend.Close()
		_ = h.Close()
		return nil, err
	}

	// Redis is optional (HARBORMASTER_REDIS_URL): when configured, sessions
	// live there; otherwise in the selected entity store.
	sessionStore := storeBackend.Sessions
	var redisSessionStore storage.SessionStore
	if strings.TrimSpace(cfg.RedisURL) != "" {
		redisSessionStore, err = storage.NewRedisSessionStore(cfg.RedisURL, cfg.RedisKeyPrefix, cfg.RedisPingTimeout)
		if err != nil {
			_ = storeBackend.Close()
			_ = h.Close()
			return nil, fmt.Errorf("initialize redis session store: %w", err)
		}
		sessionStore = redisSessionStore
	}
	settingsStore, err := settings.OpenStore(cfg.StoreDSN, settings.Path(cfg.DataDir))
	if err != nil {
		_ = storeBackend.Close()
		_ = h.Close()
		return nil, fmt.Errorf("initialize settings store: %w", err)
	}
	credStore, err := auth.NewCredentialStoreWithBackend(cfg.DataDir, &vaultCredentialBackend{vault: quartermasterSvc, dataDir: cfg.DataDir})
	if err != nil {
		_ = settingsStore.Close()
		_ = storeBackend.Close()
		_ = h.Close()
		return nil, fmt.Errorf("initialize oidc credential store: %w", err)
	}

	authSvc, err := auth.New(cfg,
		auth.WithTokenStore(tokenStore),
		auth.WithUserStore(userStore),
		auth.WithGroupStore(groupStore),
		auth.WithSessionStore(sessionStore),
	)
	if err != nil {
		_ = settingsStore.Close()
		_ = storeBackend.Close()
		_ = h.Close()
		return nil, err
	}
	if err := cfg.ValidateOIDC(); err != nil {
		_ = settingsStore.Close()
		_ = storeBackend.Close()
		_ = h.Close()
		return nil, err
	}
	if err := cfg.ValidateLDAP(); err != nil {
		_ = settingsStore.Close()
		_ = storeBackend.Close()
		_ = h.Close()
		return nil, err
	}
	if err := config.ValidateExternalDNSToken(cfg.ExternalDNSToken); err != nil {
		// Warn only: a short token from env/flag must not block startup,
		// but it is rejected when entered through the settings API.
		slog.Warn("ExternalDNS webhook token is weak", "error", err)
	}

	h.SetQuartermaster(quartermasterSvc)
	// Custody the webhook cluster-token signing key in the Quartermaster:
	// import the legacy file key once as a system record, then always load
	// the effective key from the Quartermaster record and retire the
	// plaintext file copy.
	const webhookSigningKeyName = "system/webhook-signing-key"
	qmCtx := context.Background()
	if rec, gerr := quartermasterSvc.GetSystemByName(qmCtx, webhookSigningKeyName, model.QuartermasterKindWebhookSigning); gerr == nil {
		if plain, rerr := quartermasterSvc.Resolve(qmCtx, rec.ID); rerr != nil {
			slog.Warn("quartermaster signing-key resolve failed", "error", rerr)
		} else if decoded, derr := hex.DecodeString(plain); derr == nil {
			authSvc.SetClusterSigningKey(decoded)
			_ = auth.RetireClusterSigningKeyFile(cfg.DataDir)
		}
	} else if signingKey, kerr := auth.LoadOrCreateClusterSigningKey(cfg.DataDir); kerr == nil {
		_, plainHex, verr := quartermasterSvc.EnsureSystemByName(qmCtx, webhookSigningKeyName, model.QuartermasterKindWebhookSigning, hex.EncodeToString(signingKey))
		if verr != nil {
			slog.Warn("quartermaster signing-key import failed", "error", verr)
		} else if decoded, derr := hex.DecodeString(plainHex); derr == nil {
			authSvc.SetClusterSigningKey(decoded)
			_ = auth.RetireClusterSigningKeyFile(cfg.DataDir)
		}
	} else {
		slog.Warn("load cluster signing key for quartermaster import failed", "error", kerr)
	}

	srv := &Server{h: h, cfg: cfg, auth: authSvc, quartermaster: quartermasterSvc, tokenStore: tokenStore, userStore: userStore, groupStore: groupStore, jobStore: jobStore, sessionStore: sessionStore, storeBackend: storeBackend, settingsStore: settingsStore, credStore: credStore, updateChecker: newUpdateChecker(), httpMetrics: newHTTPMetricsCollector(), loginThrottle: newLoginThrottle()}
	h.SetOIDCCredentials(credStore)
	// Persist every job lifecycle transition to the history store, then
	// reconcile leftovers from a previous process (stale "running"
	// records) and apply the retention window.
	h.SetJobRecordHook(srv.recordJob)
	h.SetJobStore(jobStore)
	h.SetUserStore(userStore)
	// Sync configured app repositories once at startup (async;
	// failures land in the per-repo status shown in Settings → Apps).
	if len(cfg.AppRepositories) > 0 {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			if _, err := h.SyncAppRepositories(ctx); err != nil {
				slog.Warn("startup app repository sync failed", "error", err)
			}
		}()
	}
	// Seed the builtin managed groups (admin/operator/user) when
	// missing; existing groups are never overwritten.
	if err := authSvc.EnsureBuiltinGroups(context.Background()); err != nil {
		slog.Warn("failed to seed builtin groups", "error", err)
	}
	srv.interruptStaleRunningJobs()
	srv.pruneJobHistory(cfg.JobsRetentionDays)
	if cfg.OIDCEnabled() {
		discoveryCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		provider, err := oidc.NewProvider(discoveryCtx, cfg.OIDCIssuerURL)
		cancel()
		if err != nil {
			return nil, fmt.Errorf("OIDC discovery at %q: %w", cfg.OIDCIssuerURL, err)
		}
		srv.oidcProvider = provider
		slog.Info("OIDC provider configured", "issuer", cfg.OIDCIssuerURL, "clientID", cfg.OIDCClientID)
	}
	if ldapAuth := auth.NewLDAPAuthenticator(cfg); ldapAuth != nil {
		slog.Info("LDAP directory configured", "urls", cfg.LDAPURLs(), "baseDN", cfg.LDAPBaseDN)
		// Warn-only reachability check: a directory that is briefly down
		// at boot must not block local/token/OIDC logins.
		pingCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := ldapAuth.Ping(pingCtx); err != nil {
			slog.Warn("LDAP directory unreachable at startup (login via LDAP will fail until it answers)", "error", err)
		}
		cancel()
	}

	if !authSvc.Enabled() {
		slog.Warn("authentication is DISABLED (set HARBORMASTER_TOKEN or HARBORMASTER_AUTH_USERNAME/HARBORMASTER_AUTH_PASSWORD to enable)")
	}
	srv.tlsStop = make(chan struct{})
	srv.tlsAlerted = make(map[string]time.Time)
	srv.tlsWG.Add(1)
	go srv.tlsCertExpiryLoop()
	return srv, nil
}

func (s *Server) Close() error {
	if s.tlsStop != nil {
		s.tlsStopOnce.Do(func() { close(s.tlsStop) })
		s.tlsWG.Wait()
	}
	var errs []error
	if s.tokenStore != nil {
		errs = append(errs, s.tokenStore.Close())
	}
	if s.userStore != nil {
		errs = append(errs, s.userStore.Close())
	}
	if s.groupStore != nil {
		errs = append(errs, s.groupStore.Close())
	}
	if s.jobStore != nil {
		errs = append(errs, s.jobStore.Close())
	}
	if s.sessionStore != nil {
		errs = append(errs, s.sessionStore.Close())
	}
	if s.h != nil {
		errs = append(errs, s.h.Close())
	}
	if s.settingsStore != nil {
		errs = append(errs, s.settingsStore.Close())
	}
	if s.storeBackend != nil {
		errs = append(errs, s.storeBackend.Close())
	}
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// SetShutdownFunc registers the graceful-shutdown callback used by
// POST /api/shutdown (wired to http.Server.Shutdown by the serve command).
func (s *Server) SetShutdownFunc(fn func()) {
	s.h.SetShutdownFunc(fn)
}

// WrapLogger returns a slog.Handler that also mirrors log lines into the
// running job's Web UI console (see handlers.WrapLogger).
func (s *Server) WrapLogger(base slog.Handler) slog.Handler {
	return s.h.WrapLogger(base)
}

// Handler configures and returns the HTTP router for the Web UI and API.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	routes := s.routes()
	for _, rt := range routes {
		mux.Handle(rt.pattern, s.applyRouteMiddleware(rt, rt.handler))
	}

	// Swagger UI + generated OpenAPI spec (API routes only).
	apiVersion := s.configSnapshot().Version
	if apiVersion == "" {
		apiVersion = "1.0.0"
	}
	s.registerSwagger(mux, s.buildOpenAPISpec("HarborMaster API", apiVersion, apiRoutes(routes)))

	return recoverPanic(securityHeaders(s.httpMetrics.middleware(mux)))
}

func (s *Server) registerSwagger(mux *http.ServeMux, specBytes []byte) {
	guard := func(next http.HandlerFunc) http.HandlerFunc {
		return s.requireAuth(route{}, next)
	}

	mux.HandleFunc("GET /swagger", guard(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/swagger/index.html", http.StatusMovedPermanently)
	}))

	mux.HandleFunc("GET /swagger/doc.json", guard(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(specBytes)
	}))

	swaggerUI := httpSwagger.Handler(
		httpSwagger.URL("/swagger/doc.json"),
		httpSwagger.DeepLinking(true),
		httpSwagger.DocExpansion("list"),
	)
	mux.Handle("GET /swagger/", s.requireAuth(route{}, func(w http.ResponseWriter, r *http.Request) {
		swaggerUI.ServeHTTP(w, r)
	}))
}
