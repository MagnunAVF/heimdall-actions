package store

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MagnunAVF/heimdall-actions/internal/store/db"
)

// Models and parameters are the sqlc types, re-exported so callers never import
// internal/store/db.
type (
	User                   = db.User
	Project                = db.Project
	ProjectMember          = db.ProjectMember
	ProjectRole            = db.ProjectRole
	AllowedImage           = db.AllowedImage
	Execution              = db.Execution
	ExecutionStatus        = db.ExecutionStatus
	UpsertUserParams       = db.UpsertUserParams
	CreateProjectParams    = db.CreateProjectParams
	AddProjectMemberParams = db.AddProjectMemberParams
	CreateExecutionParams  = db.CreateExecutionParams
)

// Enum values, re-exported with the types.
const (
	ProjectRoleOwner     = db.ProjectRoleOwner
	ProjectRoleDeveloper = db.ProjectRoleDeveloper
	ProjectRoleViewer    = db.ProjectRoleViewer

	ExecutionStatusPending   = db.ExecutionStatusPending
	ExecutionStatusRunning   = db.ExecutionStatusRunning
	ExecutionStatusSucceeded = db.ExecutionStatusSucceeded
	ExecutionStatusFailed    = db.ExecutionStatusFailed
)

// Store is the data access other packages depend on. Errors wrap the errs sentinels:
// ErrNotFound for a missing row (or a missing referenced row), ErrConflict for a duplicate,
// ErrInvalidInput for a value the schema rejects and ErrUnavailable when PostgreSQL cannot be
// reached.
type Store interface {
	// UpsertUser creates the user for a Keycloak sub, or refreshes its username and email.
	UpsertUser(ctx context.Context, p UpsertUserParams) (User, error)
	GetUser(ctx context.Context, id uuid.UUID) (User, error)
	GetUserBySub(ctx context.Context, sub string) (User, error)
	CreateProject(ctx context.Context, p CreateProjectParams) (Project, error)
	GetProject(ctx context.Context, id uuid.UUID) (Project, error)
	AddProjectMember(ctx context.Context, p AddProjectMemberParams) (ProjectMember, error)
	// GetMemberRole returns ErrNotFound when the user is not a member of the project.
	GetMemberRole(ctx context.Context, projectID, userID uuid.UUID) (ProjectRole, error)
	// ListAllowedImages returns the image whitelist ordered by image.
	ListAllowedImages(ctx context.Context) ([]AllowedImage, error)
	CreateExecution(ctx context.Context, p CreateExecutionParams) (Execution, error)
	GetExecution(ctx context.Context, id uuid.UUID) (Execution, error)
	// WithTx runs fn on a Store bound to one transaction: commit when fn returns nil, rollback
	// when it returns an error or panics. Nested calls use savepoints.
	WithTx(ctx context.Context, fn func(Store) error) error
}

// conn is what Postgres runs on: a pool, or a transaction inside WithTx.
type conn interface {
	db.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Postgres implements Store with the sqlc queries.
type Postgres struct {
	conn conn
	q    *db.Queries
}

var _ Store = (*Postgres)(nil)

// New returns a Store on pool. The caller owns and closes the pool.
func New(pool *pgxpool.Pool) *Postgres {
	return newPostgres(pool)
}

func newPostgres(c conn) *Postgres {
	return &Postgres{conn: c, q: db.New(c)}
}

func (s *Postgres) UpsertUser(ctx context.Context, p UpsertUserParams) (User, error) {
	u, err := s.q.UpsertUser(ctx, p)
	return u, mapErr("upserting user", err)
}

func (s *Postgres) GetUser(ctx context.Context, id uuid.UUID) (User, error) {
	u, err := s.q.GetUser(ctx, id)
	return u, mapErr("getting user", err)
}

func (s *Postgres) GetUserBySub(ctx context.Context, sub string) (User, error) {
	u, err := s.q.GetUserBySub(ctx, sub)
	return u, mapErr("getting user by sub", err)
}

func (s *Postgres) CreateProject(ctx context.Context, p CreateProjectParams) (Project, error) {
	pr, err := s.q.CreateProject(ctx, p)
	return pr, mapErr("creating project", err)
}

func (s *Postgres) GetProject(ctx context.Context, id uuid.UUID) (Project, error) {
	pr, err := s.q.GetProject(ctx, id)
	return pr, mapErr("getting project", err)
}

func (s *Postgres) AddProjectMember(ctx context.Context, p AddProjectMemberParams) (ProjectMember, error) {
	m, err := s.q.AddProjectMember(ctx, p)
	return m, mapErr("adding project member", err)
}

func (s *Postgres) GetMemberRole(ctx context.Context, projectID, userID uuid.UUID) (ProjectRole, error) {
	r, err := s.q.GetMemberRole(ctx, db.GetMemberRoleParams{ProjectID: projectID, UserID: userID})
	return r, mapErr("getting member role", err)
}

func (s *Postgres) ListAllowedImages(ctx context.Context) ([]AllowedImage, error) {
	imgs, err := s.q.ListAllowedImages(ctx)
	return imgs, mapErr("listing allowed images", err)
}

func (s *Postgres) CreateExecution(ctx context.Context, p CreateExecutionParams) (Execution, error) {
	e, err := s.q.CreateExecution(ctx, p)
	return e, mapErr("creating execution", err)
}

func (s *Postgres) GetExecution(ctx context.Context, id uuid.UUID) (Execution, error) {
	e, err := s.q.GetExecution(ctx, id)
	return e, mapErr("getting execution", err)
}
