package linear_webhook

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/davidh16/coding-agent-bridge/infra"
	"github.com/davidh16/coding-agent-bridge/logger"
	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"
	issueModel "github.com/davidh16/coding-agent-bridge/models/issue"
	webhookDeliveryModel "github.com/davidh16/coding-agent-bridge/models/webhook_delivery"
	"github.com/davidh16/coding-agent-bridge/repos"
	agentSessionRepo "github.com/davidh16/coding-agent-bridge/repos/agent_session"
	issueRepo "github.com/davidh16/coding-agent-bridge/repos/issue"
	projectRepo "github.com/davidh16/coding-agent-bridge/repos/project"
	webhookDeliveryRepo "github.com/davidh16/coding-agent-bridge/repos/webhook_delivery"
	"github.com/davidh16/coding-agent-bridge/services"
	agentRunServicePackage "github.com/davidh16/coding-agent-bridge/services/agent_run"
	"github.com/davidh16/coding-agent-bridge/services/sentinel_errors"
	"github.com/davidh16/coding-agent-bridge/validator"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	agentSessionStartedMessage      = "I received the issue, and I will start to work on it."
	issueWithoutProjectMessage      = "This issue is in no Linear project, so the bridge cannot work on it. Add the issue to a project that is set up in the bridge."
	projectNotSetUpMessage          = "The project of this issue is not set up in the bridge. Add it with `coding-agent-bridge project add`."
	agentSessionWithoutIssueMessage = "This agent session has no issue, so the bridge cannot work on it. Delegate an issue to the agent."
)

type LinearWebhookServiceInterface interface {
	RegisterAgentSession(ctx context.Context, input *RegisterAgentSessionInput) error
	RouteAgentSessionPrompt(ctx context.Context, input *RouteAgentSessionPromptInput) error
}

type LinearWebhookService struct {
	inputValidator           *validator.Validator
	appLogger                *logger.Logger
	unitOfWork               repos.UnitOfWorkInterface
	webhookDeliveryReadRepo  webhookDeliveryRepo.WebhookDeliveryReadRepoInterface
	webhookDeliveryWriteRepo webhookDeliveryRepo.WebhookDeliveryWriteRepoInterface
	projectReadRepo          projectRepo.ProjectReadRepoInterface
	issueReadRepo            issueRepo.IssueReadRepoInterface
	issueWriteRepo           issueRepo.IssueWriteRepoInterface
	agentSessionReadRepo     agentSessionRepo.AgentSessionReadRepoInterface
	agentSessionWriteRepo    agentSessionRepo.AgentSessionWriteRepoInterface
	linearReadClient         infra.LinearClientInterface
	linearClientRegistry     *infra.LinearClientRegistry
	agentRunService          agentRunServicePackage.AgentRunServiceInterface
}

func NewLinearWebhookService(
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	unitOfWork repos.UnitOfWorkInterface,
	webhookDeliveryReadRepo webhookDeliveryRepo.WebhookDeliveryReadRepoInterface,
	webhookDeliveryWriteRepo webhookDeliveryRepo.WebhookDeliveryWriteRepoInterface,
	projectReadRepo projectRepo.ProjectReadRepoInterface,
	issueReadRepo issueRepo.IssueReadRepoInterface,
	issueWriteRepo issueRepo.IssueWriteRepoInterface,
	agentSessionReadRepo agentSessionRepo.AgentSessionReadRepoInterface,
	agentSessionWriteRepo agentSessionRepo.AgentSessionWriteRepoInterface,
	linearReadClient infra.LinearClientInterface,
	linearClientRegistry *infra.LinearClientRegistry,
	agentRunService agentRunServicePackage.AgentRunServiceInterface,
) *LinearWebhookService {
	return &LinearWebhookService{
		inputValidator:           inputValidator,
		appLogger:                appLogger,
		unitOfWork:               unitOfWork,
		webhookDeliveryReadRepo:  webhookDeliveryReadRepo,
		webhookDeliveryWriteRepo: webhookDeliveryWriteRepo,
		projectReadRepo:          projectReadRepo,
		issueReadRepo:            issueReadRepo,
		issueWriteRepo:           issueWriteRepo,
		agentSessionReadRepo:     agentSessionReadRepo,
		agentSessionWriteRepo:    agentSessionWriteRepo,
		linearReadClient:         linearReadClient,
		linearClientRegistry:     linearClientRegistry,
		agentRunService:          agentRunService,
	}
}

// RegisterAgentSession stores a new Linear agent session for an issue of a set-up project.
func (linearWebhookService *LinearWebhookService) RegisterAgentSession(ctx context.Context, input *RegisterAgentSessionInput) error {
	if err := linearWebhookService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidWebhookInputErrCategory,
			sentinel_errors.InvalidWebhookInputErrMessage,
			err,
		)
	}

	deliveryExists, err := linearWebhookService.webhookDeliveryReadRepo.WebhookDeliveryExists(
		ctx,
		webhookDeliveryModel.LinearWebhookProviderEnum,
		input.DeliveryUuid,
	)
	if err != nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	if deliveryExists {
		linearWebhookService.appLogger.Info().Str("delivery_uuid", input.DeliveryUuid).Msg("linear webhook already processed")
		return nil
	}

	if input.LinearIssueUuid == "" {
		linearWebhookService.appLogger.Warn().
			Str("linear_agent_session_uuid", input.LinearAgentSessionUuid).
			Msg("linear agent session has no issue, so the bridge ignores it")

		linearWebhookService.postAgentActivityOrLogFailure(ctx, input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
			Type: infra.ErrorLinearAgentActivityTypeEnum,
			Body: agentSessionWithoutIssueMessage,
		})

		return nil
	}

	existingIssue, err := linearWebhookService.issueReadRepo.GetIssueByLinearIssueUuid(ctx, input.LinearIssueUuid)
	if err != nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	newIssue := &issueModel.Issue{
		Uuid:            uuid.NewString(),
		LinearIssueUuid: input.LinearIssueUuid,
		Identifier:      input.IssueIdentifier,
		Title:           input.IssueTitle,
	}

	if existingIssue == nil {
		linearProjectUuid, err := linearWebhookService.linearReadClient.GetIssueProjectUuid(ctx, input.LinearIssueUuid)
		if err != nil {
			return services.Internal(sentinel_errors.LinearIssueLookupFailedErrCategory, err)
		}

		if linearProjectUuid == "" {
			linearWebhookService.appLogger.Warn().
				Str("issue_identifier", input.IssueIdentifier).
				Msg("linear issue is in no project, so the bridge ignores it")

			linearWebhookService.postAgentActivityOrLogFailure(ctx, input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
				Type: infra.ErrorLinearAgentActivityTypeEnum,
				Body: issueWithoutProjectMessage,
			})

			return nil
		}

		project, err := linearWebhookService.projectReadRepo.GetProjectByLinearProjectUuid(ctx, linearProjectUuid)
		if err != nil {
			return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
		}

		if project == nil {
			linearWebhookService.appLogger.Warn().
				Str("issue_identifier", input.IssueIdentifier).
				Str("linear_project_uuid", linearProjectUuid).
				Msg("the project of the linear issue is not set up, so the bridge ignores it")

			linearWebhookService.postAgentActivityOrLogFailure(ctx, input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
				Type: infra.ErrorLinearAgentActivityTypeEnum,
				Body: projectNotSetUpMessage,
			})

			return nil
		}

		newIssue.ProjectUuid = project.Uuid
	}

	newAgentSession := &agentSessionModel.AgentSession{
		Uuid:                   uuid.NewString(),
		AgentKind:              input.AgentKind,
		LinearAgentSessionUuid: input.LinearAgentSessionUuid,
	}

	err = linearWebhookService.unitOfWork.RunInTransaction(ctx, func(tx *gorm.DB) error {
		err := linearWebhookService.webhookDeliveryWriteRepo.WithTx(tx).CreateWebhookDelivery(ctx, &webhookDeliveryModel.WebhookDelivery{
			Provider:     webhookDeliveryModel.LinearWebhookProviderEnum,
			DeliveryUuid: input.DeliveryUuid,
			ReceivedAt:   time.Now(),
		})
		if err != nil {
			return err
		}

		if existingIssue == nil {
			if err := linearWebhookService.issueWriteRepo.WithTx(tx).CreateIssue(ctx, newIssue); err != nil {
				return err
			}

			newAgentSession.IssueUuid = newIssue.Uuid
		} else {
			err := linearWebhookService.issueWriteRepo.WithTx(tx).UpdateIssueDetails(
				ctx,
				existingIssue.Uuid,
				input.IssueIdentifier,
				input.IssueTitle,
			)
			if err != nil {
				return err
			}

			newAgentSession.IssueUuid = existingIssue.Uuid
		}

		if err := linearWebhookService.agentSessionWriteRepo.WithTx(tx).CreateAgentSession(ctx, newAgentSession); err != nil {
			return err
		}

		return linearWebhookService.issueWriteRepo.WithTx(tx).SetMainAgentSession(ctx, newAgentSession.IssueUuid, newAgentSession.Uuid)
	})
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return services.Conflict(
			sentinel_errors.DuplicateWebhookRecordErrCategory,
			sentinel_errors.DuplicateWebhookRecordErrMessage,
			err,
		)
	}

	if err != nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	linearWebhookService.appLogger.Info().
		Str("agent_kind", string(input.AgentKind)).
		Str("issue_identifier", input.IssueIdentifier).
		Str("agent_session_uuid", newAgentSession.Uuid).
		Msg("agent session registered")

	linearWebhookService.postAgentActivityOrLogFailure(ctx, input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
		Type: infra.ThoughtLinearAgentActivityTypeEnum,
		Body: agentSessionStartedMessage,
	})

	agentRunPrompt := input.PromptContext
	if agentRunPrompt == "" {
		agentRunPrompt = fmt.Sprintf("Work on Linear issue %s: %s", input.IssueIdentifier, input.IssueTitle)
	}

	return linearWebhookService.agentRunService.StartAgentRun(&agentRunServicePackage.StartAgentRunInput{
		AgentSessionUuid:       newAgentSession.Uuid,
		AgentKind:              input.AgentKind,
		LinearAgentSessionUuid: input.LinearAgentSessionUuid,
		IssueUuid:              newAgentSession.IssueUuid,
		Prompt:                 agentRunPrompt,
	})
}

// RouteAgentSessionPrompt finds the main session of the issue that a Linear prompt belongs to.
func (linearWebhookService *LinearWebhookService) RouteAgentSessionPrompt(ctx context.Context, input *RouteAgentSessionPromptInput) error {
	if err := linearWebhookService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidWebhookInputErrCategory,
			sentinel_errors.InvalidWebhookInputErrMessage,
			err,
		)
	}

	err := linearWebhookService.webhookDeliveryWriteRepo.CreateWebhookDelivery(ctx, &webhookDeliveryModel.WebhookDelivery{
		Provider:     webhookDeliveryModel.LinearWebhookProviderEnum,
		DeliveryUuid: input.DeliveryUuid,
		ReceivedAt:   time.Now(),
	})
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		linearWebhookService.appLogger.Info().Str("delivery_uuid", input.DeliveryUuid).Msg("linear webhook already processed")
		return nil
	}

	if err != nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	agentSession, err := linearWebhookService.agentSessionReadRepo.GetAgentSessionByLinearAgentSessionUuid(ctx, input.LinearAgentSessionUuid)
	if err != nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	if agentSession == nil {
		linearWebhookService.appLogger.Warn().
			Str("linear_agent_session_uuid", input.LinearAgentSessionUuid).
			Msg("linear prompt is for an unknown agent session, so the bridge ignores it")

		return nil
	}

	issue, err := linearWebhookService.issueReadRepo.GetIssueByUuid(ctx, agentSession.IssueUuid)
	if err != nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	linearWebhookService.appLogger.Info().
		Str("issue_identifier", issue.Identifier).
		Str("prompted_agent_session_uuid", agentSession.Uuid).
		Interface("main_agent_session_uuid", issue.MainAgentSessionUuid).
		Msg("linear prompt routed")

	return nil
}

// postAgentActivityOrLogFailure posts as the app of agentKind. A failed post does not fail the webhook.
func (linearWebhookService *LinearWebhookService) postAgentActivityOrLogFailure(ctx context.Context, agentKind agentSessionModel.AgentKindEnum, linearAgentSessionUuid string, activityContent *infra.LinearAgentActivityContent) {
	err := linearWebhookService.linearClientRegistry.CreateAgentActivity(ctx, agentKind, linearAgentSessionUuid, activityContent)
	if err != nil {
		linearWebhookService.appLogger.Error().
			Err(err).
			Str("linear_agent_session_uuid", linearAgentSessionUuid).
			Msg("failed to post the agent activity to Linear")
	}
}
