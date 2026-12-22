package store

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// rollbackTimeout bounds a rollback, which runs even when the caller's context is done.
const rollbackTimeout = 5 * time.Second

// WithTx runs fn on a Store bound to one transaction. It commits when fn returns nil and rolls
// back when fn returns an error or panics; a panic is re-raised after the rollback. Called on
// the Store that fn receives, WithTx opens a savepoint, so an inner failure undoes only the
// inner work.
func (s *Postgres) WithTx(ctx context.Context, fn func(Store) error) (err error) {
	tx, err := s.conn.Begin(ctx)
	if err != nil {
		return mapErr("beginning transaction", err)
	}

	rollback := func() error {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
		defer cancel()
		return tx.Rollback(rctx)
	}

	defer func() {
		if p := recover(); p != nil {
			_ = rollback()
			panic(p)
		}
	}()

	if err := fn(newPostgres(tx)); err != nil {
		if rbErr := rollback(); rbErr != nil {
			return errors.Join(err, fmt.Errorf("rolling back transaction: %w", rbErr))
		}
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return mapErr("committing transaction", err)
	}
	return nil
}
