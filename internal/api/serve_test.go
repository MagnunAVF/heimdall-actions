package api_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/api"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/obs"
)

// serve starts api.Serve on a loopback listener and returns the base URL, the cancel func
// that triggers shutdown, and a channel with Serve's result.
func serve(t *testing.T, app *fiber.App, timeout time.Duration) (string, context.CancelFunc, <-chan error) {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- api.Serve(ctx, app, ln, timeout) }()
	return "http://" + ln.Addr().String(), cancel, done
}

func get(ctx context.Context, url string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}

// waitServing polls /healthz until the server answers, so tests do not race the startup.
func waitServing(t *testing.T, base string) {
	t.Helper()
	require.Eventually(t, func() bool {
		code, err := get(t.Context(), base+"/healthz")
		return err == nil && code == http.StatusOK
	}, 2*time.Second, 10*time.Millisecond)
}

func quietApp() *fiber.App {
	return api.New(api.Options{Logger: obs.NewLogger(io.Discard, slog.LevelError)})
}

func TestServeShutsDownWhenIdle(t *testing.T) {
	base, cancel, done := serve(t, quietApp(), 5*time.Second)
	waitServing(t, base)

	start := time.Now()
	cancel()
	select {
	case err := <-done:
		require.NoError(t, err)
		assert.Less(t, time.Since(start), time.Second)
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not return after the context was cancelled")
	}
}

func TestServeDrainsInFlightRequest(t *testing.T) {
	app := quietApp()
	started := make(chan struct{})
	release := make(chan struct{})
	app.Get("/slow", func(c fiber.Ctx) error {
		close(started)
		<-release
		return c.SendStatus(fiber.StatusOK)
	})
	base, cancel, done := serve(t, app, 5*time.Second)
	waitServing(t, base)

	type outcome struct {
		code int
		err  error
	}
	got := make(chan outcome, 1)
	go func() {
		code, err := get(context.Background(), base+"/slow")
		got <- outcome{code, err}
	}()
	<-started

	cancel()
	select {
	case err := <-done:
		t.Fatalf("Serve returned (%v) while a request was still in flight", err)
	case <-time.After(150 * time.Millisecond):
	}
	close(release)

	res := <-got
	require.NoError(t, res.err)
	assert.Equal(t, http.StatusOK, res.code)
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not return after the in-flight request finished")
	}
}

func TestServeGivesUpAfterTimeout(t *testing.T) {
	app := quietApp()
	started := make(chan struct{})
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	app.Get("/stuck", func(c fiber.Ctx) error {
		close(started)
		<-release
		return c.SendStatus(fiber.StatusOK)
	})
	const timeout = 200 * time.Millisecond
	base, cancel, done := serve(t, app, timeout)
	waitServing(t, base)

	go func() { _, _ = get(context.Background(), base+"/stuck") }()
	<-started

	start := time.Now()
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.DeadlineExceeded)
		elapsed := time.Since(start)
		assert.GreaterOrEqual(t, elapsed, timeout*3/4)
		assert.Less(t, elapsed, 2*time.Second)
	case <-time.After(3 * time.Second):
		t.Fatal("Serve hung past its shutdown timeout")
	}
}
