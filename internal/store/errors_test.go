package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
)

// realConnectError returns the error pgconn gives when nothing listens on the address, so the
// test sees the same *pgconn.ConnectError a lost database produces.
func realConnectError(t *testing.T) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := pgconn.Connect(ctx, "postgres://127.0.0.1:1/heimdall?sslmode=disable&connect_timeout=2")
	if conn != nil {
		_ = conn.Close(ctx)
	}
	require.Error(t, err)
	var ce *pgconn.ConnectError
	require.ErrorAs(t, err, &ce)
	return err
}

func TestMapErr(t *testing.T) {
	other := errors.New("boom")
	pgErr := func(code string) error { return &pgconn.PgError{Code: code, Message: "msg " + code} }

	tests := []struct {
		name      string
		err       error
		wantIs    error // nil: no sentinel expected
		wantPgErr bool
	}{
		{name: "no rows", err: pgx.ErrNoRows, wantIs: errs.ErrNotFound},
		{name: "unique violation", err: pgErr("23505"), wantIs: errs.ErrConflict, wantPgErr: true},
		{name: "foreign key violation", err: pgErr("23503"), wantIs: errs.ErrNotFound, wantPgErr: true},
		{name: "check violation", err: pgErr("23514"), wantIs: errs.ErrInvalidInput, wantPgErr: true},
		{name: "invalid text value", err: pgErr("22P02"), wantIs: errs.ErrInvalidInput, wantPgErr: true},
		{name: "connection failure", err: realConnectError(t), wantIs: errs.ErrUnavailable},
		{name: "other postgres error", err: pgErr("42601"), wantPgErr: true},
		{name: "other error", err: other},
	}

	sentinels := []error{errs.ErrNotFound, errs.ErrConflict, errs.ErrInvalidInput, errs.ErrUnavailable}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := mapErr("doing x", tt.err)

			require.Error(t, got)
			assert.Contains(t, got.Error(), "doing x")
			require.ErrorIs(t, got, tt.err, "original error must stay in the chain")
			for _, s := range sentinels {
				if s == tt.wantIs { //nolint:errorlint // comparing sentinel identities
					require.ErrorIs(t, got, s)
				} else {
					require.NotErrorIs(t, got, s)
				}
			}
			if tt.wantPgErr {
				var pe *pgconn.PgError
				require.ErrorAs(t, got, &pe)
			}
		})
	}

	t.Run("nil stays nil", func(t *testing.T) {
		require.NoError(t, mapErr("doing x", nil))
	})
}
