package uninstall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/davidh16/fidi/bridge_data"
	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"
	"github.com/davidh16/fidi/services"
	"github.com/davidh16/fidi/services/sentinel_errors"
	webhookRelayServicePackage "github.com/davidh16/fidi/services/webhook_relay"
	"github.com/davidh16/fidi/validator"
)

type UninstallServiceInterface interface {
	// GetUninstallState says whether this computer uses a relay, whether it is the last computer there, and which files the uninstall deletes.
	GetUninstallState(ctx context.Context, computerId string) (*UninstallState, error)
	// LeaveWebhookRelay removes this computer from the relay. It also deletes the relay when input chooses it and no other computer uses the relay.
	// It does nothing when no relay is set up. It returns the items that the relay delete did not delete.
	LeaveWebhookRelay(ctx context.Context, input *LeaveWebhookRelayInput) ([]LeftOverFidiItem, error)
	// DeleteFidiFiles stops the start at login, and deletes the app, its logs and its data folder. Call it after the bridge stopped.
	DeleteFidiFiles() []LeftOverFidiItem
}

type UninstallService struct {
	inputValidator      *validator.Validator
	appLogger           *logger.Logger
	webhookRelayService webhookRelayServicePackage.WebhookRelayServiceInterface
	loginItemClient     infra.LoginItemClientInterface
}

func NewUninstallService(
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	webhookRelayService webhookRelayServicePackage.WebhookRelayServiceInterface,
	loginItemClient infra.LoginItemClientInterface,
) *UninstallService {
	return &UninstallService{
		inputValidator:      inputValidator,
		appLogger:           appLogger,
		webhookRelayService: webhookRelayService,
		loginItemClient:     loginItemClient,
	}
}

func (uninstallService *UninstallService) GetUninstallState(ctx context.Context, computerId string) (*UninstallState, error) {
	installedFidiPaths, err := bridge_data.InstalledFidiPaths()
	if err != nil {
		return nil, services.Internal(sentinel_errors.UninstallFailedErrCategory, err)
	}

	uninstallState := &UninstallState{
		DeletedFidiPaths: installedFidiPaths,
	}

	webhookRelayAddresses, err := uninstallService.webhookRelayService.GetWebhookRelayAddresses(ctx)
	if err != nil {
		return nil, err
	}

	if webhookRelayAddresses == nil {
		return uninstallState, nil
	}

	uninstallState.RelayIsSetUp = true

	relayComputers, err := uninstallService.webhookRelayService.ListRelayComputers(ctx)
	if err != nil {
		uninstallService.appLogger.Warn().Err(err).Msg("the webhook relay did not list its computers")
		uninstallState.RelayDoesNotAnswer = true

		return uninstallState, nil
	}

	uninstallState.IsLastRelayComputer = true

	for _, relayComputer := range relayComputers {
		if relayComputer.Id != computerId {
			uninstallState.IsLastRelayComputer = false
		}
	}

	return uninstallState, nil
}

func (uninstallService *UninstallService) LeaveWebhookRelay(ctx context.Context, input *LeaveWebhookRelayInput) ([]LeftOverFidiItem, error) {
	if err := uninstallService.inputValidator.Struct(input); err != nil {
		return nil, services.BadRequest(
			sentinel_errors.InvalidUninstallInputErrCategory,
			sentinel_errors.InvalidUninstallInputErrMessage,
			err,
		)
	}

	webhookRelayAddresses, err := uninstallService.webhookRelayService.GetWebhookRelayAddresses(ctx)
	if err != nil {
		return nil, err
	}

	if webhookRelayAddresses == nil {
		return nil, nil
	}

	err = uninstallService.webhookRelayService.RemoveRelayComputer(ctx, &webhookRelayServicePackage.RemoveRelayComputerInput{
		RelayComputerId: input.ComputerId,
	})

	var removeBusinessError *services.BusinessError
	computerWasRemovedBefore := errors.As(err, &removeBusinessError) && removeBusinessError.ErrorCategory == sentinel_errors.RelayComputerNotFoundErrCategory

	if err != nil && !computerWasRemovedBefore {
		return nil, err
	}

	if input.RelayDeleteChoice == KeepRelayDeleteChoiceEnum {
		return nil, nil
	}

	deleteResult, err := uninstallService.webhookRelayService.DeleteWebhookRelay(ctx, &webhookRelayServicePackage.DeleteWebhookRelayInput{
		DeletesGithubWebhooksAndLinearLabels: input.RelayDeleteChoice == DeleteRelayWithWebhooksAndLabelsChoiceEnum,
	})
	if err != nil {
		return nil, err
	}

	leftOverFidiItems := []LeftOverFidiItem{}

	for _, leftOverRelayItem := range deleteResult.LeftOverItems {
		leftOverFidiItems = append(leftOverFidiItems, LeftOverFidiItem{
			ItemDescription: leftOverRelayItem.ItemDescription,
			DeleteErr:       leftOverRelayItem.DeleteErr,
		})
	}

	return leftOverFidiItems, nil
}

func (uninstallService *UninstallService) DeleteFidiFiles() []LeftOverFidiItem {
	leftOverFidiItems := []LeftOverFidiItem{}

	loginItemStatus := uninstallService.loginItemClient.GetLoginItemStatus()
	if loginItemStatus == infra.EnabledLoginItemStatusEnum || loginItemStatus == infra.RequiresApprovalLoginItemStatusEnum {
		if err := uninstallService.loginItemClient.SetOpenAtLogin(false); err != nil {
			leftOverFidiItems = append(leftOverFidiItems, LeftOverFidiItem{
				ItemDescription: "Open at Login",
				DeleteErr:       err,
			})
		}
	}

	installedFidiPaths, err := bridge_data.InstalledFidiPaths()
	if err != nil {
		return append(leftOverFidiItems, LeftOverFidiItem{
			ItemDescription: "The files of Fidi",
			DeleteErr:       err,
		})
	}

	homeFolderPath, err := os.UserHomeDir()
	if err != nil {
		return append(leftOverFidiItems, LeftOverFidiItem{
			ItemDescription: "The files of Fidi",
			DeleteErr:       fmt.Errorf("find the home folder: %w", err),
		})
	}

	for _, fidiPath := range installedFidiPaths {
		// A Fidi path is always inside the home folder. Any other path shows a wrong setting, and stays.
		if !strings.HasPrefix(filepath.Clean(fidiPath), filepath.Clean(homeFolderPath)+string(filepath.Separator)) {
			leftOverFidiItems = append(leftOverFidiItems, LeftOverFidiItem{
				ItemDescription: fidiPath,
				DeleteErr:       errors.New("the path is not inside the home folder"),
			})

			continue
		}

		if err := os.RemoveAll(fidiPath); err != nil {
			leftOverFidiItems = append(leftOverFidiItems, LeftOverFidiItem{
				ItemDescription: fidiPath,
				DeleteErr:       err,
			})
		}
	}

	uninstallService.appLogger.Info().Strs("deleted_fidi_paths", installedFidiPaths).Int("left_over_items", len(leftOverFidiItems)).Msg("Fidi deleted from this computer")

	return leftOverFidiItems
}
