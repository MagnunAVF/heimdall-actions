package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/api/auth"
	"github.com/MagnunAVF/heimdall-actions/internal/store"
)

// These tests are in package api to use short time limits.

func TestReadyzHangingCheck(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	app := fiber.New()
	app.Get("/readyz", readyz([]ReadinessCheck{
		{Name: "hung", Check: func(context.Context) error { <-release; return nil }}, // ignores its context
		{Name: "a", Check: func(context.Context) error { return nil }},
		{Name: "b", Check: func(context.Context) error { return nil }},
		{Name: "c", Check: func(context.Context) error { return nil }},
	}, 20*time.Millisecond, slog.New(slog.DiscardHandler)))

	resp, err := app.Test(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", nil))
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	assert.JSONEq(t, `{"status":"not ready","checks":{"hung":"down","a":"ok","b":"ok","c":"ok"}}`, string(body))
}

// slowStore answers only when the caller gives up, like a pool waiting on a dead network.
type slowStore struct{ store.Store }

func (slowStore) UpsertUser(ctx context.Context, _ store.UpsertUserParams) (store.User, error) {
	<-ctx.Done()
	return store.User{}, fmt.Errorf("upserting user: %w", ctx.Err())
}

func TestMeSlowStore(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	app := fiber.New(fiber.Config{ErrorHandler: errorHandler(log)})
	app.Get("/me", func(c fiber.Ctx) error {
		c.Locals(claimsKey{}, auth.Claims{Subject: "sub-1"})
		return c.Next()
	}, me(slowStore{}, 20*time.Millisecond, log))

	resp, err := app.Test(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/me", nil))
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
}
