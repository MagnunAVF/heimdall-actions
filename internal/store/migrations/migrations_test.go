package migrations_test

import (
	"io/fs"
	"regexp"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MagnunAVF/heimdall-actions/internal/store/migrations"
)

var fileName = regexp.MustCompile(`^(\d{5})_[a-z0-9_]+\.sql$`)

func TestMigrationFiles(t *testing.T) {
	entries, err := fs.ReadDir(migrations.FS, ".")
	require.NoError(t, err)
	require.NotEmpty(t, entries, "no embedded migrations")

	for i, e := range entries {
		t.Run(e.Name(), func(t *testing.T) {
			m := fileName.FindStringSubmatch(e.Name())
			require.NotNil(t, m, "want NNNNN_<slug>.sql")

			version, err := strconv.Atoi(m[1])
			require.NoError(t, err)
			assert.Equal(t, i+1, version, "versions must run 1..n without gaps")

			body, err := fs.ReadFile(migrations.FS, e.Name())
			require.NoError(t, err)
			assert.Contains(t, string(body), "-- +goose Up")
			assert.Contains(t, string(body), "-- +goose Down")
		})
	}
}
