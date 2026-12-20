//go:build integration

package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
	"github.com/MagnunAVF/heimdall-actions/internal/store"
)

func TestWithTxIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	s := store.New(storeTestDB(ctx, t))
	fnErr := errors.New("fn failed")

	userExists := func(t *testing.T, sub string) bool {
		t.Helper()
		_, err := s.GetUserBySub(ctx, sub)
		if errors.Is(err, errs.ErrNotFound) {
			return false
		}
		require.NoError(t, err)
		return true
	}
	upsert := func(st store.Store, sub string) error {
		_, err := st.UpsertUser(ctx, store.UpsertUserParams{Sub: sub, Username: sub})
		return err
	}

	t.Run("error rolls back", func(t *testing.T) {
		err := s.WithTx(ctx, func(tx store.Store) error {
			require.NoError(t, upsert(tx, "sub-rolled-back"))
			_, err := tx.GetUserBySub(ctx, "sub-rolled-back")
			require.NoError(t, err, "visible inside the transaction")
			return fnErr
		})
		require.ErrorIs(t, err, fnErr)
		assert.False(t, userExists(t, "sub-rolled-back"))
	})

	t.Run("nil commits", func(t *testing.T) {
		require.NoError(t, s.WithTx(ctx, func(tx store.Store) error { return upsert(tx, "sub-committed") }))
		assert.True(t, userExists(t, "sub-committed"))
	})

	t.Run("panic rolls back", func(t *testing.T) {
		require.PanicsWithValue(t, "kaboom", func() {
			_ = s.WithTx(ctx, func(tx store.Store) error {
				require.NoError(t, upsert(tx, "sub-panicked"))
				panic("kaboom")
			})
		})
		assert.False(t, userExists(t, "sub-panicked"))
	})

	t.Run("failed statement aborts and rolls back", func(t *testing.T) {
		err := s.WithTx(ctx, func(tx store.Store) error {
			require.NoError(t, upsert(tx, "sub-aborted"))
			_, err := tx.CreateProject(ctx, store.CreateProjectParams{Name: "p"}) // unknown creator
			return err
		})
		require.ErrorIs(t, err, errs.ErrNotFound)
		assert.False(t, userExists(t, "sub-aborted"))
	})

	t.Run("nested error rolls back only the savepoint", func(t *testing.T) {
		err := s.WithTx(ctx, func(tx store.Store) error {
			if err := upsert(tx, "sub-outer"); err != nil {
				return err
			}
			inner := tx.WithTx(ctx, func(tx2 store.Store) error {
				require.NoError(t, upsert(tx2, "sub-inner"))
				return fnErr
			})
			require.ErrorIs(t, inner, fnErr)
			return nil
		})
		require.NoError(t, err)
		assert.True(t, userExists(t, "sub-outer"))
		assert.False(t, userExists(t, "sub-inner"))
	})
}
