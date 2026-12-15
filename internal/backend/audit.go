package backend

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Audit events for HarborMaster-as-Code / compliance exports: a
// small append-only JSONL log in the data directory recording
// sensitive mutations (settings saves, exports themselves) with the
// acting identity. Best-effort by design — failures are logged by
// callers' absence, never failing the primary operation. Included
// in GET /api/jobs/export JSON output as "settingsEvents".

type auditEvent struct {
	Time     time.Time `json:"time"`
	Actor    string    `json:"actor,omitempty"`
	Subject  string    `json:"subject,omitempty"`
	Provider string    `json:"provider,omitempty"`
	Action   string    `json:"action"`
	Detail   string    `json:"detail,omitempty"`
}

func (s *Server) auditLogPath() string {
	return filepath.Join(s.configSnapshot().DataDir, "audit.jsonl")
}

func (s *Server) recordAuditEvent(r *http.Request, action, detail string) {
	ev := auditEvent{Time: time.Now().UTC(), Action: action, Detail: detail}
	if r != nil {
		if identity, ok := s.authenticate(r); ok && identity != nil {
			ev.Actor = identity.Username
			ev.Subject = identity.Subject
			ev.Provider = identity.Provider
		}
	}
	data, err := json.Marshal(ev)
	if err != nil {
		return
	}
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	path := s.auditLogPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s\n", data)
}

// loadAuditEvents reads the audit log (newest last), skipping
// malformed lines. Capped at the last 10000 events.
func (s *Server) loadAuditEvents() []auditEvent {
	path := s.auditLogPath()
	f, err := os.Open(path)
	if err != nil {
		return []auditEvent{}
	}
	defer f.Close()
	var events []auditEvent
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var ev auditEvent
		if err := json.Unmarshal(line, &ev); err == nil {
			events = append(events, ev)
		}
	}
	if len(events) > 10000 {
		events = events[len(events)-10000:]
	}
	if events == nil {
		events = []auditEvent{}
	}
	return events
}
