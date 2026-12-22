// Package api holds the HTTP API: the Fiber app, its routes and middleware, and the server
// lifecycle. It never touches SQL or Kubernetes.
package api

import (
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
)

// Server timeouts. A non-zero ReadTimeout also lets graceful shutdown close keep-alive
// connections that never send another request.
const (
	readTimeout  = 10 * time.Second
	writeTimeout = 30 * time.Second
	idleTimeout  = 60 * time.Second
)

// Options configures New.
type Options struct {
	// Logger receives request logs and recovered panics. Required.
	Logger *slog.Logger
	// Verifier checks bearer tokens on every /api/v1 route. nil fails closed: every /api/v1
	// request gets 401.
	Verifier TokenVerifier
}

// New builds the API app: request id, request logging, panic recovery, a JSON error handler
// and the routes. /healthz and /readyz are open; everything under /api/v1, including unknown
// paths, requires a valid bearer token.
func New(opts Options) *fiber.App {
	log := opts.Logger
	app := fiber.New(fiber.Config{
		AppName:      "heimdall-api",
		ReadTimeout:  readTimeout,
		WriteTimeout: writeTimeout,
		IdleTimeout:  idleTimeout,
		ErrorHandler: errorHandler(log),
	})

	app.Use(requestid.New())
	app.Use(requestLogger(log))
	app.Use(recoverer(log))

	app.Get("/healthz", healthz)
	app.Get("/readyz", readyz)

	v1 := app.Group("/api/v1", requireAuth(opts.Verifier, log))
	v1.Get("/me", me)

	return app
}

func healthz(c fiber.Ctx) error {
	return c.JSON(fiber.Map{"status": "ok"})
}

// readyz is a stub until the API has dependencies to check (ENG-14).
func readyz(c fiber.Ctx) error {
	return c.JSON(fiber.Map{"status": "ready"})
}

// errorHandler writes every error as {"error": "..."}. Client errors keep Fiber's message;
// anything else becomes a generic 500 so internal details never reach the client.
func errorHandler(log *slog.Logger) fiber.ErrorHandler {
	return func(c fiber.Ctx, err error) error {
		code := fiber.StatusInternalServerError
		msg := "internal server error"

		var fe *fiber.Error
		switch {
		case errors.As(err, &fe) && fe.Code < fiber.StatusInternalServerError:
			code, msg = fe.Code, strings.ToLower(fe.Message)
		case errors.Is(err, errPanic):
			// Already logged with its stack by the recoverer.
		default:
			log.ErrorContext(c, "unhandled error", "error", err.Error(), "request_id", requestid.FromContext(c))
		}
		return c.Status(code).JSON(fiber.Map{"error": msg})
	}
}
