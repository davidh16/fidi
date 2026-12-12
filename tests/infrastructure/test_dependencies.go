//go:build integration

package infrastructure

import (
	"context"
	"io"
	"path/filepath"
	"testing"

	"github.com/davidh16/coding-agent-bridge/databases"
	"github.com/davidh16/coding-agent-bridge/infra"
	"github.com/davidh16/coding-agent-bridge/logger"
	"github.com/davidh16/coding-agent-bridge/repos"
	"github.com/davidh16/coding-agent-bridge/validator"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// FakeLinearClient answers from its maps. A missing key gives an empty project UUID or LinearProjectErr.
type FakeLinearClient struct {
	ProjectUuidsByIssueUuid map[string]string
	ProjectsByReference     map[string]*infra.LinearProject
	LinearProjectErr        error
}

func (fakeLinearClient *FakeLinearClient) GetIssueProjectUuid(ctx context.Context, linearIssueUuid string) (string, error) {
	return fakeLinearClient.ProjectUuidsByIssueUuid[linearIssueUuid], nil
}

func (fakeLinearClient *FakeLinearClient) GetProject(ctx context.Context, linearProjectReference string) (*infra.LinearProject, error) {
	linearProject, found := fakeLinearClient.ProjectsByReference[linearProjectReference]
	if !found {
		return nil, fakeLinearClient.LinearProjectErr
	}

	return linearProject, nil
}

// NewTestDatabase opens a new SQLite file in a temporary folder with the production constructor.
func NewTestDatabase(t *testing.T) *gorm.DB {
	t.Helper()

	t.Setenv("DATABASE_PATH", filepath.Join(t.TempDir(), "bridge test.db"))

	database, err := databases.NewSQLiteDatabase()
	require.NoError(t, err)

	sqlDatabase, err := database.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDatabase.Close() })

	return database
}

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
		AppLogger:      &logger.Logger{Logger: zerolog.New(io.Discard)},
	}
}
