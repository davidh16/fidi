//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidh16/fidi/bridge_data"
	"github.com/davidh16/fidi/infra"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	"github.com/davidh16/fidi/services"
	githubAppSetupServicePackage "github.com/davidh16/fidi/services/github_app_setup"
	"github.com/davidh16/fidi/tests/infrastructure"

	"github.com/joho/godotenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeGithubAppManifestClient struct {
	createdGithubApp *infra.CreatedGithubApp
	conversionErr    error
	lastManifestCode string
}

func (fakeClient *fakeGithubAppManifestClient) ConvertGithubAppManifestCode(ctx context.Context, manifestCode string) (*infra.CreatedGithubApp, error) {
	fakeClient.lastManifestCode = manifestCode

	return fakeClient.createdGithubApp, fakeClient.conversionErr
}

// newGithubAppSetupTestService gives the service a fresh home folder, so the data folder is empty.
func newGithubAppSetupTestService(t *testing.T, fakeClient *fakeGithubAppManifestClient) (*githubAppSetupServicePackage.GithubAppSetupService, string) {
	t.Helper()

	testHomePath := t.TempDir()
	t.Setenv("HOME", testHomePath)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("GITHUB_CLAUDE_APP_ID", "")
	t.Setenv("GITHUB_CLAUDE_APP_PRIVATE_KEY_PATH", "")
	t.Setenv("GITHUB_WEBHOOK_SECRET", "")
	t.Setenv("SERVER_BIND_PORT", "")

	testDependencies := infrastructure.NewTestDependencies(t)

	githubAppSetupService := githubAppSetupServicePackage.NewGithubAppSetupService(
		testDependencies.InputValidator,
		testDependencies.AppLogger,
		fakeClient,
	)

	bridgeDataFolderPath, err := bridge_data.BridgeDataFolderPath()
	require.NoError(t, err)

	return githubAppSetupService, bridgeDataFolderPath
}

func setupStateOfPageURL(t *testing.T, setupPageURL string) string {
	t.Helper()

	require.True(t, strings.HasPrefix(setupPageURL, "http://127.0.0.1:8080/setup/github-app/"))

	return strings.TrimPrefix(setupPageURL, "http://127.0.0.1:8080/setup/github-app/")
}

func TestGithubAppSetup_Success_WhenAppIsCreated(t *testing.T) {
	fakeClient := &fakeGithubAppManifestClient{
		createdGithubApp: &infra.CreatedGithubApp{
			Id:            123,
			Slug:          "claude-agent-3f9a1c",
			PrivateKeyPEM: "-----BEGIN RSA PRIVATE KEY-----\ntest\n-----END RSA PRIVATE KEY-----\n",
		},
	}
	githubAppSetupService, dataFolderPath := newGithubAppSetupTestService(t, fakeClient)
	ctx := context.Background()

	startSetupOutput, err := githubAppSetupService.StartGithubAppSetup(ctx, &githubAppSetupServicePackage.StartGithubAppSetupInput{
		AgentKind: agentSessionModel.ClaudeAgentKindEnum,
	})
	require.NoError(t, err)

	setupState := setupStateOfPageURL(t, startSetupOutput.SetupPageURL)

	manifestForm, err := githubAppSetupService.GetGithubAppManifestForm(ctx, &githubAppSetupServicePackage.GetGithubAppManifestFormInput{
		SetupState: setupState,
	})
	require.NoError(t, err)

	assert.Equal(t, "https://github.com/settings/apps/new?state="+url.QueryEscape(setupState), manifestForm.GithubFormURL)

	var githubAppManifest map[string]any
	require.NoError(t, json.Unmarshal([]byte(manifestForm.ManifestJSON), &githubAppManifest))

	assert.Equal(t, "http://127.0.0.1:8080/setup/github-app/callback", githubAppManifest["redirect_url"])
	assert.Equal(t, false, githubAppManifest["public"])
	assert.Equal(t, map[string]any{
		"contents":         "write",
		"pull_requests":    "write",
		"repository_hooks": "write",
		"metadata":         "read",
	}, githubAppManifest["default_permissions"])
	assert.Regexp(t, `^Claude agent [0-9a-f]{6}$`, githubAppManifest["name"])

	finishSetupOutput, err := githubAppSetupService.FinishGithubAppSetup(ctx, &githubAppSetupServicePackage.FinishGithubAppSetupInput{
		SetupState:   setupState,
		ManifestCode: "one-time-code",
	})
	require.NoError(t, err)

	assert.Equal(t, "https://github.com/apps/claude-agent-3f9a1c/installations/new", finishSetupOutput.InstallationURL)
	assert.Equal(t, "one-time-code", fakeClient.lastManifestCode)

	githubAppSetupResult := <-startSetupOutput.GithubAppSetupResult
	require.NoError(t, githubAppSetupResult.Err)
	assert.Equal(t, "claude-agent-3f9a1c", githubAppSetupResult.AppSlug)

	privateKeyPath := filepath.Join(dataFolderPath, "github-apps/claude.pem")
	privateKeyInfo, err := os.Stat(privateKeyPath)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), privateKeyInfo.Mode().Perm())

	savedSettingValuesByName, err := godotenv.Read(filepath.Join(dataFolderPath, "settings.env"))
	require.NoError(t, err)

	assert.Equal(t, "123", savedSettingValuesByName["GITHUB_CLAUDE_APP_ID"])
	assert.Regexp(t, `^[0-9a-f]{64}$`, savedSettingValuesByName["GITHUB_WEBHOOK_SECRET"])
}

func TestGithubAppSetup_Failure_WhenStateIsUnknownOrUsed(t *testing.T) {
	fakeClient := &fakeGithubAppManifestClient{
		createdGithubApp: &infra.CreatedGithubApp{
			Id:   123,
			Slug: "claude-agent-3f9a1c",
		},
	}
	githubAppSetupService, _ := newGithubAppSetupTestService(t, fakeClient)
	ctx := context.Background()

	startSetupOutput, err := githubAppSetupService.StartGithubAppSetup(ctx, &githubAppSetupServicePackage.StartGithubAppSetupInput{
		AgentKind: agentSessionModel.ClaudeAgentKindEnum,
	})
	require.NoError(t, err)

	setupState := setupStateOfPageURL(t, startSetupOutput.SetupPageURL)

	_, err = githubAppSetupService.FinishGithubAppSetup(ctx, &githubAppSetupServicePackage.FinishGithubAppSetupInput{
		SetupState:   "wrong-state",
		ManifestCode: "one-time-code",
	})
	requireBusinessStatus(t, err, http.StatusNotFound)
	assert.Empty(t, fakeClient.lastManifestCode)

	_, err = githubAppSetupService.FinishGithubAppSetup(ctx, &githubAppSetupServicePackage.FinishGithubAppSetupInput{
		SetupState:   setupState,
		ManifestCode: "one-time-code",
	})
	require.NoError(t, err)

	_, err = githubAppSetupService.FinishGithubAppSetup(ctx, &githubAppSetupServicePackage.FinishGithubAppSetupInput{
		SetupState:   setupState,
		ManifestCode: "one-time-code",
	})
	requireBusinessStatus(t, err, http.StatusNotFound)
}

func TestGithubAppSetup_Failure_WhenGithubRefusesCode(t *testing.T) {
	fakeClient := &fakeGithubAppManifestClient{conversionErr: errors.New("GitHub answered 404")}
	githubAppSetupService, dataFolderPath := newGithubAppSetupTestService(t, fakeClient)
	ctx := context.Background()

	startSetupOutput, err := githubAppSetupService.StartGithubAppSetup(ctx, &githubAppSetupServicePackage.StartGithubAppSetupInput{
		AgentKind: agentSessionModel.ClaudeAgentKindEnum,
	})
	require.NoError(t, err)

	_, err = githubAppSetupService.FinishGithubAppSetup(ctx, &githubAppSetupServicePackage.FinishGithubAppSetupInput{
		SetupState:   setupStateOfPageURL(t, startSetupOutput.SetupPageURL),
		ManifestCode: "expired-code",
	})
	requireBusinessStatus(t, err, http.StatusInternalServerError)

	githubAppSetupResult := <-startSetupOutput.GithubAppSetupResult
	require.Error(t, githubAppSetupResult.Err)
	assert.NoFileExists(t, filepath.Join(dataFolderPath, "settings.env"))
}

func TestGithubAppSetup_Failure_WhenAppIsSetUpAlready(t *testing.T) {
	githubAppSetupService, _ := newGithubAppSetupTestService(t, &fakeGithubAppManifestClient{})
	t.Setenv("GITHUB_CLAUDE_APP_ID", "42")

	_, err := githubAppSetupService.StartGithubAppSetup(context.Background(), &githubAppSetupServicePackage.StartGithubAppSetupInput{
		AgentKind: agentSessionModel.ClaudeAgentKindEnum,
	})

	requireBusinessStatus(t, err, http.StatusConflict)
}

func TestGithubAppSetup_Success_WhenNewSetupReplacesOld(t *testing.T) {
	githubAppSetupService, _ := newGithubAppSetupTestService(t, &fakeGithubAppManifestClient{})
	t.Setenv("GITHUB_CODEX_APP_ID", "")
	ctx := context.Background()

	firstSetupOutput, err := githubAppSetupService.StartGithubAppSetup(ctx, &githubAppSetupServicePackage.StartGithubAppSetupInput{
		AgentKind: agentSessionModel.ClaudeAgentKindEnum,
	})
	require.NoError(t, err)

	_, err = githubAppSetupService.StartGithubAppSetup(ctx, &githubAppSetupServicePackage.StartGithubAppSetupInput{
		AgentKind: agentSessionModel.CodexAgentKindEnum,
	})
	require.NoError(t, err)

	firstSetupResult := <-firstSetupOutput.GithubAppSetupResult
	assert.ErrorIs(t, firstSetupResult.Err, context.Canceled)

	_, err = githubAppSetupService.GetGithubAppManifestForm(ctx, &githubAppSetupServicePackage.GetGithubAppManifestFormInput{
		SetupState: setupStateOfPageURL(t, firstSetupOutput.SetupPageURL),
	})
	requireBusinessStatus(t, err, http.StatusNotFound)
}

func requireBusinessStatus(t *testing.T, err error, expectedStatus int) {
	t.Helper()

	var businessError *services.BusinessError
	require.ErrorAs(t, err, &businessError)
	assert.Equal(t, expectedStatus, businessError.Status)
}
