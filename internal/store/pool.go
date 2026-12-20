package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
)

// NewPool parses dsn, opens a pgx connection pool and checks that the database answers. Pool
// sizing comes from the DSN (pool_max_conns and friends). The caller closes the pool.
func NewPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parsing dsn: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("creating pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connecting to postgres: %w: %w", errs.ErrUnavailable, err)
	}
	return pool, nil
}
