package cache_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/cache"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
)

func TestNewClient(t *testing.T) {
	t.Run("valid url", func(t *testing.T) {
		// Nothing listens there: NewClient must not connect.
		c, err := cache.NewClient("redis://:s3cret@127.0.0.1:1/2")
		require.NoError(t, err)
		t.Cleanup(func() { _ = c.Close() })
		assert.Equal(t, "127.0.0.1:1", c.Options().Addr)
		assert.Equal(t, "s3cret", c.Options().Password)
		assert.Equal(t, 2, c.Options().DB)
	})

	invalid := map[string]string{
		"empty":        "",
		"wrong scheme": "http://:s3cret@localhost:6379",
		"bad db":       "redis://:s3cret@localhost:6379/nope",
		"unparsable":   "redis://:s3cret@local host:6379\x7f",
	}
	for name, raw := range invalid {
		t.Run(name, func(t *testing.T) {
			_, err := cache.NewClient(raw)
			require.ErrorIs(t, err, errs.ErrInvalidInput)
			assert.NotContains(t, err.Error(), "s3cret")
		})
	}
}
