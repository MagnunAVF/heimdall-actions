package cache

import (
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
)

// opTimeout bounds each dial, read and write. Redis only speeds reads up, so when it is down a
// request must reach the source quickly.
const opTimeout = 500 * time.Millisecond

// NewClient builds a client from redisURL (redis://[:password@]host:port[/db]). It does not
// connect, so callers can start while Redis is down. Timeouts set in the URL's query win over
// the defaults. The caller closes the client.
func NewClient(redisURL string) (*redis.Client, error) {
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		// The cause can repeat the URL, password included, so it is left out.
		return nil, fmt.Errorf("parsing redis url: %w: want redis://[:password@]host:port[/db]", errs.ErrInvalidInput)
	}
	if opts.DialTimeout == 0 {
		opts.DialTimeout = opTimeout
	}
	if opts.ReadTimeout == 0 {
		opts.ReadTimeout = opTimeout
	}
	if opts.WriteTimeout == 0 {
		opts.WriteTimeout = opTimeout
	}
	if opts.MaxRetries == 0 {
		opts.MaxRetries = 1
	}
	opts.DialerRetries = 1
	opts.ContextTimeoutEnabled = true
	return redis.NewClient(opts), nil
}
