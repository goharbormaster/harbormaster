package handlers

import (
	"context"
	"fmt"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// credentialReminderTick is how often vault credentials are checked for
// expiry / rotation due dates.
const credentialReminderTick = 6 * time.Hour

// credentialExpiryWarning is how long before expiry a reminder fires.
const credentialExpiryWarning = 14 * 24 * time.Hour

// credentialReminderReason classifies a credential's reminder state
// ("" = nothing due): expired, expiring soon, or due for rotation.
func credentialReminderReason(e model.QuartermasterEntry, now time.Time) string {
	switch {
	case e.ExpiresAt != nil && now.After(*e.ExpiresAt):
		return "expired"
	case e.ExpiresAt != nil && e.ExpiresAt.Sub(now) <= credentialExpiryWarning:
		return "expiring soon"
	case e.RotateAfterDays > 0 && now.Sub(e.UpdatedAt) >= time.Duration(e.RotateAfterDays)*24*time.Hour:
		return "due for rotation"
	}
	return ""
}

// credentialReminderLoop alerts (through barrelmen) about credentials
// that are expired, expiring soon, or due for rotation.
func (s *Server) credentialReminderLoop() {
	defer s.loopsWG.Done()
	ticker := time.NewTicker(credentialReminderTick)
	defer ticker.Stop()
	for {
		select {
		case <-s.reminderDone:
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			s.checkCredentialReminders(ctx)
			cancel()
		}
	}
}

// checkCredentialReminders dispatches at most one alert per credential,
// reason and day.
func (s *Server) checkCredentialReminders(ctx context.Context) {
	if s.quartermaster == nil {
		return
	}
	entries, err := s.quartermaster.List(ctx)
	if err != nil {
		return
	}
	now := time.Now().UTC()
	for _, e := range entries {
		reason := credentialReminderReason(e, now)
		if reason == "" {
			continue
		}
		key := e.ID + "|" + reason + "|" + now.Format("2006-01-02")
		s.remindedMu.Lock()
		if s.reminded == nil {
			s.reminded = map[string]bool{}
		}
		already := s.reminded[key]
		s.reminded[key] = true
		s.remindedMu.Unlock()
		if already {
			continue
		}
		s.dispatchEvent("quartermaster.credential-due", "warning",
			fmt.Sprintf("Credential %q is %s", e.Name, reason), e.Kind, "quartermaster", nil,
			map[string]string{"credential": e.ID, "kind": e.Kind, "reason": reason})
	}
}
