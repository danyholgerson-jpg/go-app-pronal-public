package logger

import (
	"context"
	"log/slog"
	"os"
	"time"
)

// Init sets up structured JSON logging.
func Init(env string) {
	level := slog.LevelInfo
	if env == "development" {
		level = slog.LevelDebug
	}
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: level,
	})
	slog.SetDefault(slog.New(handler))
}

// RequestID returns a slog attribute for request tracing.
func RequestID(id string) slog.Attr {
	return slog.String("request_id", id)
}

// Error returns a slog attribute for errors.
func Error(err error) slog.Attr {
	return slog.Any("error", err)
}

// CtxWithRequestID returns a context with a request ID value.
type ctxKey string

const requestIDCtxKey ctxKey = "request_id"

// NewContextWithRequestID returns a new context with the request ID set.
func NewContextWithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDCtxKey, requestID)
}

// FromContext extracts the request ID from context.
func FromContext(ctx context.Context) string {
	if v := ctx.Value(requestIDCtxKey); v != nil {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// Sleep is a thin wrapper around time.Sleep that logs the duration at debug level.
func Sleep(d time.Duration) {
	slog.Debug("sleeping", "duration", d)
	time.Sleep(d)
}
