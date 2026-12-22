package api

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"

	"github.com/MagnunAVF/heimdall-actions/internal/api/auth"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
)

// TokenVerifier verifies a raw bearer token and returns its claims. *auth.Verifier implements
// it. Errors wrapping errs.ErrUnavailable become 503; any other error becomes 401.
type TokenVerifier interface {
	Verify(ctx context.Context, raw string) (auth.Claims, error)
}

// claimsKey is the Fiber locals key for the verified claims.
type claimsKey struct{}

const (
	challenge        = `Bearer realm="heimdall"`
	invalidChallenge = `Bearer realm="heimdall", error="invalid_token"`
)

// ClaimsFrom returns the verified claims of the request, set by the auth middleware on
// /api/v1 routes. ok is false outside the protected group.
func ClaimsFrom(c fiber.Ctx) (auth.Claims, bool) {
	claims, ok := c.Locals(claimsKey{}).(auth.Claims)
	return claims, ok
}

// requireAuth rejects requests without a valid bearer token and stores the verified claims.
// A nil verifier rejects everything. Only the rejection reason is logged, never the token.
func requireAuth(v TokenVerifier, log *slog.Logger) fiber.Handler {
	return func(c fiber.Ctx) error {
		header := c.Get(fiber.HeaderAuthorization)
		if header == "" {
			c.Set(fiber.HeaderWWWAuthenticate, challenge)
			return reject(c, log, "missing token")
		}
		raw, ok := bearerToken(header)
		if !ok {
			c.Set(fiber.HeaderWWWAuthenticate, invalidChallenge)
			return reject(c, log, "malformed authorization header")
		}
		if v == nil {
			c.Set(fiber.HeaderWWWAuthenticate, invalidChallenge)
			return reject(c, log, "no token verifier configured")
		}

		claims, err := v.Verify(c, raw)
		switch {
		case errors.Is(err, errs.ErrUnavailable):
			log.WarnContext(c, "auth unavailable", "error", err.Error(), "request_id", requestid.FromContext(c))
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "service unavailable"})
		case err != nil:
			c.Set(fiber.HeaderWWWAuthenticate, invalidChallenge)
			return reject(c, log, err.Error())
		}
		c.Locals(claimsKey{}, claims)
		return c.Next()
	}
}

// reject logs reason (fixed text, no token contents) and answers 401 through the error handler.
func reject(c fiber.Ctx, log *slog.Logger, reason string) error {
	log.InfoContext(c, "auth rejected", "reason", reason, "request_id", requestid.FromContext(c))
	return fiber.ErrUnauthorized
}

// bearerToken extracts the token from "Bearer <token>"; the scheme is case-insensitive and the
// token must be a single field.
func bearerToken(header string) (string, bool) {
	fields := strings.Fields(header)
	if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") {
		return "", false
	}
	return fields[1], true
}

// me returns the verified claims. ENG-14 replaces this with the stored user.
func me(c fiber.Ctx) error {
	claims, ok := ClaimsFrom(c)
	if !ok {
		return fiber.ErrUnauthorized
	}
	return c.JSON(claims)
}
