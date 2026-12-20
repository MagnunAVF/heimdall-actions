package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/platform/config"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
)

// syncBuffer collects run's log output; run writes from its own goroutine.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// record returns the first JSON log record with the given msg, if any.
func (b *syncBuffer) record(msg string) (map[string]any, bool) {
	sc := bufio.NewScanner(strings.NewReader(b.String()))
	for sc.Scan() {
		var rec map[string]any
		if json.Unmarshal(sc.Bytes(), &rec) == nil && rec["msg"] == msg {
			return rec, true
		}
	}
	return nil, false
}

func env(vars map[string]string) config.LookupFunc {
	return func(key string) (string, bool) {
		v, ok := vars[key]
		return v, ok
	}
}

func TestRunRejectsBadConfig(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		vars    map[string]string
		wantMsg string // substring of the error; empty means any error
		wantIs  error
	}{
		{"bad log level", []string{"-addr", "127.0.0.1:0"}, map[string]string{"HEIMDALL_LOG_LEVEL": "loud"}, "HEIMDALL_LOG_LEVEL", errs.ErrInvalidInput},
		{"bad shutdown timeout", []string{"-addr", "127.0.0.1:0"}, map[string]string{"HEIMDALL_SHUTDOWN_TIMEOUT": "soon"}, "HEIMDALL_SHUTDOWN_TIMEOUT", errs.ErrInvalidInput},
		{"unknown flag", []string{"-nope"}, nil, "nope", nil},
		{"unlistenable address", []string{"-addr", "not-an-address"}, nil, "not-an-address", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// A deadline keeps a wrongly started server from hanging the test.
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			logs := &syncBuffer{}

			err := run(ctx, tt.args, env(tt.vars), logs)

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantMsg)
			if tt.wantIs != nil {
				require.ErrorIs(t, err, tt.wantIs)
			}
			_, listened := logs.record("listening")
			assert.False(t, listened, "run must fail before serving: %s", logs.String())
		})
	}
}

func TestRunServesAndShutsDown(t *testing.T) {
	tests := []struct {
		name string
		args []string
		vars map[string]string
	}{
		{"address from flag", []string{"-addr", "127.0.0.1:0"}, nil},
		{"address from env", nil, map[string]string{"HEIMDALL_API_ADDR": "127.0.0.1:0"}},
		{"flag wins over env", []string{"-addr", "127.0.0.1:0"}, map[string]string{"HEIMDALL_API_ADDR": "not-an-address"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			logs := &syncBuffer{}
			done := make(chan error, 1)
			go func() { done <- run(ctx, tt.args, env(tt.vars), logs) }()

			var addr string
			require.Eventually(t, func() bool {
				rec, ok := logs.record("listening")
				if ok {
					addr, _ = rec["addr"].(string)
				}
				return addr != ""
			}, 2*time.Second, 10*time.Millisecond, "no listening record: %s", logs.String())

			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/healthz", nil)
			require.NoError(t, err)
			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			_, _ = io.Copy(io.Discard, resp.Body)
			require.NoError(t, resp.Body.Close())
			assert.Equal(t, http.StatusOK, resp.StatusCode)

			start := time.Now()
			cancel()
			select {
			case err := <-done:
				require.NoError(t, err)
				assert.Less(t, time.Since(start), 5*time.Second)
			case <-time.After(6 * time.Second):
				t.Fatal("run did not return within 5s of the shutdown signal")
			}
			_, ok := logs.record("shutdown complete")
			assert.True(t, ok, "no shutdown complete record: %s", logs.String())
		})
	}
}
