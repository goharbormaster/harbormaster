package handlers

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
)

const internalLogFlag = "_web_ui_internal"

// --- slog.Handler Implementation ---

func (h *multiHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.base.Enabled(ctx, level)
}

func (h *multiHandler) Handle(ctx context.Context, r slog.Record) error {
	// 1. Forward clean record (without internal deduplication flag) to base logger
	cleanRecord := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	var isInternal bool
	var clusterName string

	for _, a := range h.attrs {
		if a.Key == "cluster" {
			clusterName = a.Value.String()
		}
	}

	r.Attrs(func(a slog.Attr) bool {
		if a.Key == internalLogFlag {
			isInternal = true
			return true
		}
		if a.Key == "cluster" {
			clusterName = a.Value.String()
		}
		cleanRecord.AddAttrs(a)
		return true
	})

	err := h.base.Handle(ctx, cleanRecord)

	// 2. Avoid duplicating messages already written directly by job.log / job.fail
	if isInternal {
		return err
	}

	// 3. Format a human-readable line for the Web UI console
	prefix := strings.Join(h.groups, ".")
	parts := make([]string, 0, len(h.attrs)+cleanRecord.NumAttrs())

	for _, a := range h.attrs {
		parts = appendFormattedAttr(parts, prefix, a)
	}
	cleanRecord.Attrs(func(a slog.Attr) bool {
		parts = appendFormattedAttr(parts, prefix, a)
		return true
	})

	msg := fmt.Sprintf("[%s] %s", strings.ToUpper(r.Level.String()), r.Message)
	if len(parts) > 0 {
		msg += " (" + strings.Join(parts, ", ") + ")"
	}

	h.server.jobMgr.AppendExternalLog(clusterName, msg)
	return err
}

func (h *multiHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	return &multiHandler{
		base:   h.base.WithAttrs(attrs),
		server: h.server,
		attrs:  append(slices.Clone(h.attrs), attrs...),
		groups: slices.Clone(h.groups),
	}
}

func (h *multiHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return &multiHandler{
		base:   h.base.WithGroup(name),
		server: h.server,
		attrs:  slices.Clone(h.attrs),
		groups: append(slices.Clone(h.groups), name),
	}
}

func appendFormattedAttr(dst []string, prefix string, a slog.Attr) []string {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return dst
	}

	key := a.Key
	if prefix != "" && key != "" {
		key = prefix + "." + key
	} else if prefix != "" {
		key = prefix
	}

	if a.Value.Kind() == slog.KindGroup {
		for _, sub := range a.Value.Group() {
			dst = appendFormattedAttr(dst, key, sub)
		}
		return dst
	}

	return append(dst, fmt.Sprintf("%s=%v", key, a.Value.Any()))
}

// External log routing into job buffers lives in internal/jobs.Manager
// (AppendExternalLog), wired via the job log hook in NewServer.
