package api

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/gofiber/fiber/v3"
)

// Serve runs app on ln until ctx is done, then shuts down gracefully: it stops accepting
// connections and waits at most timeout for in-flight requests. It returns nil after a clean
// shutdown, an error wrapping context.DeadlineExceeded when requests outlive the timeout, or
// the error that stopped the server before ctx was done.
func Serve(ctx context.Context, app *fiber.App, ln net.Listener, timeout time.Duration) error {
	served := make(chan error, 1)
	go func() {
		served <- app.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true})
	}()

	select {
	case err := <-served:
		if err != nil {
			return fmt.Errorf("serving: %w", err)
		}
		return nil
	case <-ctx.Done():
	}

	if err := app.ShutdownWithTimeout(timeout); err != nil {
		return fmt.Errorf("shutting down: %w", err)
	}
	if err := <-served; err != nil {
		return fmt.Errorf("serving: %w", err)
	}
	return nil
}
