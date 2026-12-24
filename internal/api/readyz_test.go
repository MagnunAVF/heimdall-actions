package api_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/MagnunAVF/heimdall-actions/internal/api"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/obs"
)

func TestReadyz(t *testing.T) {
	up := func(context.Context) error { return nil }
	down := func(context.Context) error { return errors.New("dial tcp 10.0.0.7: refused") }
	tests := []struct {
		name            string
		postgres, redis func(context.Context) error
		wantStatus      int
		wantBody        string
	}{
		{"both up", up, up, http.StatusOK, `{"status":"ready"}`},
		{"postgres down", down, up, http.StatusServiceUnavailable, `{"status":"not ready","checks":{"postgres":"down","redis":"ok"}}`},
		{"redis down", up, down, http.StatusServiceUnavailable, `{"status":"not ready","checks":{"postgres":"ok","redis":"down"}}`},
		{"both down", down, down, http.StatusServiceUnavailable, `{"status":"not ready","checks":{"postgres":"down","redis":"down"}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := &logBuffer{}
			app := api.New(api.Options{
				Logger: obs.NewLogger(logs, slog.LevelDebug),
				Readiness: []api.ReadinessCheck{
					{Name: "postgres", Check: tt.postgres},
					{Name: "redis", Check: tt.redis},
				},
			})
			resp, body := do(t, app, http.MethodGet, "/readyz")
			assert.Equal(t, tt.wantStatus, resp.StatusCode)
			assert.JSONEq(t, tt.wantBody, body)
			if tt.wantStatus != http.StatusOK {
				assert.Contains(t, logs.String(), "10.0.0.7", "the cause goes to the log")
			}
		})
	}
}
