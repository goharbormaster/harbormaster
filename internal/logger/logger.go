package logger

import (
	"context"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/hashicorp/go-hclog"
)

const slogLevelTrace = slog.LevelDebug - 4

var _ hclog.Logger = (*SlogHCLogger)(nil)

func Handler(handlerType string, level slog.Level) slog.Handler {
	cwd, cwdErr := os.Getwd()

	opts := &slog.HandlerOptions{
		Level:     level,
		AddSource: true,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if handlerType == "plugin" {
				switch a.Key {
				case slog.MessageKey:
					a.Key = "@message"
				case slog.LevelKey:
					a.Key = "@level"
					a.Value = slog.StringValue(strings.ToLower(a.Value.String()))
				}
			} else if a.Key == slog.MessageKey {
				a.Key = "message"
			}

			if a.Key == slog.SourceKey && cwdErr == nil {
				if src, ok := a.Value.Any().(*slog.Source); ok && src != nil {
					if rel, relErr := filepath.Rel(cwd, src.File); relErr == nil {
						a.Value = slog.AnyValue(&slog.Source{
							Function: src.Function,
							File:     rel,
							Line:     src.Line,
						})
					}
				}
			}

			return a
		},
	}

	switch handlerType {
	case "plugin":
		return slog.NewJSONHandler(os.Stderr, opts)
	case "json":
		return slog.NewJSONHandler(os.Stdout, opts)
	default:
		return slog.NewTextHandler(os.Stdout, opts)
	}
}

// SlogHCLogger adapts a standard *slog.Logger to the hashicorp/go-hclog.Logger interface.
type SlogHCLogger struct {
	logger      *slog.Logger
	name        string
	impliedArgs []any
	minLevel    *atomic.Int64
}

func NewHCLogAdapter(l *slog.Logger) hclog.Logger {
	if l == nil {
		l = slog.Default()
	}
	lvl := &atomic.Int64{}
	lvl.Store(int64(hclog.Trace))

	return &SlogHCLogger{
		logger:   l,
		minLevel: lvl,
	}
}

func (s *SlogHCLogger) isLevelEnabled(hcLvl hclog.Level, slogLvl slog.Level) bool {
	if s.minLevel != nil && hcLvl < hclog.Level(s.minLevel.Load()) {
		return false
	}
	return s.logger.Enabled(context.Background(), slogLvl)
}

func (s *SlogHCLogger) log(hcLvl hclog.Level, slogLvl slog.Level, msg string, args ...any) {
	if !s.isLevelEnabled(hcLvl, slogLvl) {
		return
	}

	var pc uintptr
	var pcs [1]uintptr
	if runtime.Callers(3, pcs[:]) > 0 {
		pc = pcs[0]
	}

	r := slog.NewRecord(time.Now(), slogLvl, msg, pc)
	if s.name != "" {
		r.AddAttrs(slog.String("plugin_logger", s.name))
	}
	r.Add(args...)

	_ = s.logger.Handler().Handle(context.Background(), r)
}

func (s *SlogHCLogger) Log(level hclog.Level, msg string, args ...any) {
	s.log(level, toSlogLevel(level), msg, args...)
}

func (s *SlogHCLogger) Trace(msg string, args ...any) {
	s.log(hclog.Trace, slogLevelTrace, msg, args...)
}

func (s *SlogHCLogger) Debug(msg string, args ...any) {
	s.log(hclog.Debug, slog.LevelDebug, msg, args...)
}

func (s *SlogHCLogger) Info(msg string, args ...any) {
	// go-plugin logs every client shutdown at Info ("plugin process
	// exited"); we launch+kill a plugin process per operation (e.g.
	// every 5s power poll), so that routine lifecycle line would
	// flood the server log and the Web UI job-log mirror. Demote it
	// to Debug — still visible when debugging plugin lifecycle.
	if msg == "plugin process exited" {
		s.log(hclog.Info, slog.LevelDebug, msg, args...)
		return
	}
	s.log(hclog.Info, slog.LevelInfo, msg, args...)
}

func (s *SlogHCLogger) Warn(msg string, args ...any) {
	s.log(hclog.Warn, slog.LevelWarn, msg, args...)
}

func (s *SlogHCLogger) Error(msg string, args ...any) {
	s.log(hclog.Error, slog.LevelError, msg, args...)
}

func (s *SlogHCLogger) IsTrace() bool { return s.isLevelEnabled(hclog.Trace, slogLevelTrace) }
func (s *SlogHCLogger) IsDebug() bool { return s.isLevelEnabled(hclog.Debug, slog.LevelDebug) }
func (s *SlogHCLogger) IsInfo() bool  { return s.isLevelEnabled(hclog.Info, slog.LevelInfo) }
func (s *SlogHCLogger) IsWarn() bool  { return s.isLevelEnabled(hclog.Warn, slog.LevelWarn) }
func (s *SlogHCLogger) IsError() bool { return s.isLevelEnabled(hclog.Error, slog.LevelError) }

func (s *SlogHCLogger) ImpliedArgs() []any {
	return slices.Clone(s.impliedArgs)
}

func (s *SlogHCLogger) With(args ...any) hclog.Logger {
	return &SlogHCLogger{
		logger:      s.logger.With(args...),
		name:        s.name,
		impliedArgs: append(slices.Clone(s.impliedArgs), args...),
		minLevel:    s.minLevel,
	}
}

func (s *SlogHCLogger) Name() string { return s.name }

func (s *SlogHCLogger) Named(name string) hclog.Logger {
	newName := name
	if s.name != "" {
		newName = s.name + "." + name
	}
	return &SlogHCLogger{
		logger:      s.logger,
		name:        newName,
		impliedArgs: slices.Clone(s.impliedArgs),
		minLevel:    s.minLevel,
	}
}

func (s *SlogHCLogger) ResetNamed(name string) hclog.Logger {
	return &SlogHCLogger{
		logger:      s.logger,
		name:        name,
		impliedArgs: slices.Clone(s.impliedArgs),
		minLevel:    s.minLevel,
	}
}

func (s *SlogHCLogger) SetLevel(level hclog.Level) {
	if s.minLevel != nil {
		s.minLevel.Store(int64(level))
	}
}

func (s *SlogHCLogger) GetLevel() hclog.Level {
	if s.minLevel != nil {
		return hclog.Level(s.minLevel.Load())
	}
	return hclog.Trace
}

func (s *SlogHCLogger) StandardLogger(opts *hclog.StandardLoggerOptions) *log.Logger {
	return log.New(s.StandardWriter(opts), "", 0)
}

// stdlogWriter forwards stdlib log lines back through the adapter, so they
// keep the configured level filtering and the handler's formatting instead
// of bypassing both with a raw os.Stdout write (go-plugin hands its yamux
// logger through StandardLogger; the "plugin" handler writes to stderr, so
// stdout was also the wrong stream).
type stdlogWriter struct {
	l           *SlogHCLogger
	inferLevels bool
}

var stdlogLevelPrefixes = []struct {
	prefix string
	level  hclog.Level
}{
	{"[TRACE]", hclog.Trace},
	{"[DEBUG]", hclog.Debug},
	{"[INFO]", hclog.Info},
	{"[WARN]", hclog.Warn},
	{"[ERROR]", hclog.Error},
}

func (w stdlogWriter) Write(p []byte) (int, error) {
	msg := strings.TrimSpace(string(p))
	lvl := hclog.Info
	if w.inferLevels {
		for _, pl := range stdlogLevelPrefixes {
			if strings.HasPrefix(msg, pl.prefix) {
				lvl = pl.level
				msg = strings.TrimSpace(strings.TrimPrefix(msg, pl.prefix))
				break
			}
		}
	}
	w.l.Log(lvl, msg)
	return len(p), nil
}

func (s *SlogHCLogger) StandardWriter(opts *hclog.StandardLoggerOptions) io.Writer {
	return stdlogWriter{l: s, inferLevels: opts != nil && opts.InferLevels}
}

func toSlogLevel(l hclog.Level) slog.Level {
	switch l {
	case hclog.Trace:
		return slogLevelTrace
	case hclog.Debug:
		return slog.LevelDebug
	case hclog.Info:
		return slog.LevelInfo
	case hclog.Warn:
		return slog.LevelWarn
	case hclog.Error:
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
