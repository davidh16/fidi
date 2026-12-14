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
	"github.com/davidh16/fidi/infra/infratest"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	githubAppSetupServicePackage "github.com/davidh16/fidi/services/github_app_setup"
	"github.com/davidh16/fidi/tests/infrastructure"

	"github.com/joho/godotenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFinishGithubAppSetup_Success_WhenAppIsCreated(t *testing.T) {
	fakeClient := &infratest.FakeGithubAppManifestClient{
		CreatedGithubApp: &infra.CreatedGithubApp{
			Id:            123,
			Slug:          "claude-agent-3f9a1c",
			PrivateKeyPem: "-----BEGIN RSA PRIVATE KEY-----\ntest\n-----END RSA PRIVATE KEY-----\n",
		},
	}

	githubAppSetupService, dataFolderPath := newGithubAppSetupTestService(t, fakeClient)
	ctx := context.Background()

	startSetupOutput, err := githubAppSetupService.StartGithubAppSetup(ctx, &githubAppSetupServicePackage.StartGithubAppSetupInput{
		AgentKind: agentSessionModel.ClaudeAgentKindEnum,
	})
	require.NoError(t, err)

	setupState := setupStateOfPageUrl(t, startSetupOutput.SetupPageUrl)

	manifestForm, err := githubAppSetupService.GetGithubAppManifestForm(ctx, &githubAppSetupServicePackage.GetGithubAppManifestFormInput{
		SetupState: setupState,
	})
	require.NoError(t, err)

	assert.Equal(t, "https://github.com/settings/apps/new?state="+url.QueryEscape(setupState), manifestForm.GithubFormUrl)

	var githubAppManifest map[string]any
	require.NoError(t, json.Unmarshal([]byte(manifestForm.ManifestJson), &githubAppManifest))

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

	assert.Equal(t, "https://github.com/apps/claude-agent-3f9a1c/installations/new", finishSetupOutput.InstallationUrl)
	assert.Equal(t, "one-time-code", fakeClient.LastManifestCode)

	githubAppSetupOutput := <-startSetupOutput.GithubAppSetupOutput
	require.NoError(t, githubAppSetupOutput.SetupError)
	assert.Equal(t, "claude-agent-3f9a1c", githubAppSetupOutput.AppSlug)

	privateKeyPath := filepath.Join(dataFolderPath, "github-apps/claude.pem")
	privateKeyInfo, err := os.Stat(privateKeyPath)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), privateKeyInfo.Mode().Perm())

	savedSettingValuesByName, err := godotenv.Read(filepath.Join(dataFolderPath, "settings.env"))
	require.NoError(t, err)

	assert.Equal(t, "123", savedSettingValuesByName["GITHUB_CLAUDE_APP_ID"])
	assert.Regexp(t, `^[0-9a-f]{64}$`, savedSettingValuesByName["GITHUB_WEBHOOK_SECRET"])
}

func TestFinishGithubAppSetup_Failure_WhenStateIsUnknownOrUsed(t *testing.T) {
	fakeClient := &infratest.FakeGithubAppManifestClient{
		CreatedGithubApp: &infra.CreatedGithubApp{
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

	setupState := setupStateOfPageUrl(t, startSetupOutput.SetupPageUrl)

	_, err = githubAppSetupService.FinishGithubAppSetup(ctx, &githubAppSetupServicePackage.FinishGithubAppSetupInput{
		SetupState:   "wrong-state",
		ManifestCode: "one-time-code",
	})
	infrastructure.RequireBusinessStatus(t, err, http.StatusNotFound)
	assert.Empty(t, fakeClient.LastManifestCode)

	_, err = githubAppSetupService.FinishGithubAppSetup(ctx, &githubAppSetupServicePackage.FinishGithubAppSetupInput{
		SetupState:   setupState,
		ManifestCode: "one-time-code",
	})
	require.NoError(t, err)

	_, err = githubAppSetupService.FinishGithubAppSetup(ctx, &githubAppSetupServicePackage.FinishGithubAppSetupInput{
		SetupState:   setupState,
		ManifestCode: "one-time-code",
	})
	infrastructure.RequireBusinessStatus(t, err, http.StatusNotFound)
}

func TestFinishGithubAppSetup_Failure_WhenGithubRefusesCode(t *testing.T) {
	fakeClient := &infratest.FakeGithubAppManifestClient{
		ConversionErr: errors.New("GitHub answered 404"),
	}

	githubAppSetupService, dataFolderPath := newGithubAppSetupTestService(t, fakeClient)
	ctx := context.Background()

	startSetupOutput, err := githubAppSetupService.StartGithubAppSetup(ctx, &githubAppSetupServicePackage.StartGithubAppSetupInput{
		AgentKind: agentSessionModel.ClaudeAgentKindEnum,
	})
	require.NoError(t, err)

	_, err = githubAppSetupService.FinishGithubAppSetup(ctx, &githubAppSetupServicePackage.FinishGithubAppSetupInput{
		SetupState:   setupStateOfPageUrl(t, startSetupOutput.SetupPageUrl),
		ManifestCode: "expired-code",
	})
	infrastructure.RequireBusinessStatus(t, err, http.StatusInternalServerError)

	githubAppSetupOutput := <-startSetupOutput.GithubAppSetupOutput
	require.Error(t, githubAppSetupOutput.SetupError)
	assert.NoFileExists(t, filepath.Join(dataFolderPath, "settings.env"))
}

func TestStartGithubAppSetup_Failure_WhenAppIsSetUpAlready(t *testing.T) {
	githubAppSetupService, _ := newGithubAppSetupTestService(t, &infratest.FakeGithubAppManifestClient{})
	t.Setenv("GITHUB_CLAUDE_APP_ID", "42")

	_, err := githubAppSetupService.StartGithubAppSetup(context.Background(), &githubAppSetupServicePackage.StartGithubAppSetupInput{
		AgentKind: agentSessionModel.ClaudeAgentKindEnum,
	})
	infrastructure.RequireBusinessStatus(t, err, http.StatusConflict)
}

func TestStartGithubAppSetup_Success_WhenNewSetupReplacesOld(t *testing.T) {
	githubAppSetupService, _ := newGithubAppSetupTestService(t, &infratest.FakeGithubAppManifestClient{})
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

	canceledSetupOutput := <-firstSetupOutput.GithubAppSetupOutput
	assert.ErrorIs(t, canceledSetupOutput.SetupError, context.Canceled)

	_, err = githubAppSetupService.GetGithubAppManifestForm(ctx, &githubAppSetupServicePackage.GetGithubAppManifestFormInput{
		SetupState: setupStateOfPageUrl(t, firstSetupOutput.SetupPageUrl),
	})
	infrastructure.RequireBusinessStatus(t, err, http.StatusNotFound)
}

// newGithubAppSetupTestService gives the service a fresh home folder with an empty data folder.
func newGithubAppSetupTestService(t *testing.T, fakeClient *infratest.FakeGithubAppManifestClient) (*githubAppSetupServicePackage.GithubAppSetupService, string) {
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
		infra.NewBridgeSettingsClient(),
	)

	bridgeDataFolderPath, err := bridge_data.BridgeDataFolderPath()
	require.NoError(t, err)

	return githubAppSetupService, bridgeDataFolderPath
}

func setupStateOfPageUrl(t *testing.T, setupPageUrl string) string {
	t.Helper()

	require.True(t, strings.HasPrefix(setupPageUrl, "http://127.0.0.1:8080/setup/github-app/"))

	return strings.TrimPrefix(setupPageUrl, "http://127.0.0.1:8080/setup/github-app/")
}
