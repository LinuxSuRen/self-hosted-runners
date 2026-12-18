// Package logger is the single logging outlet of the server.
package logger

import (
	"io"
	"log/slog"
	"os"
)

// New builds the application logger. Logs go to stdout in a compact text
// form; sensitive values (tokens, passwords, env values) must never be logged.
func New(w io.Writer) *slog.Logger {
	if w == nil {
		w = os.Stdout
	}
	handler := slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo})
	return slog.New(handler)
}
