package backend

import (
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// notify raises a server-wide barrelman alert (no cluster scope, so it
// only reaches the global scope). Cluster-bound events go through the
// handlers' dispatchEvent instead.
func (s *Server) notify(event, severity, title, body string, labels map[string]string) {
	if s.h == nil {
		return
	}
	action := ""
	if i := strings.IndexByte(event, '.'); i > 0 {
		action = event[:i]
	}
	s.h.DispatchAlert(model.Alert{
		Event:     event,
		Severity:  severity,
		Title:     title,
		Body:      body,
		Action:    action,
		Timestamp: time.Now().UTC(),
		Labels:    labels,
	})
}
