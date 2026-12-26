package config

import "testing"

func TestValidateExternalDNSToken(t *testing.T) {
	if err := ValidateExternalDNSToken(""); err != nil {
		t.Errorf("empty token: %v", err)
	}
	if err := ValidateExternalDNSToken("qm:abc"); err != nil {
		t.Errorf("quartermaster ref: %v", err)
	}
	if err := ValidateExternalDNSToken("short"); err == nil {
		t.Error("short literal token should be rejected")
	}
	if err := ValidateExternalDNSToken("0123456789abcdef0123456789abcdef"); err != nil {
		t.Errorf("32-char token: %v", err)
	}
}
