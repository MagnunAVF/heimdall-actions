package store

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
)

// PostgreSQL error codes that map to sentinel errors.
const (
	codeUniqueViolation     = "23505"
	codeForeignKeyViolation = "23503"
	codeCheckViolation      = "23514"
	codeInvalidTextValue    = "22P02"
)

// mapErr wraps err with op and, when the cause is known, with the matching errs sentinel. The
// original error stays in the chain, so callers can still reach *pgconn.PgError.
func mapErr(op string, err error) error {
	if err == nil {
		return nil
	}
	if sentinel := sentinelFor(err); sentinel != nil {
		return fmt.Errorf("%s: %w: %w", op, sentinel, err)
	}
	return fmt.Errorf("%s: %w", op, err)
}

func sentinelFor(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return errs.ErrNotFound
	}
	var connErr *pgconn.ConnectError
	if errors.As(err, &connErr) {
		return errs.ErrUnavailable
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case codeUniqueViolation:
			return errs.ErrConflict
		case codeForeignKeyViolation:
			// The row the statement refers to (a user, project or pipeline) does not exist.
			return errs.ErrNotFound
		case codeCheckViolation, codeInvalidTextValue:
			return errs.ErrInvalidInput
		}
	}
	return nil
}
