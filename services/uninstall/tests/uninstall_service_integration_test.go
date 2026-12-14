//go:build integration

package tests

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/davidh16/fidi/bridge_data"
	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/services"
	"github.com/davidh16/fidi/services/sentinel_errors"
	uninstallServicePackage "github.com/davidh16/fidi/services/uninstall"
	webhookRelayServicePackage "github.com/davidh16/fidi/services/webhook_relay"
	"github.com/davidh16/fidi/tests/infrastructure"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeWebhookRelayService has a relay when relayIsSetUp is true, and records the removes and the deletes.
// The embedded interface is nil. The uninstall service calls only the methods below.
type fakeWebhookRelayService struct {
	webhookRelayServicePackage.WebhookRelayServiceInterface
	relayIsSetUp        bool
	relayComputers      []webhookRelayServicePackage.RelayComputer
	listComputersErr    error
	removeComputerErr   error
	removedComputerIds  []string
	webhookRelayDeletes []*webhookRelayServicePackage.DeleteWebhookRelayInput
}

func (fakeRelayService *fakeWebhookRelayService) GetWebhookRelayAddresses(ctx context.Context) (*webhookRelayServicePackage.WebhookRelayAddresses, error) {
	if !fakeRelayService.relayIsSetUp {
		return nil, nil
	}

	return &webhookRelayServicePackage.WebhookRelayAddresses{
		WorkerURL: "https://relay.example.workers.dev",
	}, nil
}

func (fakeRelayService *fakeWebhookRelayService) ListRelayComputers(ctx context.Context) ([]webhookRelayServicePackage.RelayComputer, error) {
	return fakeRelayService.relayComputers, fakeRelayService.listComputersErr
}

func (fakeRelayService *fakeWebhookRelayService) RemoveRelayComputer(ctx context.Context, input *webhookRelayServicePackage.RemoveRelayComputerInput) error {
	fakeRelayService.removedComputerIds = append(fakeRelayService.removedComputerIds, input.RelayComputerId)

	return fakeRelayService.removeComputerErr
}

func (fakeRelayService *fakeWebhookRelayService) DeleteWebhookRelay(
	ctx context.Context,
	input *webhookRelayServicePackage.DeleteWebhookRelayInput,
) (*webhookRelayServicePackage.DeleteWebhookRelayResult, error) {
	fakeRelayService.webhookRelayDeletes = append(fakeRelayService.webhookRelayDeletes, input)

	return &webhookRelayServicePackage.DeleteWebhookRelayResult{}, nil
}

type fakeLoginItemClient struct {
	loginItemStatus infra.LoginItemStatusEnum
}

func (fakeLoginItem *fakeLoginItemClient) GetLoginItemStatus() infra.LoginItemStatusEnum {
	return fakeLoginItem.loginItemStatus
}

func (fakeLoginItem *fakeLoginItemClient) SetOpenAtLogin(openAtLogin bool) error {
	fakeLoginItem.loginItemStatus = infra.NotRegisteredLoginItemStatusEnum

	if openAtLogin {
		fakeLoginItem.loginItemStatus = infra.EnabledLoginItemStatusEnum
	}

	return nil
}

func (fakeLoginItem *fakeLoginItemClient) OpenLoginItemSettings() {}

func newUninstallTestService(t *testing.T, fakeRelayService *fakeWebhookRelayService, fakeLoginItem *fakeLoginItemClient) *uninstallServicePackage.UninstallService {
	t.Helper()

	// The uninstall deletes the data folder, so each test gets its own home folder.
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

func TestGetUninstallState_Success_WhenThisComputerIsTheLastOne(t *testing.T) {
	fakeRelayService := &fakeWebhookRelayService{
		relayIsSetUp: true,
		relayComputers: []webhookRelayServicePackage.RelayComputer{
			{
				Id:   "computer-mac",
				Name: "mac",
			},
		},
	}

	uninstallService := newUninstallTestService(t, fakeRelayService, &fakeLoginItemClient{})

	uninstallState, err := uninstallService.GetUninstallState(context.Background())
	require.NoError(t, err)

	assert.True(t, uninstallState.RelayIsSetUp)
	assert.True(t, uninstallState.IsLastRelayComputer)
	assert.False(t, uninstallState.RelayDoesNotAnswer)
}

func TestGetUninstallState_Success_WhenAnotherComputerUsesTheRelay(t *testing.T) {
	fakeRelayService := &fakeWebhookRelayService{
		relayIsSetUp: true,
		relayComputers: []webhookRelayServicePackage.RelayComputer{
			{
				Id: "computer-mac",
			},
			{
				Id: "computer-linux",
			},
		},
	}

	uninstallService := newUninstallTestService(t, fakeRelayService, &fakeLoginItemClient{})

	uninstallState, err := uninstallService.GetUninstallState(context.Background())
	require.NoError(t, err)

	assert.False(t, uninstallState.IsLastRelayComputer)
}

func TestGetUninstallState_Success_WhenRelayDoesNotAnswer(t *testing.T) {
	fakeRelayService := &fakeWebhookRelayService{
		relayIsSetUp:     true,
		listComputersErr: services.Internal(sentinel_errors.RelayComputersRequestFailedErrCategory, os.ErrDeadlineExceeded),
	}

	uninstallService := newUninstallTestService(t, fakeRelayService, &fakeLoginItemClient{})

	uninstallState, err := uninstallService.GetUninstallState(context.Background())
	require.NoError(t, err)

	assert.True(t, uninstallState.RelayDoesNotAnswer)
	assert.False(t, uninstallState.IsLastRelayComputer)
}

func TestLeaveWebhookRelay_Success_WhenRelayIsKept(t *testing.T) {
	fakeRelayService := &fakeWebhookRelayService{
		relayIsSetUp: true,
	}

	uninstallService := newUninstallTestService(t, fakeRelayService, &fakeLoginItemClient{})

	_, err := uninstallService.LeaveWebhookRelay(context.Background(), &uninstallServicePackage.LeaveWebhookRelayInput{
		RelayDeleteChoice: uninstallServicePackage.KeepRelayDeleteChoiceEnum,
	})
	require.NoError(t, err)

	assert.Equal(t, []string{"computer-mac"}, fakeRelayService.removedComputerIds)
	assert.Empty(t, fakeRelayService.webhookRelayDeletes)
}

func TestLeaveWebhookRelay_Success_WhenEverythingIsDeletedAfterAnEarlierRemove(t *testing.T) {
	fakeRelayService := &fakeWebhookRelayService{
		relayIsSetUp: true,
		removeComputerErr: services.NotFound(
			sentinel_errors.RelayComputerNotFoundErrCategory,
			sentinel_errors.RelayComputerNotFoundErrMessage,
			infra.ErrRelayComputerNotFound,
		),
	}

	uninstallService := newUninstallTestService(t, fakeRelayService, &fakeLoginItemClient{})

	_, err := uninstallService.LeaveWebhookRelay(context.Background(), &uninstallServicePackage.LeaveWebhookRelayInput{
		RelayDeleteChoice: uninstallServicePackage.DeleteRelayWithWebhooksAndLabelsDeleteChoiceEnum,
	})
	require.NoError(t, err)

	assert.Equal(t, []*webhookRelayServicePackage.DeleteWebhookRelayInput{{
		DeletesGithubWebhooksAndLinearLabels: true,
	}}, fakeRelayService.webhookRelayDeletes)
}

func TestLeaveWebhookRelay_Success_WhenNoRelayIsSetUp(t *testing.T) {
	fakeRelayService := &fakeWebhookRelayService{}
	uninstallService := newUninstallTestService(t, fakeRelayService, &fakeLoginItemClient{})

	_, err := uninstallService.LeaveWebhookRelay(context.Background(), &uninstallServicePackage.LeaveWebhookRelayInput{
		RelayDeleteChoice: uninstallServicePackage.KeepRelayDeleteChoiceEnum,
	})
	require.NoError(t, err)

	assert.Empty(t, fakeRelayService.removedComputerIds)
}

func TestLeaveWebhookRelay_Failure_WhenChoiceIsUnknown(t *testing.T) {
	uninstallService := newUninstallTestService(t, &fakeWebhookRelayService{
		relayIsSetUp: true,
	}, &fakeLoginItemClient{})

	_, err := uninstallService.LeaveWebhookRelay(context.Background(), &uninstallServicePackage.LeaveWebhookRelayInput{
		RelayDeleteChoice: "everything",
	})
	infrastructure.RequireBusinessCategory(t, err, sentinel_errors.InvalidUninstallInputErrCategory)
}

func TestDeleteFidiFiles_Success_WhenDataFolderAndLoginItemExist(t *testing.T) {
	fakeLoginItem := &fakeLoginItemClient{
		loginItemStatus: infra.EnabledLoginItemStatusEnum,
	}

	uninstallService := newUninstallTestService(t, &fakeWebhookRelayService{}, fakeLoginItem)

	bridgeDataFolderPath, err := bridge_data.BridgeDataFolderPath()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(bridgeDataFolderPath, "worktrees", "per-28"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(bridgeDataFolderPath, "settings.env"), []byte("FIDI_COMPUTER_NAME=mac\n"), 0o600))

	bridgeLogFilePath, err := bridge_data.BridgeLogFilePath()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(bridgeLogFilePath), 0o700))
	require.NoError(t, os.WriteFile(bridgeLogFilePath, []byte("bridge started\n"), 0o600))

	leftOverFidiItems := uninstallService.DeleteFidiFiles()

	assert.Empty(t, leftOverFidiItems)
	assert.NoDirExists(t, bridgeDataFolderPath)
	assert.NoFileExists(t, bridgeLogFilePath)
	assert.Equal(t, infra.NotRegisteredLoginItemStatusEnum, fakeLoginItem.loginItemStatus)

	homeFolderEntries, err := os.ReadDir(os.Getenv("HOME"))
	require.NoError(t, err)
	assert.NotEmpty(t, homeFolderEntries, "the uninstall must keep the home folder and the folders around the Fidi paths")
}
