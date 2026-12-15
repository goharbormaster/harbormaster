package backend

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/goharbormaster/harbormaster/internal/auth"
	"golang.org/x/oauth2"
)

// OIDC broker for cluster connections: a signed-in user completes
// an extra authorization-code round-trip (with offline_access) so
// HarborMaster stores a refresh token it can exchange for fresh
// ID/access tokens when connecting to clusters that trust the same
// issuer (see handlers.HandleConnectOIDCCluster and
// `harbormaster credential get-token`). The normal UI OIDC login
// also opportunistically stores its refresh token when the
// provider issues one (see handleOIDCCallback).

const (
	brokerStateCookie    = "km_oidc_broker_state"
	brokerNonceCookie    = "km_oidc_broker_nonce"
	brokerVerifierCookie = "km_oidc_broker_verifier"
)

func (s *Server) brokerRedirectURL(r *http.Request) string {
	scheme := "http"
	if cookieSecure(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/api/auth/oidc/broker/callback"
}

func (s *Server) brokerOAuthConfig(r *http.Request) *oauth2.Config {
	cfg := s.configSnapshot()
	scopes := append([]string(nil), cfg.OIDCScopes...)
	hasOffline := false
	for _, sc := range scopes {
		if sc == "offline_access" {
			hasOffline = true
		}
	}
	if !hasOffline {
		scopes = append(scopes, "offline_access")
	}
	return &oauth2.Config{
		ClientID:     cfg.OIDCClientID,
		ClientSecret: cfg.OIDCClientSecret,
		Endpoint:     s.oidcProv().Endpoint(),
		RedirectURL:  s.brokerRedirectURL(r),
		Scopes:       scopes,
	}
}

// handleOIDCInfo reports the configured OIDC issuer/client for the
// connect form (authenticated users only).
func (s *Server) handleOIDCInfo(w http.ResponseWriter, r *http.Request) {
	cfg := s.configSnapshot()
	writeSettingsJSON(w, http.StatusOK, map[string]any{
		"configured": s.oidcProv() != nil,
		"issuer":     strings.TrimRight(strings.TrimSpace(cfg.OIDCIssuerURL), "/"),
		"clientId":   cfg.OIDCClientID,
	})
}

// handleOIDCBrokerStart begins a broker login: the caller must
// already hold a HarborMaster session. Returns the IdP URL to open.
func (s *Server) handleOIDCBrokerStart(w http.ResponseWriter, r *http.Request) {
	if s.oidcProv() == nil {
		writeAuthError(w, http.StatusBadRequest, "OIDC provider is not configured (Settings → OIDC)")
		return
	}
	if _, ok := s.authenticate(r); !ok {
		writeAuthError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	state, err := randomHex(16)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "state generation failed")
		return
	}
	nonce, err := randomHex(16)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "nonce generation failed")
		return
	}
	verifier := oauth2.GenerateVerifier()
	setOIDCCookie(w, r, brokerStateCookie, state, oidcCookieMaxAge)
	setOIDCCookie(w, r, brokerNonceCookie, nonce, oidcCookieMaxAge)
	setOIDCCookie(w, r, brokerVerifierCookie, verifier, oidcCookieMaxAge)

	authURL := s.brokerOAuthConfig(r).AuthCodeURL(state,
		oidc.Nonce(nonce),
		oauth2.S256ChallengeOption(verifier),
	)
	// GET (browser navigation from the connect flow) redirects
	// straight to the IdP; POST returns the URL as JSON.
	if r.Method == http.MethodGet {
		http.Redirect(w, r, authURL, http.StatusFound)
		return
	}
	writeSettingsJSON(w, http.StatusOK, map[string]any{"url": authURL})
}

// handleOIDCBrokerCallback completes the broker round-trip: stores
// the refresh token under the session identity's subject, then
// re-verifies any pending OIDC-connected clusters.
func (s *Server) handleOIDCBrokerCallback(w http.ResponseWriter, r *http.Request) {
	provider := s.oidcProv()
	cfg := s.configSnapshot()
	fail := func(reason string, err error) {
		slog.Warn("OIDC broker callback failed", "reason", reason, "error", err)
		http.Redirect(w, r, "/?view=cluster&oidc=error", http.StatusFound)
	}
	if provider == nil {
		fail("not configured", fmt.Errorf("OIDC provider not configured"))
		return
	}
	identity, ok := s.authenticate(r)
	if !ok {
		fail("no session", fmt.Errorf("no HarborMaster session"))
		return
	}
	stateCookie, err := r.Cookie(brokerStateCookie)
	if err != nil || stateCookie.Value == "" || stateCookie.Value != r.URL.Query().Get("state") {
		fail("state mismatch", fmt.Errorf("state cookie missing or mismatched"))
		return
	}
	verifierCookie, err := r.Cookie(brokerVerifierCookie)
	if err != nil || verifierCookie.Value == "" {
		fail("missing PKCE verifier", fmt.Errorf("verifier cookie missing"))
		return
	}
	ctx := r.Context()
	token, err := s.brokerOAuthConfig(r).Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(verifierCookie.Value))
	if err != nil {
		fail("code exchange", err)
		return
	}
	rawIDToken, _ := token.Extra("id_token").(string)
	if rawIDToken == "" {
		fail("missing id_token", fmt.Errorf("provider returned no id_token"))
		return
	}
	verifier := provider.Verifier(&oidc.Config{ClientID: cfg.OIDCClientID})
	idToken, err := verifier.Verify(ctx, rawIDToken)
	if err != nil {
		fail("id_token verification", err)
		return
	}
	if nonceCookie, err := r.Cookie(brokerNonceCookie); err == nil && nonceCookie.Value != "" && idToken.Nonce != nonceCookie.Value {
		fail("nonce mismatch", fmt.Errorf("nonce mismatch"))
		return
	}
	if err := s.storeBrokerCredential(identity, cfg.OIDCIssuerURL, cfg.OIDCClientID, provider.Endpoint().TokenURL, token, rawIDToken, idToken.Subject); err != nil {
		fail("store credential", err)
		return
	}
	setOIDCCookie(w, r, brokerStateCookie, "", -1)
	setOIDCCookie(w, r, brokerNonceCookie, "", -1)
	setOIDCCookie(w, r, brokerVerifierCookie, "", -1)

	updated := 0
	if s.h != nil {
		updated = s.h.VerifyOIDCClusters(ctx, cfg.OIDCIssuerURL, identity.Subject)
	}
	slog.Info("OIDC broker login succeeded", "subject", identity.Subject, "issuer", cfg.OIDCIssuerURL, "clustersVerified", updated)
	http.Redirect(w, r, "/?view=cluster&oidc=connected", http.StatusFound)
}

// storeBrokerCredential persists a brokered credential under the
// HarborMaster identity subject (shared by the broker callback and
// opportunistic capture at UI OIDC login).
func (s *Server) storeBrokerCredential(identity *auth.Identity, issuer, clientID, tokenEndpoint string, token *oauth2.Token, rawIDToken, idSubject string) error {
	if s.credStore == nil || token == nil || token.RefreshToken == "" {
		return fmt.Errorf("provider returned no refresh token (offline_access required)")
	}
	cred := auth.OIDCCredential{
		Subject:       identity.Subject,
		IDSubject:     idSubject,
		Username:      identity.Username,
		Issuer:        issuer,
		ClientID:      clientID,
		TokenEndpoint: tokenEndpoint,
		RefreshToken:  token.RefreshToken,
		IDToken:       rawIDToken,
		AccessToken:   token.AccessToken,
		ExpiresAt:     token.Expiry,
	}
	if err := s.credStore.Put(cred); err != nil {
		return err
	}
	slog.Info("stored OIDC broker credential", "subject", identity.Subject, "issuer", issuer)
	return nil
}
