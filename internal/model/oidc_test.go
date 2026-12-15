package model

import "testing"

func TestClusterOIDCConfigValidate(t *testing.T) {
	if err := (ClusterOIDCConfig{}).Validate(); err != nil {
		t.Errorf("disabled empty = %v, want nil", err)
	}
	if err := (ClusterOIDCConfig{Enabled: true}).Validate(); err == nil {
		t.Error("enabled without issuer/client must fail")
	}
	if err := (ClusterOIDCConfig{Enabled: true, IssuerURL: "https://idp.example.com", ClientID: "cid"}).Validate(); err != nil {
		t.Errorf("valid enabled = %v, want nil", err)
	}
	if err := (ClusterOIDCConfig{Enabled: true, IssuerURL: "not-a-url", ClientID: "cid"}).Validate(); err == nil {
		t.Error("enabled with invalid issuer must fail")
	}
}

func TestClusterConfigOIDCDefaults(t *testing.T) {
	cfg := DefaultClusterConfig()
	cfg.OIDC.Enabled = true
	cfg.ApplyDefaults()
	if cfg.OIDC.UsernameClaim != DefaultOIDCUsernameClaim {
		t.Errorf("usernameClaim = %q, want %q", cfg.OIDC.UsernameClaim, DefaultOIDCUsernameClaim)
	}
	if cfg.OIDC.GroupsClaim != DefaultOIDCGroupsClaim {
		t.Errorf("groupsClaim = %q, want %q", cfg.OIDC.GroupsClaim, DefaultOIDCGroupsClaim)
	}

	cfg2 := DefaultClusterConfig()
	cfg2.OIDC.Enabled = true
	cfg2.OIDC.IssuerURL = "https://idp.example.com" // clientID missing
	if err := cfg2.Validate(); err == nil {
		t.Error("cluster validate must reject OIDC without clientId")
	}
}
