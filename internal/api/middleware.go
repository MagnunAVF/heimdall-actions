package api

import (
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/gofiber/fiber/v3/middleware/requestid"
)

// errPanic marks errors produced from a recovered panic.
var errPanic = errors.New("recovered panic") //nolint:gochecknoglobals // package-private sentinel

// requestLogger writes one "request" record per request, after the error handler has set the
// final status. It logs the path only, never the query string, which may carry tokens, and
// from a verified token only the subject.
func requestLogger(log *slog.Logger) fiber.Handler {
	return func(c fiber.Ctx) error {
		start := time.Now()
		if err := c.Next(); err != nil {
			if herr := c.App().ErrorHandler(c, err); herr != nil {
				_ = c.SendStatus(fiber.StatusInternalServerError)
			}
		}
		status := c.Response().StatusCode()
		level := slog.LevelInfo
		if status >= fiber.StatusInternalServerError {
			level = slog.LevelError
		}
		attrs := []any{
			"method", c.Method(),
			"path", c.Path(),
			"status", status,
			"latency_ms", float64(time.Since(start).Microseconds()) / 1000,
			"request_id", requestid.FromContext(c),
		}
		if claims, ok := ClaimsFrom(c); ok {
			attrs = append(attrs, "sub", claims.Subject) // the only token claim ever logged
		}
		log.Log(c, level, "request", attrs...)
		return nil
	}
}

// recoverer turns a panic into errPanic (a 500 through the error handler) and logs the panic
// value with its stack.
func recoverer(log *slog.Logger) fiber.Handler {
	return recover.New(recover.Config{
		EnableStackTrace: true,
		StackTraceHandler: func(c fiber.Ctx, r any) {
			log.ErrorContext(c, "panic recovered",
				"panic", fmt.Sprint(r),
				"stack", string(debug.Stack()),
				"request_id", requestid.FromContext(c),
			)
		},
		PanicHandler: func(_ fiber.Ctx, r any) error {
			return fmt.Errorf("%w: %v", errPanic, r)
		},
	})
}
