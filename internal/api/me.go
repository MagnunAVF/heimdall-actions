package api

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
	"github.com/google/uuid"

	"github.com/MagnunAVF/heimdall-actions/internal/api/auth"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
	"github.com/MagnunAVF/heimdall-actions/internal/store"
)

// storeTimeout bounds the store work of one request.
const storeTimeout = 5 * time.Second

// userResponse is a stored user as the API returns it.
type userResponse struct {
	ID        uuid.UUID `json:"id"`
	Sub       string    `json:"sub"`
	Username  string    `json:"username"`
	Email     *string   `json:"email"` // null when the token has none
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// me saves the token's user, creating it on the first call, and returns the stored row.
func me(st store.Store, timeout time.Duration, log *slog.Logger) fiber.Handler {
	return func(c fiber.Ctx) error {
		claims, ok := ClaimsFrom(c)
		if !ok {
			return fiber.ErrUnauthorized
		}
		if st == nil {
			return storeUnavailable(c, log, "no store configured")
		}

		ctx, cancel := context.WithTimeout(c.Context(), timeout)
		defer cancel()
		u, err := st.UpsertUser(ctx, userParams(claims))
		switch {
		case errors.Is(err, errs.ErrUnavailable), errors.Is(err, context.DeadlineExceeded):
			return storeUnavailable(c, log, err.Error())
		case err != nil:
			return err // logged by the error handler, which answers a generic 500
		}
		return c.JSON(userResponse{
			ID: u.ID, Sub: u.Sub, Username: u.Username, Email: u.Email,
			CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt,
		})
	}
}

// userParams maps verified claims to a user row. The username is required, so a token without
// one uses its subject.
func userParams(claims auth.Claims) store.UpsertUserParams {
	p := store.UpsertUserParams{Sub: claims.Subject, Username: claims.PreferredUsername}
	if p.Username == "" {
		p.Username = claims.Subject
	}
	if claims.Email != "" {
		p.Email = &claims.Email
	}
	return p
}

func storeUnavailable(c fiber.Ctx, log *slog.Logger, reason string) error {
	log.WarnContext(c, "store unavailable", "error", reason, "request_id", requestid.FromContext(c))
	return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "service unavailable"})
}
