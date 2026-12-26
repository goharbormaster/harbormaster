package handlers

import "testing"

func TestValidRelayHost(t *testing.T) {
	ok := []string{"app.example.com", "example.com", "127.0.0.1", "::1", "sub-domain_x.io"}
	for _, h := range ok {
		if !validRelayHost(h) {
			t.Errorf("validRelayHost(%q) = false, want true", h)
		}
	}
	bad := []string{"", "evil.com/path", "user@evil.com", "evil\r\nX: y", "http://evil.com", "a b", "x:80"}
	for _, h := range bad {
		if validRelayHost(h) {
			t.Errorf("validRelayHost(%q) = true, want false", h)
		}
	}
}

func TestDNSNamesCover(t *testing.T) {
	if !dnsNamesCover([]string{"a.com", "*.a.com"}, []string{"A.com"}) {
		t.Error("expected case-insensitive coverage")
	}
	if dnsNamesCover([]string{"a.com"}, []string{"a.com", "b.com"}) {
		t.Error("expected not covered when a desired name is missing")
	}
	if !dnsNamesCover(nil, nil) {
		t.Error("empty desired set should be covered")
	}
}
