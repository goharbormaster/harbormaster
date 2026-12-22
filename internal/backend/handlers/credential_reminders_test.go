package handlers

import (
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestCredentialReminderReason(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	past := now.Add(-time.Hour)
	soon := now.Add(24 * time.Hour)
	later := now.Add(30 * 24 * time.Hour)
	old := now.Add(-10 * 24 * time.Hour)

	cases := []struct {
		name string
		e    model.QuartermasterEntry
		want string
	}{
		{"nothing due", model.QuartermasterEntry{UpdatedAt: now}, ""},
		{"expired", model.QuartermasterEntry{ExpiresAt: &past}, "expired"},
		{"expiring soon", model.QuartermasterEntry{ExpiresAt: &soon}, "expiring soon"},
		{"not yet expiring", model.QuartermasterEntry{ExpiresAt: &later}, ""},
		{"rotation due", model.QuartermasterEntry{UpdatedAt: old, RotateAfterDays: 5}, "due for rotation"},
		{"rotation not due", model.QuartermasterEntry{UpdatedAt: now, RotateAfterDays: 5}, ""},
		{"expiry wins over rotation", model.QuartermasterEntry{UpdatedAt: old, RotateAfterDays: 5, ExpiresAt: &past}, "expired"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := credentialReminderReason(c.e, now); got != c.want {
				t.Fatalf("reason = %q, want %q", got, c.want)
			}
		})
	}
}
