//go:build integration

package infrastructure

import (
	"io"
	"path/filepath"
	"testing"

	"github.com/davidh16/fidi/databases"
	"github.com/davidh16/fidi/logger"
	"github.com/davidh16/fidi/repos"
	"github.com/davidh16/fidi/validator"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type TestDependencies struct {
	Database       *gorm.DB
	CentralRepo    *repos.CentralRepo
	InputValidator *validator.Validator
	AppLogger      *logger.Logger
}

func NewTestDependencies(t *testing.T) *TestDependencies {
	t.Helper()

	database := NewTestDatabase(t)

	inputValidator, err := validator.NewValidator()
	require.NoError(t, err)

	return &TestDependencies{
		Database:       database,
		CentralRepo:    repos.NewCentralRepo(database),
		InputValidator: inputValidator,
		AppLogger: &logger.Logger{
			Logger: zerolog.New(io.Discard),
		},
	}
}

// NewTestDatabase opens a new SQLite file in a temporary folder with the production constructor.
func NewTestDatabase(t *testing.T) *gorm.DB {
	t.Helper()

	t.Setenv("DATABASE_PATH", filepath.Join(t.TempDir(), "bridge test.db"))

	database, err := databases.NewSqliteDatabase()
	require.NoError(t, err)

	sqlDatabase, err := database.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDatabase.Close() })

	return database
}
