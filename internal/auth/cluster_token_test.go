package auth

import (
	"testing"
	"time"
)

func TestClusterTokenSignParseRoundtrip(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	claims := ClusterTokenClaims{
		Subject: "local:admin", Username: "admin", Groups: []string{"ops"},
		ClusterID: "cluster-1", IssuedAt: time.Now().Unix(),
		ExpiresAt: time.Now().Add(time.Hour).Unix(), Type: clusterTokenType,
	}
	tok, err := signClusterTokenWithKey(key, claims)
	if err != nil {
		t.Fatal(err)
	}
	got, err := parseClusterTokenWithKey(key, tok)
	if err != nil {
		t.Fatal(err)
	}
	if got.Username != "admin" || got.ClusterID != "cluster-1" || len(got.Groups) != 1 {
		t.Errorf("claims = %+v", got)
	}

	if _, err := parseClusterTokenWithKey([]byte("wrong-key-wrong-key-wrong-1234"), tok); err == nil {
		t.Error("wrong key must fail")
	}
	tampered := tok[:len(tok)-2] + "aa"
	if _, err := parseClusterTokenWithKey(key, tampered); err == nil {
		t.Error("tampered signature must fail")
	}

	expired := claims
	expired.ExpiresAt = time.Now().Add(-time.Minute).Unix()
	etok, _ := signClusterTokenWithKey(key, expired)
	if _, err := parseClusterTokenWithKey(key, etok); err == nil {
		t.Error("expired token must fail")
	}
}
