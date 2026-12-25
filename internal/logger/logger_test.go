package logger

import (
	"context"
	"log/slog"
	"testing"

	"github.com/hashicorp/go-hclog"
)

type captureHandler struct {
	levels []slog.Level
	msgs   []string
}

func (h *captureHandler) Enabled(_ context.Context, _ slog.Level) bool { return true }
func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	h.levels = append(h.levels, r.Level)
	h.msgs = append(h.msgs, r.Message)
	return nil
}
func (h *captureHandler) WithAttrs(_ []slog.Attr) slog.Handler { return h }
func (h *captureHandler) WithGroup(_ string) slog.Handler      { return h }

// go-plugin reports every client shutdown as Info("plugin process
// exited"); with a launch per operation that floods logs/job mirrors
// at the default level, so it is demoted to Debug.
func TestHCLogAdapterDemotesPluginProcessExited(t *testing.T) {
	capture := &captureHandler{}
	adapter := NewHCLogAdapter(slog.New(capture))

	adapter.Info("plugin process exited", "plugin", "x.hdp", "id", 42)
	adapter.Info("something normal")

	if len(capture.levels) != 2 {
		t.Fatalf("captured %d records, want 2", len(capture.levels))
	}
	if capture.levels[0] != slog.LevelDebug {
		t.Errorf("plugin process exited level = %v, want DEBUG", capture.levels[0])
	}
	if capture.levels[1] != slog.LevelInfo {
		t.Errorf("normal info level = %v, want INFO", capture.levels[1])
	}
}

// StandardWriter backs go-plugin's stdlib-logger bridge: lines must flow
// through the adapter (level mapping + handler formatting), not raw stdout.
func TestHCLogAdapterStandardWriterUsesLogger(t *testing.T) {
	capture := &captureHandler{}
	adapter := NewHCLogAdapter(slog.New(capture))

	w := adapter.StandardWriter(&hclog.StandardLoggerOptions{InferLevels: true})
	if _, err := w.Write([]byte("[ERROR] yamux stream reset\n")); err != nil {
		t.Fatal(err)
	}

	if len(capture.msgs) != 1 {
		t.Fatalf("captured %d records, want 1", len(capture.msgs))
	}
	if capture.levels[0] != slog.LevelError {
		t.Errorf("level = %v, want ERROR", capture.levels[0])
	}
	if capture.msgs[0] != "yamux stream reset" {
		t.Errorf("message = %q, want the prefix stripped", capture.msgs[0])
	}
}
