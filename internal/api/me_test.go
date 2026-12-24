package api_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/api"
	"github.com/MagnunAVF/heimdall-actions/internal/api/auth"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/errs"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/obs"
	"github.com/MagnunAVF/heimdall-actions/internal/store"
)

// fakeStore records upserts and returns the row PostgreSQL would. Any other Store method panics.
type fakeStore struct {
	store.Store
	upserts []store.UpsertUserParams
	err     error
}

var (
	fakeUserID  = uuid.MustParse("0b7f4c1e-6f0a-4c59-9d3e-0a6d5b1f2c33")
	fakeCreated = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	fakeUpdated = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
)

func (f *fakeStore) UpsertUser(_ context.Context, p store.UpsertUserParams) (store.User, error) {
	f.upserts = append(f.upserts, p)
	if f.err != nil {
		return store.User{}, f.err
	}
	return store.User{
		ID: fakeUserID, Sub: p.Sub, Username: p.Username, Email: p.Email,
		CreatedAt: fakeCreated, UpdatedAt: fakeUpdated,
	}, nil
}

func getMe(t *testing.T, st store.Store, claims auth.Claims) (result, string) {
	t.Helper()
	app := api.New(api.Options{
		Logger:   obs.NewLogger(io.Discard, slog.LevelError),
		Verifier: stubVerifier{claims: claims},
		Store:    st,
	})
	return doAuth(t, app, "/api/v1/me", "Bearer x.y.z")
}

func TestMeStoresTheUser(t *testing.T) {
	mail := "alice@example.test"
	tests := []struct {
		name     string
		claims   auth.Claims
		want     store.UpsertUserParams
		wantJSON string // username and email
	}{
		{
			"full profile", auth.Claims{Subject: "sub-1", PreferredUsername: "alice", Email: mail},
			store.UpsertUserParams{Sub: "sub-1", Username: "alice", Email: &mail},
			`"username":"alice","email":"alice@example.test"`,
		},
		{
			"no email", auth.Claims{Subject: "sub-1", PreferredUsername: "alice"},
			store.UpsertUserParams{Sub: "sub-1", Username: "alice"},
			`"username":"alice","email":null`,
		},
		{
			"no username falls back to sub", auth.Claims{Subject: "sub-1"},
			store.UpsertUserParams{Sub: "sub-1", Username: "sub-1"},
			`"username":"sub-1","email":null`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := &fakeStore{}
			resp, body := getMe(t, st, tt.claims)
			require.Equal(t, http.StatusOK, resp.StatusCode, body)
			assert.Equal(t, []store.UpsertUserParams{tt.want}, st.upserts)
			assert.JSONEq(t, fmt.Sprintf(
				`{"id":%q,"sub":"sub-1",%s,"created_at":"2026-12-01T10:00:00Z","updated_at":"2026-12-02T10:00:00Z"}`,
				fakeUserID, tt.wantJSON), body)
		})
	}
}

func TestMeStoreErrors(t *testing.T) {
	unavailable := `{"error":"service unavailable"}`
	tests := []struct {
		name       string
		store      store.Store
		wantStatus int
		wantBody   string
	}{
		{"unreachable", &fakeStore{err: fmt.Errorf("upserting user: %w", errs.ErrUnavailable)}, http.StatusServiceUnavailable, unavailable},
		{"no store configured", nil, http.StatusServiceUnavailable, unavailable},
		{"other error", &fakeStore{err: errors.New("detail-from-postgres")}, http.StatusInternalServerError, `{"error":"internal server error"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, body := getMe(t, tt.store, auth.Claims{Subject: "sub-1"})
			assert.Equal(t, tt.wantStatus, resp.StatusCode)
			assert.JSONEq(t, tt.wantBody, body)
		})
	}
}

func TestMeRejectedTokenNeverReachesTheStore(t *testing.T) {
	f := newAuthApp(t)
	resp, body := doAuth(t, f.app, "/api/v1/me", "Bearer abc")
	requireRejected(t, resp, body)
	assert.Empty(t, f.store.upserts)
}
