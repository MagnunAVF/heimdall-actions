package store_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/store"
)

func TestOpenPool(t *testing.T) {
	t.Run("server down is not an error", func(t *testing.T) {
		pool, err := store.OpenPool(t.Context(), "postgres://u:s3cret@127.0.0.1:1/db")
		require.NoError(t, err)
		require.NotNil(t, pool)
		t.Cleanup(pool.Close)
		assert.Error(t, pool.Ping(t.Context()), "nothing listens there")
	})

	t.Run("bad dsn", func(t *testing.T) {
		_, err := store.OpenPool(t.Context(), "postgres://u:s3cret@127.0.0.1:notaport/db")
		require.ErrorContains(t, err, "parsing dsn")
		assert.NotContains(t, err.Error(), "s3cret")
	})
}
