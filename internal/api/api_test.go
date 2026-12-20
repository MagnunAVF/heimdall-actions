package api_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/api"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/obs"
)

// logBuffer is a goroutine-safe sink for the JSON logger, so tests can inspect every record.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// records returns every log line decoded as a JSON object.
func (b *logBuffer) records(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	sc := bufio.NewScanner(strings.NewReader(b.String()))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var rec map[string]any
		require.NoError(t, json.Unmarshal(sc.Bytes(), &rec), "log line is not JSON: %s", sc.Text())
		out = append(out, rec)
	}
	require.NoError(t, sc.Err())
	return out
}

// requestRecords returns only the access-log records written by the request logger.
func (b *logBuffer) requestRecords(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, rec := range b.records(t) {
		if rec["msg"] == "request" {
			out = append(out, rec)
		}
	}
	return out
}

func newApp(t *testing.T) (*fiber.App, *logBuffer) {
	t.Helper()
	logs := &logBuffer{}
	app := api.New(api.Options{Logger: obs.NewLogger(logs, slog.LevelDebug)})
	return app, logs
}

// result is what a test needs from a response; do reads and closes the body.
type result struct {
	StatusCode int
	Header     http.Header
}

func do(t *testing.T, app *fiber.App, method, target string) (result, string) {
	t.Helper()
	resp, err := app.Test(httptest.NewRequestWithContext(t.Context(), method, target, nil))
	require.NoError(t, err)
	defer func() { require.NoError(t, resp.Body.Close()) }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return result{StatusCode: resp.StatusCode, Header: resp.Header}, string(body)
}

func TestRoutes(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		target     string
		wantStatus int
		wantBody   string // JSON, compared semantically; empty skips the check
	}{
		{"healthz", http.MethodGet, "/healthz", http.StatusOK, `{"status":"ok"}`},
		{"readyz stub", http.MethodGet, "/readyz", http.StatusOK, `{"status":"ready"}`},
		{"wrong method", http.MethodPost, "/healthz", http.StatusMethodNotAllowed, ""},
		{"unknown route", http.MethodGet, "/nope", http.StatusNotFound, `{"error":"not found"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, _ := newApp(t)
			resp, body := do(t, app, tt.method, tt.target)
			assert.Equal(t, tt.wantStatus, resp.StatusCode)
			if tt.wantBody != "" {
				assert.Contains(t, resp.Header.Get(fiber.HeaderContentType), fiber.MIMEApplicationJSON)
				assert.JSONEq(t, tt.wantBody, body)
			}
		})
	}
}

func TestPanicBecomes500(t *testing.T) {
	app, logs := newApp(t)
	app.Get("/boom", func(fiber.Ctx) error { panic("kaboom-detail") })

	resp, body := do(t, app, http.MethodGet, "/boom")

	assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
	assert.JSONEq(t, `{"error":"internal server error"}`, body)
	assert.NotContains(t, body, "kaboom-detail", "the panic must not leak to the client")

	rid := resp.Header.Get(fiber.HeaderXRequestID)
	require.NotEmpty(t, rid)
	var found bool
	for _, rec := range logs.records(t) {
		panicMsg, _ := rec["panic"].(string)
		if rec["level"] == "ERROR" && strings.Contains(panicMsg, "kaboom-detail") {
			found = true
			assert.Equal(t, rid, rec["request_id"])
			assert.NotEmpty(t, rec["stack"])
		}
	}
	assert.True(t, found, "no ERROR record with the panic: %s", logs.String())
}

func TestRequestLog(t *testing.T) {
	tests := []struct {
		name       string
		route      func(app *fiber.App)
		target     string
		wantPath   string
		wantStatus int
		wantLevel  string
	}{
		{"2xx at info", nil, "/healthz", "/healthz", http.StatusOK, "INFO"},
		{"4xx at info", nil, "/nope", "/nope", http.StatusNotFound, "INFO"},
		{
			"5xx at error",
			func(app *fiber.App) {
				app.Get("/down", func(c fiber.Ctx) error { return c.SendStatus(fiber.StatusServiceUnavailable) })
			},
			"/down", "/down", http.StatusServiceUnavailable, "ERROR",
		},
		{
			"panic logged as 500 at error",
			func(app *fiber.App) { app.Get("/boom", func(fiber.Ctx) error { panic("x") }) },
			"/boom", "/boom", http.StatusInternalServerError, "ERROR",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, logs := newApp(t)
			if tt.route != nil {
				tt.route(app)
			}
			resp, _ := do(t, app, http.MethodGet, tt.target)

			recs := logs.requestRecords(t)
			require.Len(t, recs, 1, "want exactly one request log line: %s", logs.String())
			rec := recs[0]
			assert.Equal(t, tt.wantLevel, rec["level"])
			assert.Equal(t, http.MethodGet, rec["method"])
			assert.Equal(t, tt.wantPath, rec["path"])
			assert.InDelta(t, float64(tt.wantStatus), rec["status"], 0)
			assert.Contains(t, rec, "latency_ms")
			assert.Equal(t, resp.Header.Get(fiber.HeaderXRequestID), rec["request_id"])
		})
	}
}

func TestRequestLogOmitsQueryString(t *testing.T) {
	app, logs := newApp(t)

	resp, _ := do(t, app, http.MethodGet, "/healthz?token=s3cret")

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	recs := logs.requestRecords(t)
	require.Len(t, recs, 1)
	assert.Equal(t, "/healthz", recs[0]["path"])
	assert.NotContains(t, logs.String(), "s3cret")
}

func TestRequestID(t *testing.T) {
	app, logs := newApp(t)

	resp, _ := do(t, app, http.MethodGet, "/healthz")

	rid := resp.Header.Get(fiber.HeaderXRequestID)
	require.NotEmpty(t, rid)
	recs := logs.requestRecords(t)
	require.Len(t, recs, 1)
	assert.Equal(t, rid, recs[0]["request_id"])
}
