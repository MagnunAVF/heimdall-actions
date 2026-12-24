package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
