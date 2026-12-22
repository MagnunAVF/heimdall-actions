package cache

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/MagnunAVF/heimdall-actions/internal/store"
)

// Default TTLs. Roles are short because a failed invalidation leaves a removed member with
// access until the entry expires.
const (
	DefaultAllowedImagesTTL = 5 * time.Minute
	DefaultProjectRoleTTL   = time.Minute
)

// Key prefixes. Raise the version when a cached type changes shape, so old entries are ignored.
const (
	keyVersion        = "heimdall:v1"
	allowedImagesKey  = "allowed-images"
	projectRolePrefix = keyVersion + ":project-role"
)

// ImageSource is where AllowedImages reads on a miss. store.Store satisfies it.
type ImageSource interface {
	ListAllowedImages(ctx context.Context) ([]store.AllowedImage, error)
}

// RoleSource is where ProjectRoles reads on a miss. store.Store satisfies it.
type RoleSource interface {
	GetMemberRole(ctx context.Context, projectID, userID uuid.UUID) (store.ProjectRole, error)
}

// AllowedImages caches the image whitelist as one entry.
type AllowedImages struct {
	cache *Cache[[]store.AllowedImage]
	src   ImageSource
}

// NewAllowedImages returns the whitelist cache in front of src.
func NewAllowedImages(rdb redis.Cmdable, src ImageSource, log *slog.Logger, ttl time.Duration) *AllowedImages {
	return &AllowedImages{cache: New[[]store.AllowedImage](rdb, log, keyVersion, ttl), src: src}
}

// List returns the whitelist ordered by image. It is empty, never nil, when no image is allowed.
func (c *AllowedImages) List(ctx context.Context) ([]store.AllowedImage, error) {
	return c.cache.Get(ctx, allowedImagesKey, func(ctx context.Context) ([]store.AllowedImage, error) {
		images, err := c.src.ListAllowedImages(ctx)
		if images == nil {
			images = []store.AllowedImage{}
		}
		return images, err
	})
}

// Invalidate drops the cached whitelist. Call it after every change to allowed_images.
func (c *AllowedImages) Invalidate(ctx context.Context) error {
	return c.cache.Invalidate(ctx, allowedImagesKey)
}

// ProjectRoles caches one entry per project member.
type ProjectRoles struct {
	cache *Cache[store.ProjectRole]
	src   RoleSource
}

// NewProjectRoles returns the role cache in front of src.
func NewProjectRoles(rdb redis.Cmdable, src RoleSource, log *slog.Logger, ttl time.Duration) *ProjectRoles {
	return &ProjectRoles{cache: New[store.ProjectRole](rdb, log, projectRolePrefix, ttl), src: src}
}

// Get returns the user's role in the project, or errs.ErrNotFound for a non-member. Non-members
// are not cached, so a new member gets access at once.
func (c *ProjectRoles) Get(ctx context.Context, projectID, userID uuid.UUID) (store.ProjectRole, error) {
	return c.cache.Get(ctx, roleKey(projectID, userID), func(ctx context.Context) (store.ProjectRole, error) {
		return c.src.GetMemberRole(ctx, projectID, userID)
	})
}

// Invalidate drops one member's cached role. Call it after changing or removing the member.
func (c *ProjectRoles) Invalidate(ctx context.Context, projectID, userID uuid.UUID) error {
	return c.cache.Invalidate(ctx, roleKey(projectID, userID))
}

func roleKey(projectID, userID uuid.UUID) string {
	return projectID.String() + ":" + userID.String()
}
