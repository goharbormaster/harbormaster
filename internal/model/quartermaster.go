package model

import "time"

// Credential kinds stored in the credential vault. User-created
// credentials use the first four; the remaining kinds are reserved
// for HarborMaster-generated (system) secrets custodied by the
// vault on behalf of internal subsystems.
const (
	QuartermasterKindSSHPassword      = "ssh-password"
	QuartermasterKindSSHPrivateKey    = "ssh-private-key"
	QuartermasterKindAPIToken         = "api-token"
	QuartermasterKindGenericSecret    = "generic-secret"
	QuartermasterKindWebhookSigning   = "webhook-signing-key"
	QuartermasterKindWebhookSecret    = "webhook-secret"
	QuartermasterKindOIDCRefreshToken = "oidc-refresh-token"
)

// IsSystemQuartermasterKind reports whether kind is reserved for
// HarborMaster-generated secrets (only the vault service itself
// may create records of these kinds, as System records).
func IsSystemQuartermasterKind(kind string) bool {
	switch kind {
	case QuartermasterKindWebhookSigning, QuartermasterKindWebhookSecret, QuartermasterKindOIDCRefreshToken:
		return true
	}
	return false
}

// ValidUserQuartermasterKind reports whether kind may be created via
// the credentials API by an operator.
func ValidUserQuartermasterKind(kind string) bool {
	switch kind {
	case QuartermasterKindSSHPassword, QuartermasterKindSSHPrivateKey, QuartermasterKindAPIToken, QuartermasterKindGenericSecret:
		return true
	}
	return false
}

// QuartermasterEntry is one encrypted Quartermaster record. Ciphertext is the
// AES-256-GCM(DEK, secret) and WrappedDEK is AES-256-GCM(KEK, DEK);
// plaintext secrets and the KEK are never stored. System records
// are HarborMaster-generated secrets (created/rotated internally
// only; the API refuses user mutation of them).
type QuartermasterEntry struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	System     bool       `json:"system,omitempty"`
	Ciphertext []byte     `json:"ciphertext"`
	WrappedDEK []byte     `json:"wrappedDek"`
	KeyVersion int        `json:"keyVersion"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	// ExpiresAt is when the secret stops being valid (nil = no expiry).
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	// RotateAfterDays reminds to rotate the credential N days after its
	// last update (0 = no reminder).
	RotateAfterDays int `json:"rotateAfterDays,omitempty"`
}

func cloneQuartermasterEntry(c QuartermasterEntry) QuartermasterEntry {
	cp := c
	if c.Ciphertext != nil {
		cp.Ciphertext = append([]byte(nil), c.Ciphertext...)
	}
	if c.WrappedDEK != nil {
		cp.WrappedDEK = append([]byte(nil), c.WrappedDEK...)
	}
	if c.LastUsedAt != nil {
		t := *c.LastUsedAt
		cp.LastUsedAt = &t
	}
	return cp
}

// CloneQuartermasterEntry returns a deep copy safe for callers to mutate.
func CloneQuartermasterEntry(c QuartermasterEntry) QuartermasterEntry {
	return cloneQuartermasterEntry(c)
}
