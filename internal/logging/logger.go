package logging

import (
	"context"
	"io"
	"log/slog"
	"os"
	"time"

	tint "github.com/lmittmann/tint"
)

var defaultLogger *slog.Logger

func init() {
	defaultLogger = slog.New(newHandler(os.Stdout, slog.LevelInfo, false))
	slog.SetDefault(defaultLogger)
}

// SetupLogger configures the global logger with a specific level and writer.
// When debug is true, every message is prefixed with "[DEBUG]".
func SetupLogger(writer io.Writer, level slog.Level, debug bool) *slog.Logger {
	if writer == nil {
		writer = os.Stderr
	}

	logger := slog.New(newHandler(writer, level, debug))
	slog.SetDefault(logger)
	defaultLogger = logger
	return logger
}

// newHandler builds a tinted text handler. Colors are only enabled when the
// writer is a terminal and NO_COLOR is not set, so redirected output stays
// free of ANSI escape sequences.
func newHandler(writer io.Writer, level slog.Level, debug bool) slog.Handler {
	return tint.NewTextHandler(writer, &tint.Options{
		Level:      level,
		TimeFormat: time.TimeOnly,
		NoColor:    os.Getenv("NO_COLOR") != "" || !isTerminal(writer),
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if debug && len(groups) == 0 && a.Key == slog.MessageKey {
				a.Value = slog.StringValue("[DEBUG] " + a.Value.String())
			}
			return a
		},
	})
}

// isTerminal reports whether the writer is a character device (a TTY).
func isTerminal(writer io.Writer) bool {
	file, ok := writer.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// Logger returns the configured default slog.Logger.
func Logger() *slog.Logger {
	return defaultLogger
}

// WithUser returns a logger annotated with a user ID and alias.
func WithUser(ctx context.Context, userID, alias string) *slog.Logger {
	return defaultLogger.With(
		slog.String("user_id", userID),
		slog.String("alias", alias),
	)
}

// WithSession returns a logger annotated with session details.
func WithSession(ctx context.Context, sessionID, userID, alias string) *slog.Logger {
	return defaultLogger.With(
		slog.String("session_id", sessionID),
		slog.String("user_id", userID),
		slog.String("alias", alias),
	)
}
