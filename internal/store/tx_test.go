package store

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/store/db"
)

// fakeTx records Commit and Rollback. Any other pgx.Tx method panics (nil embedded interface),
// which is fine: WithTx itself calls only these two.
type fakeTx struct {
	pgx.Tx
	commitErr  error
	commits    int
	rollbacks  int
	rollbackOK bool // rollback context was still usable
}

func (f *fakeTx) Commit(context.Context) error { f.commits++; return f.commitErr }

func (f *fakeTx) Rollback(ctx context.Context) error {
	f.rollbacks++
	f.rollbackOK = ctx.Err() == nil
	return nil
}

// fakeConn hands out tx from Begin, or beginErr.
type fakeConn struct {
	db.DBTX
	tx       *fakeTx
	beginErr error
}

func (f *fakeConn) Begin(context.Context) (pgx.Tx, error) {
	if f.beginErr != nil {
		return nil, f.beginErr
	}
	return f.tx, nil
}

func TestWithTx(t *testing.T) {
	fnErr := errors.New("fn failed")
	commitErr := errors.New("commit failed")
	beginErr := errors.New("begin failed")

	tests := []struct {
		name          string
		conn          *fakeConn
		fn            func(Store) error
		wantErrIs     error
		wantPanic     any
		wantCalled    bool
		wantCommits   int
		wantRollbacks int
	}{
		{
			name:        "fn returns nil: commit",
			conn:        &fakeConn{tx: &fakeTx{}},
			fn:          func(Store) error { return nil },
			wantCalled:  true,
			wantCommits: 1,
		},
		{
			name:          "fn returns an error: rollback",
			conn:          &fakeConn{tx: &fakeTx{}},
			fn:            func(Store) error { return fnErr },
			wantErrIs:     fnErr,
			wantCalled:    true,
			wantRollbacks: 1,
		},
		{
			name:          "fn panics: rollback and re-panic",
			conn:          &fakeConn{tx: &fakeTx{}},
			fn:            func(Store) error { panic("kaboom") },
			wantPanic:     "kaboom",
			wantCalled:    true,
			wantRollbacks: 1,
		},
		{
			name:      "begin fails: fn not called",
			conn:      &fakeConn{beginErr: beginErr},
			fn:        func(Store) error { return nil },
			wantErrIs: beginErr,
		},
		{
			name:        "commit fails: error returned",
			conn:        &fakeConn{tx: &fakeTx{commitErr: commitErr}},
			fn:          func(Store) error { return nil },
			wantErrIs:   commitErr,
			wantCalled:  true,
			wantCommits: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newPostgres(tt.conn)
			called := false
			fn := func(txs Store) error {
				called = true
				require.NotNil(t, txs)
				assert.NotSame(t, s, txs, "fn must get a Store bound to the transaction")
				return tt.fn(txs)
			}

			var err error
			run := func() { err = s.WithTx(context.Background(), fn) }
			if tt.wantPanic != nil {
				require.PanicsWithValue(t, tt.wantPanic, run)
			} else {
				require.NotPanics(t, run)
			}

			assert.Equal(t, tt.wantCalled, called)
			if tt.wantErrIs != nil {
				require.ErrorIs(t, err, tt.wantErrIs)
			} else if tt.wantPanic == nil {
				require.NoError(t, err)
			}
			if tt.conn.tx != nil {
				assert.Equal(t, tt.wantCommits, tt.conn.tx.commits, "commits")
				assert.Equal(t, tt.wantRollbacks, tt.conn.tx.rollbacks, "rollbacks")
				if tt.wantRollbacks > 0 {
					assert.True(t, tt.conn.tx.rollbackOK)
				}
			}
		})
	}

	t.Run("rollback still runs when ctx is cancelled", func(t *testing.T) {
		tx := &fakeTx{}
		s := newPostgres(&fakeConn{tx: tx})
		ctx, cancel := context.WithCancel(context.Background())
		err := s.WithTx(ctx, func(Store) error { cancel(); return fnErr })
		require.ErrorIs(t, err, fnErr)
		assert.Equal(t, 1, tx.rollbacks)
		assert.True(t, tx.rollbackOK, "rollback must not use the cancelled context")
	})
}
