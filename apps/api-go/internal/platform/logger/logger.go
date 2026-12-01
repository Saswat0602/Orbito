package logger

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
)

type contextKey string

const loggerContextKey contextKey = "logger"

// New creates a structured JSON logger in production and a colorized human-readable logger in development.
func New(isProduction bool, w ...io.Writer) *slog.Logger {
	var out io.Writer = os.Stdout
	if len(w) > 0 && w[0] != nil {
		out = w[0]
	}

	if isProduction {
		return slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{
			Level: slog.LevelInfo,
		}))
	}

	return slog.New(newPrettyHandler(out, slog.LevelDebug))
}

// WithContext returns a new context with the logger attached.
func WithContext(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerContextKey, l)
}

// FromContext extracts the logger from the context or returns the default slog logger.
func FromContext(ctx context.Context) *slog.Logger {
	if ctx == nil {
		return slog.Default()
	}
	if l, ok := ctx.Value(loggerContextKey).(*slog.Logger); ok && l != nil {
		return l
	}
	return slog.Default()
}

type prettyHandler struct {
	out   io.Writer
	level slog.Level
	mu    *sync.Mutex
	attrs []slog.Attr
}

func newPrettyHandler(out io.Writer, level slog.Level) *prettyHandler {
	return &prettyHandler{out: out, level: level, mu: &sync.Mutex{}}
}

func (h *prettyHandler) Enabled(_ context.Context, lvl slog.Level) bool {
	return lvl >= h.level
}

func (h *prettyHandler) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	b.WriteString("\033[90m")
	b.WriteString(r.Time.Format("15:04:05.000"))
	b.WriteString("\033[0m ")
	b.WriteString(formatLevelBadge(r.Level))
	b.WriteString(" \033[1m")
	b.WriteString(r.Message)
	b.WriteString("\033[0m")

	appendAttr := func(a slog.Attr) {
		if a.Equal(slog.Attr{}) {
			return
		}
		b.WriteString(" \033[36m")
		b.WriteString(a.Key)
		b.WriteString("\033[0m=")
		b.WriteString(fmt.Sprint(a.Value.Any()))
	}

	for _, a := range h.attrs {
		appendAttr(a)
	}
	r.Attrs(func(a slog.Attr) bool {
		appendAttr(a)
		return true
	})
	b.WriteByte('\n')

	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := io.WriteString(h.out, b.String())
	return err
}

func (h *prettyHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	combined := make([]slog.Attr, 0, len(h.attrs)+len(attrs))
	combined = append(combined, h.attrs...)
	combined = append(combined, attrs...)
	return &prettyHandler{out: h.out, level: h.level, mu: h.mu, attrs: combined}
}

func (h *prettyHandler) WithGroup(_ string) slog.Handler {
	return h
}

func formatLevelBadge(lvl slog.Level) string {
	switch {
	case lvl >= slog.LevelError:
		return "\033[31mERR\033[0m"
	case lvl >= slog.LevelWarn:
		return "\033[33mWRN\033[0m"
	case lvl >= slog.LevelInfo:
		return "\033[32mINF\033[0m"
	default:
		return "\033[35mDBG\033[0m"
	}
}
