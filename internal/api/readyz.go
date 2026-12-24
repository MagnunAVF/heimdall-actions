package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
)

// readinessTimeout bounds each readiness check.
const readinessTimeout = 2 * time.Second

// ReadinessCheck is one dependency /readyz asks about. Check returns nil when it is reachable.
type ReadinessCheck struct {
	Name  string
	Check func(context.Context) error
}

// readyz runs every check at once and answers 503 when any fails or outlives timeout. The body
// names what is down; the cause only goes to the log, because the route is open.
func readyz(checks []ReadinessCheck, timeout time.Duration, log *slog.Logger) fiber.Handler {
	return func(c fiber.Ctx) error {
		// Not c itself: Fiber reuses it, and a hung check can outlive the request.
		ctx, cancel := context.WithTimeout(c.Context(), timeout)
		defer cancel()

		results := make([]chan error, len(checks))
		for i, check := range checks {
			results[i] = make(chan error, 1)
			go func() { results[i] <- check.Check(ctx) }()
		}

		ready := true
		states := make(map[string]string, len(checks))
		for i, check := range checks {
			var err error
			select {
			case err = <-results[i]:
			case <-ctx.Done():
				// Another check may have used up the time; keep this one's answer if it has one.
				select {
				case err = <-results[i]:
				default:
					err = ctx.Err()
				}
			}
			states[check.Name] = "ok"
			if err != nil {
				ready = false
				states[check.Name] = "down"
				log.WarnContext(c, "readiness check failed",
					"check", check.Name, "error", err.Error(), "request_id", requestid.FromContext(c))
			}
		}
		if !ready {
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"status": "not ready", "checks": states})
		}
		return c.JSON(fiber.Map{"status": "ready"})
	}
}
