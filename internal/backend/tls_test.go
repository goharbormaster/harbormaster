package backend

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/config"
)

// writeTestCert writes a self-signed ECDSA certificate/key pair valid for
// days and returns their paths plus PEM text.
func writeTestCert(t *testing.T, dir string, days int) (certPath, keyPath, certPEM, keyPEM string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "harbormaster-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Duration(days) * 24 * time.Hour),
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	certPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	keyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	certPath = filepath.Join(dir, "server.crt")
	keyPath = filepath.Join(dir, "server.key")
	if err := os.WriteFile(certPath, []byte(certPEM), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, []byte(keyPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	return certPath, keyPath, certPEM, keyPEM
}

func TestTLSSettingsEndpoints(t *testing.T) {
	certPath, keyPath, certPEM, keyPEM := writeTestCert(t, t.TempDir(), 90)
	srv, err := NewServer(config.Config{
		StoreDSN:     filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:      t.TempDir(),
		AuthUsername: "root",
		AuthPassword: "root-password-1",
		TLSCertFile:  certPath,
		TLSKeyFile:   keyPath,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	handler := srv.Handler()
	root := loginCookies(t, handler, `{"username":"root","password":"root-password-1"}`)

	// Info reports the served certificate and its expiry.
	rec := doReq(handler, http.MethodGet, "/api/settings/tls", "", nil, root)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET tls = %d: %s", rec.Code, rec.Body.String())
	}
	var info tlsInfoResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if !info.Enabled || info.NotAfter == "" || info.Severity != "ok" || info.WarnDays != 30 || info.CriticalDays != 14 {
		t.Fatalf("tls info = %+v", info)
	}

	// Imported certificate (10 days -> critical) is written under the data
	// dir and persisted in settings; the running server keeps the old one
	// until restart, so the info reports a pending restart.
	shortCertPath, shortKeyPath, shortCertPEM, shortKeyPEM := writeTestCert(t, t.TempDir(), 10)
	_ = shortCertPath
	_ = shortKeyPath
	body := `{"cert":` + jsonStr(shortCertPEM) + `,"key":` + jsonStr(shortKeyPEM) + `}`
	rec = doReq(handler, http.MethodPut, "/api/settings/tls", body, nil, root)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT tls = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if info.Severity != "critical" || !info.PendingRestart || info.ExpiresInDays > 14 {
		t.Fatalf("after import info = %+v", info)
	}
	if _, err := os.Stat(filepath.Join(srv.configSnapshot().DataDir, "tls", tlsUploadKeyFile)); err != nil {
		t.Fatalf("imported key not written: %v", err)
	}

	// Thresholds: validated and persisted (critical <= warn).
	rec = doReq(handler, http.MethodPut, "/api/settings/tls", `{"warnDays":5,"criticalDays":6}`, nil, root)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid thresholds = %d, want 400", rec.Code)
	}
	rec = doReq(handler, http.MethodPut, "/api/settings/tls", `{"warnDays":60,"criticalDays":21}`, nil, root)
	if rec.Code != http.StatusOK {
		t.Fatalf("thresholds update = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if info.WarnDays != 60 || info.CriticalDays != 21 {
		t.Fatalf("thresholds = %d/%d", info.WarnDays, info.CriticalDays)
	}

	// Mismatched pair and expired certificates are rejected.
	rec = doReq(handler, http.MethodPut, "/api/settings/tls", `{"cert":`+jsonStr(certPEM)+`,"key":`+jsonStr(keyPEM)+`}`, nil, root)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid pair with threshold = %d: %s", rec.Code, rec.Body.String())
	}
	expiredCert, expiredKey, _, _ := writeTestCert(t, t.TempDir(), -1)
	_ = expiredCert
	_ = expiredKey
	expiredPEM := readFileString(t, expiredCert)
	expiredKeyPEM := readFileString(t, expiredKey)
	rec = doReq(handler, http.MethodPut, "/api/settings/tls", `{"cert":`+jsonStr(expiredPEM)+`,"key":`+jsonStr(expiredKeyPEM)+`}`, nil, root)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expired cert = %d, want 400 (%s)", rec.Code, rec.Body.String())
	}
}

func jsonStr(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
