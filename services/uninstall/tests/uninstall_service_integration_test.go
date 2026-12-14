//go:build integration

package tests

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/davidh16/fidi/bridge_data"
	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/infra/infratest"
	"github.com/davidh16/fidi/services"
	"github.com/davidh16/fidi/services/sentinel_errors"
	uninstallServicePackage "github.com/davidh16/fidi/services/uninstall"
	webhookRelayServicePackage "github.com/davidh16/fidi/services/webhook_relay"
	"github.com/davidh16/fidi/services/webhook_relay/webhook_relaytest"
	"github.com/davidh16/fidi/tests/infrastructure"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetUninstallState_Success_WhenThisComputerIsTheLastOne(t *testing.T) {
	fakeRelayService := &webhook_relaytest.FakeWebhookRelayService{
		RelayIsSetUp: true,
		RelayComputers: []webhookRelayServicePackage.RelayComputer{
			{
				Uuid: "computer-mac",
				Name: "mac",
			},
		},
	}

	uninstallService := newUninstallTestService(t, fakeRelayService, &infratest.FakeLoginItemClient{})

	uninstallState, err := uninstallService.GetUninstallState(context.Background())
	require.NoError(t, err)

	assert.True(t, uninstallState.RelayIsSetUp)
	assert.True(t, uninstallState.IsLastRelayComputer)
	assert.False(t, uninstallState.RelayDoesNotAnswer)
}

func TestGetUninstallState_Success_WhenAnotherComputerUsesTheRelay(t *testing.T) {
	fakeRelayService := &webhook_relaytest.FakeWebhookRelayService{
		RelayIsSetUp: true,
		RelayComputers: []webhookRelayServicePackage.RelayComputer{
			{
				Uuid: "computer-mac",
			},
			{
				Uuid: "computer-linux",
			},
		},
	}

	uninstallService := newUninstallTestService(t, fakeRelayService, &infratest.FakeLoginItemClient{})

	uninstallState, err := uninstallService.GetUninstallState(context.Background())
	require.NoError(t, err)

	assert.False(t, uninstallState.IsLastRelayComputer)
}

func TestGetUninstallState_Success_WhenRelayDoesNotAnswer(t *testing.T) {
	fakeRelayService := &webhook_relaytest.FakeWebhookRelayService{
		RelayIsSetUp:     true,
		ListComputersErr: services.Internal(sentinel_errors.RelayComputersRequestFailedErrCategory, os.ErrDeadlineExceeded),
	}

	uninstallService := newUninstallTestService(t, fakeRelayService, &infratest.FakeLoginItemClient{})

	uninstallState, err := uninstallService.GetUninstallState(context.Background())
	require.NoError(t, err)

	assert.True(t, uninstallState.RelayDoesNotAnswer)
	assert.False(t, uninstallState.IsLastRelayComputer)
}

func TestLeaveWebhookRelay_Success_WhenRelayIsKept(t *testing.T) {
	fakeRelayService := &webhook_relaytest.FakeWebhookRelayService{
		RelayIsSetUp: true,
	}

	uninstallService := newUninstallTestService(t, fakeRelayService, &infratest.FakeLoginItemClient{})

	_, err := uninstallService.LeaveWebhookRelay(context.Background(), &uninstallServicePackage.LeaveWebhookRelayInput{
		RelayDeleteChoice: uninstallServicePackage.KeepRelayDeleteChoiceEnum,
	})
	require.NoError(t, err)

	assert.Equal(t, []string{"computer-mac"}, fakeRelayService.RemovedComputerUuids)
	assert.Empty(t, fakeRelayService.WebhookRelayDeletes)
}

func TestLeaveWebhookRelay_Success_WhenEverythingIsDeletedAfterAnEarlierRemove(t *testing.T) {
	fakeRelayService := &webhook_relaytest.FakeWebhookRelayService{
		RelayIsSetUp: true,
		RemoveComputerErr: services.NotFound(
			sentinel_errors.RelayComputerNotFoundErrCategory,
			sentinel_errors.RelayComputerNotFoundErrMessage,
			infra.ErrRelayComputerNotFound,
		),
	}

	uninstallService := newUninstallTestService(t, fakeRelayService, &infratest.FakeLoginItemClient{})

	_, err := uninstallService.LeaveWebhookRelay(context.Background(), &uninstallServicePackage.LeaveWebhookRelayInput{
		RelayDeleteChoice: uninstallServicePackage.DeleteRelayWithWebhooksAndLabelsDeleteChoiceEnum,
	})
	require.NoError(t, err)

	assert.Equal(t, []*webhookRelayServicePackage.DeleteWebhookRelayInput{{
		DeletesGithubWebhooksAndLinearLabels: true,
	}}, fakeRelayService.WebhookRelayDeletes)
}

func TestLeaveWebhookRelay_Success_WhenNoRelayIsSetUp(t *testing.T) {
	fakeRelayService := &webhook_relaytest.FakeWebhookRelayService{}
	uninstallService := newUninstallTestService(t, fakeRelayService, &infratest.FakeLoginItemClient{})

	_, err := uninstallService.LeaveWebhookRelay(context.Background(), &uninstallServicePackage.LeaveWebhookRelayInput{
		RelayDeleteChoice: uninstallServicePackage.KeepRelayDeleteChoiceEnum,
	})
	require.NoError(t, err)

	assert.Empty(t, fakeRelayService.RemovedComputerUuids)
}

func TestLeaveWebhookRelay_Failure_WhenChoiceIsUnknown(t *testing.T) {
	uninstallService := newUninstallTestService(t, &webhook_relaytest.FakeWebhookRelayService{
		RelayIsSetUp: true,
	}, &infratest.FakeLoginItemClient{})

	_, err := uninstallService.LeaveWebhookRelay(context.Background(), &uninstallServicePackage.LeaveWebhookRelayInput{
		RelayDeleteChoice: "everything",
	})
	infrastructure.RequireBusinessCategory(t, err, sentinel_errors.InvalidUninstallInputErrCategory)
}

func TestDeleteFidiFiles_Success_WhenDataFolderAndLoginItemExist(t *testing.T) {
	fakeLoginItem := &infratest.FakeLoginItemClient{
		LoginItemStatus: infra.EnabledLoginItemStatusEnum,
	}

	uninstallService := newUninstallTestService(t, &webhook_relaytest.FakeWebhookRelayService{}, fakeLoginItem)

	bridgeDataFolderPath, err := bridge_data.BridgeDataFolderPath()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(bridgeDataFolderPath, "worktrees", "per-28"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(bridgeDataFolderPath, "settings.env"), []byte("FIDI_COMPUTER_NAME=mac\n"), 0o600))

	bridgeLogFilePath, err := bridge_data.BridgeLogFilePath()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(bridgeLogFilePath), 0o700))
	require.NoError(t, os.WriteFile(bridgeLogFilePath, []byte("bridge started\n"), 0o600))

	leftOverFidiItems := uninstallService.DeleteFidiFiles(context.Background())

	assert.Empty(t, leftOverFidiItems)
	assert.NoDirExists(t, bridgeDataFolderPath)
	assert.NoFileExists(t, bridgeLogFilePath)
	assert.Equal(t, infra.NotRegisteredLoginItemStatusEnum, fakeLoginItem.LoginItemStatus)

	homeFolderEntries, err := os.ReadDir(os.Getenv("HOME"))
	require.NoError(t, err)
	assert.NotEmpty(t, homeFolderEntries, "the uninstall must keep the home folder and the folders around the Fidi paths")
}

func newUninstallTestService(t *testing.T, fakeRelayService *webhook_relaytest.FakeWebhookRelayService, fakeLoginItem *infratest.FakeLoginItemClient) *uninstallServicePackage.UninstallService {
	t.Helper()

	// Each test gets its own home folder.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("FIDI_COMPUTER_ID", "computer-mac")
	t.Setenv("FIDI_COMPUTER_NAME", "mac")

	testDependencies := infrastructure.NewTestDependencies(t)

	return uninstallServicePackage.NewUninstallService(
		testDependencies.InputValidator,
		testDependencies.AppLogger,
		fakeRelayService,
		fakeLoginItem,
		infra.NewBridgeSettingsClient(),
	)
}
