//go:build integration

package infrastructure

import (
	"context"
	"io"
	"path/filepath"
	"sync"
	"testing"

	"github.com/davidh16/fidi/databases"
	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	"github.com/davidh16/fidi/repos"
	agentRunServicePackage "github.com/davidh16/fidi/services/agent_run"
	"github.com/davidh16/fidi/validator"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type PostedLinearActivity struct {
	LinearAgentSessionUuid string
	ActivityContent        infra.LinearAgentActivityContent
}

// FakeLinearClient answers from its maps. A missing key gives an empty project UUID or LinearProjectErr.
type FakeLinearClient struct {
	ProjectUuidsByIssueUuid map[string]string
	ProjectsByReference     map[string]*infra.LinearProject
	LinearProjectErr        error
	postedActivitiesMutex   sync.Mutex
	postedActivities        []PostedLinearActivity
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

func (fakeLinearClient *FakeLinearClient) CreateAgentActivity(ctx context.Context, linearAgentSessionUuid string, activityContent *infra.LinearAgentActivityContent) error {
	fakeLinearClient.postedActivitiesMutex.Lock()
	defer fakeLinearClient.postedActivitiesMutex.Unlock()

	fakeLinearClient.postedActivities = append(fakeLinearClient.postedActivities, PostedLinearActivity{
		LinearAgentSessionUuid: linearAgentSessionUuid,
		ActivityContent:        *activityContent,
	})

	return nil
}

func (fakeLinearClient *FakeLinearClient) PostedActivities() []PostedLinearActivity {
	fakeLinearClient.postedActivitiesMutex.Lock()
	defer fakeLinearClient.postedActivitiesMutex.Unlock()

	return append([]PostedLinearActivity{}, fakeLinearClient.postedActivities...)
}

// FakeAgentRunService records each started and stopped run and runs nothing.
type FakeAgentRunService struct {
	recordedRunsMutex sync.Mutex
	startedRuns       []agentRunServicePackage.StartAgentRunInput
	stoppedRuns       []agentRunServicePackage.StopAgentRunsInput
}

func (fakeAgentRunService *FakeAgentRunService) StartAgentRun(input *agentRunServicePackage.StartAgentRunInput) error {
	fakeAgentRunService.recordedRunsMutex.Lock()
	defer fakeAgentRunService.recordedRunsMutex.Unlock()

	fakeAgentRunService.startedRuns = append(fakeAgentRunService.startedRuns, *input)

	return nil
}

func (fakeAgentRunService *FakeAgentRunService) StopAgentRuns(input *agentRunServicePackage.StopAgentRunsInput) error {
	fakeAgentRunService.recordedRunsMutex.Lock()
	defer fakeAgentRunService.recordedRunsMutex.Unlock()

	fakeAgentRunService.stoppedRuns = append(fakeAgentRunService.stoppedRuns, *input)

	return nil
}

func (fakeAgentRunService *FakeAgentRunService) HandOverIssue(input *agentRunServicePackage.HandOverIssueInput) (string, error) {
	return "", nil
}

func (fakeAgentRunService *FakeAgentRunService) ContinuePendingAgentRuns(ctx context.Context) error {
	return nil
}

func (fakeAgentRunService *FakeAgentRunService) WaitForAgentRuns(ctx context.Context) error {
	return nil
}

func (fakeAgentRunService *FakeAgentRunService) ListAgentRunStatuses(ctx context.Context) ([]agentRunServicePackage.AgentRunStatus, error) {
	return nil, nil
}

func (fakeAgentRunService *FakeAgentRunService) GetLatestAgentUsages() map[agentSessionModel.AgentKindEnum]infra.AgentUsage {
	return nil
}

func (fakeAgentRunService *FakeAgentRunService) GetContextHandoffTokens() map[agentSessionModel.AgentKindEnum]int {
	return nil
}

func (fakeAgentRunService *FakeAgentRunService) SaveContextHandoffTokens(input *agentRunServicePackage.SaveContextHandoffTokensInput) (int, error) {
	return 0, nil
}

func (fakeAgentRunService *FakeAgentRunService) StartedRuns() []agentRunServicePackage.StartAgentRunInput {
	fakeAgentRunService.recordedRunsMutex.Lock()
	defer fakeAgentRunService.recordedRunsMutex.Unlock()

	return append([]agentRunServicePackage.StartAgentRunInput{}, fakeAgentRunService.startedRuns...)
}

func (fakeAgentRunService *FakeAgentRunService) StoppedRuns() []agentRunServicePackage.StopAgentRunsInput {
	fakeAgentRunService.recordedRunsMutex.Lock()
	defer fakeAgentRunService.recordedRunsMutex.Unlock()

	return append([]agentRunServicePackage.StopAgentRunsInput{}, fakeAgentRunService.stoppedRuns...)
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
		AppLogger: &logger.Logger{
			Logger: zerolog.New(io.Discard),
		},
	}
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
