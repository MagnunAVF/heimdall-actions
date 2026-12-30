package cache_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/cache"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
	"github.com/MagnunAVF/heimdall-actions/internal/store"
)

// The Store must satisfy both sources.
var (
	_ cache.ImageSource = store.Store(nil)
	_ cache.RoleSource  = store.Store(nil)
)

type fakeImages struct {
	calls  int
	images []store.AllowedImage
}

func (f *fakeImages) ListAllowedImages(context.Context) ([]store.AllowedImage, error) {
	f.calls++
	return f.images, nil
}

type member struct{ project, user uuid.UUID }

type fakeRoles struct {
	calls int
	roles map[member]store.ProjectRole
}

func (f *fakeRoles) GetMemberRole(_ context.Context, projectID, userID uuid.UUID) (store.ProjectRole, error) {
	f.calls++
	r, ok := f.roles[member{projectID, userID}]
	if !ok {
		return "", errs.ErrNotFound
	}
	return r, nil
}

func TestAllowedImages(t *testing.T) {
	images := []store.AllowedImage{
		{ID: uuid.New(), Image: "alpine:3.20", Description: "small", CreatedAt: time.Date(2026, 12, 1, 10, 0, 0, 123456000, time.UTC)},
		{ID: uuid.New(), Image: "golang:1.27", CreatedAt: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)},
	}

	t.Run("miss, hit and invalidate", func(t *testing.T) {
		mr, rdb := newRedis(t)
		log, _ := newLogger()
		src := &fakeImages{images: images}
		c := cache.NewAllowedImages(rdb, src, log, testTTL)
		for range 2 {
			got, err := c.List(t.Context())
			require.NoError(t, err)
			assert.Equal(t, images, got)
		}
		assert.Equal(t, 1, src.calls)
		assert.Equal(t, testTTL, mr.TTL("heimdall:v1:allowed-images"))

		src.images = images[:1]
		require.NoError(t, c.Invalidate(t.Context()))
		got, err := c.List(t.Context())
		require.NoError(t, err)
		assert.Equal(t, images[:1], got)
	})

	t.Run("empty whitelist is cached as an empty list", func(t *testing.T) {
		mr, rdb := newRedis(t)
		log, _ := newLogger()
		src := &fakeImages{} // nil, as sqlc returns for no rows
		c := cache.NewAllowedImages(rdb, src, log, testTTL)
		for range 2 {
			got, err := c.List(t.Context())
			require.NoError(t, err)
			assert.NotNil(t, got)
			assert.Empty(t, got)
		}
		assert.Equal(t, 1, src.calls)
		raw, err := mr.Get("heimdall:v1:allowed-images")
		require.NoError(t, err)
		assert.Equal(t, "[]", raw)
	})

	t.Run("stored null is read again from the source", func(t *testing.T) {
		mr, rdb := newRedis(t)
		log, _ := newLogger()
		src := &fakeImages{} // no images, so the answer must still not be nil
		require.NoError(t, mr.Set("heimdall:v1:allowed-images", "null"))
		got, err := cache.NewAllowedImages(rdb, src, log, testTTL).List(t.Context())
		require.NoError(t, err)
		assert.NotNil(t, got)
		assert.Equal(t, 1, src.calls)
	})
}

func TestProjectRoles(t *testing.T) {
	p1, p2, alice, bob := uuid.New(), uuid.New(), uuid.New(), uuid.New()

	t.Run("miss, hit and invalidate touch one member only", func(t *testing.T) {
		mr, rdb := newRedis(t)
		log, _ := newLogger()
		src := &fakeRoles{roles: map[member]store.ProjectRole{
			{p1, alice}: store.ProjectRoleOwner,
			{p1, bob}:   store.ProjectRoleViewer,
			{p2, alice}: store.ProjectRoleDeveloper,
		}}
		c := cache.NewProjectRoles(rdb, src, log, testTTL)
		readAll := func() {
			t.Helper()
			for m, want := range src.roles {
				got, err := c.Get(t.Context(), m.project, m.user)
				require.NoError(t, err)
				assert.Equal(t, want, got)
			}
		}
		readAll()
		readAll()
		assert.Equal(t, 3, src.calls)
		assert.Equal(t, testTTL, mr.TTL("heimdall:v1:project-role:"+p1.String()+":"+alice.String()))

		src.roles[member{p1, alice}] = store.ProjectRoleViewer
		require.NoError(t, c.Invalidate(t.Context(), p1, alice))
		readAll()
		assert.Equal(t, 4, src.calls, "only the invalidated member is read again")
	})

	t.Run("stored null is not a role", func(t *testing.T) {
		mr, rdb := newRedis(t)
		log, _ := newLogger()
		src := &fakeRoles{roles: map[member]store.ProjectRole{{p1, alice}: store.ProjectRoleOwner}}
		c := cache.NewProjectRoles(rdb, src, log, testTTL)
		for _, user := range []uuid.UUID{alice, bob} {
			require.NoError(t, mr.Set("heimdall:v1:project-role:"+p1.String()+":"+user.String(), "null"))
		}
		got, err := c.Get(t.Context(), p1, alice)
		require.NoError(t, err)
		assert.Equal(t, store.ProjectRoleOwner, got)
		_, err = c.Get(t.Context(), p1, bob)
		require.ErrorIs(t, err, errs.ErrNotFound)
	})

	t.Run("not a member is not cached", func(t *testing.T) {
		mr, rdb := newRedis(t)
		log, _ := newLogger()
		src := &fakeRoles{roles: map[member]store.ProjectRole{}}
		c := cache.NewProjectRoles(rdb, src, log, testTTL)
		_, err := c.Get(t.Context(), p1, bob)
		require.ErrorIs(t, err, errs.ErrNotFound)
		assert.Empty(t, mr.Keys())

		src.roles[member{p1, bob}] = store.ProjectRoleViewer
		got, err := c.Get(t.Context(), p1, bob)
		require.NoError(t, err, "a new member gets access at once")
		assert.Equal(t, store.ProjectRoleViewer, got)
	})
}
