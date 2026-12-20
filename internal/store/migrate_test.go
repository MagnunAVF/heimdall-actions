package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
	"github.com/MagnunAVF/heimdall-actions/internal/store"
)

func TestMigrate(t *testing.T) {
	// Port 1 on loopback has nothing listening, so connecting fails fast without a real database.
	const unreachable = "postgres://127.0.0.1:1/heimdall?sslmode=disable&connect_timeout=2"

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	tests := []struct {
		name        string
		ctx         context.Context
		dsn         string
		wantErrIs   error
		wantErrText string
	}{
		{
			name:        "malformed dsn",
			ctx:         context.Background(),
			dsn:         "postgres://localhost:notaport/heimdall",
			wantErrText: "parsing dsn",
		},
		{
			name:      "database unreachable",
			ctx:       context.Background(),
			dsn:       unreachable,
			wantErrIs: errs.ErrUnavailable,
		},
		{
			name: "context already cancelled",
			ctx:  cancelled,
			dsn:  unreachable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(tt.ctx, 10*time.Second)
			defer cancel()

			start := time.Now()
			err := store.Migrate(ctx, tt.dsn)

			require.Error(t, err)
			assert.Less(t, time.Since(start), 5*time.Second, "Migrate must fail fast")
			if tt.wantErrIs != nil {
				require.ErrorIs(t, err, tt.wantErrIs)
			}
			if tt.wantErrText != "" {
				assert.Contains(t, err.Error(), tt.wantErrText)
			}
		})
	}
}
