//go:build integration

package tests

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/davidh16/fidi/bridge_data"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	"github.com/davidh16/fidi/services"
	linearAppSetupServicePackage "github.com/davidh16/fidi/services/linear_app_setup"
	"github.com/davidh16/fidi/tests/infrastructure"

	"github.com/joho/godotenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeLinearAppCredentialsChecker accepts every client ID and secret, unless credentialsErr is set.
type fakeLinearAppCredentialsChecker struct {
	credentialsErr  error
	checkedClientID string
}

func (fakeChecker *fakeLinearAppCredentialsChecker) CheckLinearAppCredentials(ctx context.Context, clientID string, clientSecret string) error {
	fakeChecker.checkedClientID = clientID

	return fakeChecker.credentialsErr
}

func newLinearAppSetupTestService(t *testing.T, fakeChecker *fakeLinearAppCredentialsChecker) (*linearAppSetupServicePackage.LinearAppSetupService, string) {
	t.Helper()

	testHomePath := t.TempDir()
	t.Setenv("HOME", testHomePath)
	t.Setenv("XDG_CONFIG_HOME", "")

	for _, linearSettingName := range []string{
		"LINEAR_CLAUDE_CLIENT_ID",
		"LINEAR_CLAUDE_CLIENT_SECRET",
		"LINEAR_CLAUDE_WEBHOOK_SECRET",
	} {
		t.Setenv(linearSettingName, "")
	}

	testDependencies := infrastructure.NewTestDependencies(t)

	linearAppSetupService := linearAppSetupServicePackage.NewLinearAppSetupService(
		testDependencies.InputValidator,
		testDependencies.AppLogger,
		fakeChecker,
	)

	bridgeSettingsFilePath, err := bridge_data.BridgeSettingsFilePath()
	require.NoError(t, err)

	return linearAppSetupService, bridgeSettingsFilePath
}

func newClaudeLinearAppInput() *linearAppSetupServicePackage.SaveLinearAppInput {
	return &linearAppSetupServicePackage.SaveLinearAppInput{
		AgentKind:     agentSessionModel.ClaudeAgentKindEnum,
		ClientID:      " client-id \n",
		ClientSecret:  "client-secret",
		WebhookSecret: "webhook-secret",
	}
}

func requireBusinessStatus(t *testing.T, err error, expectedStatus int) {
	t.Helper()

	var businessError *services.BusinessError
	require.ErrorAs(t, err, &businessError)
	assert.Equal(t, expectedStatus, businessError.Status)
}

func TestSaveLinearApp_Success_WhenLinearAcceptsCredentials(t *testing.T) {
	fakeChecker := &fakeLinearAppCredentialsChecker{}
	linearAppSetupService, bridgeSettingsFilePath := newLinearAppSetupTestService(t, fakeChecker)

	err := linearAppSetupService.SaveLinearApp(context.Background(), newClaudeLinearAppInput())

	require.NoError(t, err)
	assert.Equal(t, "client-id", fakeChecker.checkedClientID)

	savedSettingValuesByName, err := godotenv.Read(bridgeSettingsFilePath)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{
		"LINEAR_CLAUDE_CLIENT_ID":      "client-id",
		"LINEAR_CLAUDE_CLIENT_SECRET":  "client-secret",
		"LINEAR_CLAUDE_WEBHOOK_SECRET": "webhook-secret",
	}, savedSettingValuesByName)
}

func TestSaveLinearApp_Failure_WhenLinearRefusesCredentials(t *testing.T) {
	fakeChecker := &fakeLinearAppCredentialsChecker{credentialsErr: errors.New("Linear refused the token request with status 401")}
	linearAppSetupService, bridgeSettingsFilePath := newLinearAppSetupTestService(t, fakeChecker)

	err := linearAppSetupService.SaveLinearApp(context.Background(), newClaudeLinearAppInput())

	requireBusinessStatus(t, err, http.StatusBadRequest)
	assert.NoFileExists(t, bridgeSettingsFilePath)
}

func TestSaveLinearApp_Failure_WhenAppIsSetUpAlready(t *testing.T) {
	fakeChecker := &fakeLinearAppCredentialsChecker{}
	linearAppSetupService, bridgeSettingsFilePath := newLinearAppSetupTestService(t, fakeChecker)
	t.Setenv("LINEAR_CLAUDE_CLIENT_ID", "existing-client-id")

	err := linearAppSetupService.SaveLinearApp(context.Background(), newClaudeLinearAppInput())

	requireBusinessStatus(t, err, http.StatusConflict)
	assert.Empty(t, fakeChecker.checkedClientID)
	assert.NoFileExists(t, bridgeSettingsFilePath)
}

func TestSaveLinearApp_Failure_WhenWebhookSecretIsMissing(t *testing.T) {
	fakeChecker := &fakeLinearAppCredentialsChecker{}
	linearAppSetupService, _ := newLinearAppSetupTestService(t, fakeChecker)
	linearAppInput := newClaudeLinearAppInput()
	linearAppInput.WebhookSecret = "  "

	err := linearAppSetupService.SaveLinearApp(context.Background(), linearAppInput)

	requireBusinessStatus(t, err, http.StatusBadRequest)
	assert.Empty(t, fakeChecker.checkedClientID)
}

func TestIsLinearAppSetUp_Success_WhenAllThreeSettingsAreSet(t *testing.T) {
	linearAppSetupService, _ := newLinearAppSetupTestService(t, &fakeLinearAppCredentialsChecker{})

	t.Setenv("LINEAR_CLAUDE_CLIENT_ID", "client-id")
	t.Setenv("LINEAR_CLAUDE_CLIENT_SECRET", "client-secret")
	assert.False(t, linearAppSetupService.IsLinearAppSetUp(agentSessionModel.ClaudeAgentKindEnum))

	t.Setenv("LINEAR_CLAUDE_WEBHOOK_SECRET", "webhook-secret")
	assert.True(t, linearAppSetupService.IsLinearAppSetUp(agentSessionModel.ClaudeAgentKindEnum))
}
