package linear_webhook

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	issueModel "github.com/davidh16/fidi/models/issue"
	projectModel "github.com/davidh16/fidi/models/project"
	webhookDeliveryModel "github.com/davidh16/fidi/models/webhook_delivery"
	"github.com/davidh16/fidi/repos"
	agentSessionRepo "github.com/davidh16/fidi/repos/agent_session"
	issueRepo "github.com/davidh16/fidi/repos/issue"
	projectRepo "github.com/davidh16/fidi/repos/project"
	receivedIssueHandoffRepo "github.com/davidh16/fidi/repos/received_issue_handoff"
	webhookDeliveryRepo "github.com/davidh16/fidi/repos/webhook_delivery"
	"github.com/davidh16/fidi/services"
	agentRunServicePackage "github.com/davidh16/fidi/services/agent_run"
	"github.com/davidh16/fidi/services/sentinel_errors"
	"github.com/davidh16/fidi/validator"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	agentSessionStartedMessage      = "I received the issue, and I will start to work on it."
	issueWithoutProjectMessage      = "This issue is in no Linear project, so Fidi cannot work on it. Add the issue to a project that is set up in the bridge."
	projectNotSetUpMessage          = "The project of this issue is not set up in Fidi. Add it with `fidi project add`."
	agentSessionWithoutIssueMessage = "This agent session has no issue, so Fidi cannot work on it. Delegate an issue to the agent."
	issueAlreadyInWorkMessage       = "I already work on this issue in my other session. I continue there."
	usageLimitRetriedMessage        = "My other session on this issue waits for my usage limit. I try again there now."
)

// The verb takes the identifiers of the open blocking issues, separated by commas.
const blockedIssueMessageFormat = "This issue is blocked by %s. I will start when it is done."

const finishedBlockedIssueStopMessage = "This issue is done, so I will not start the work."

// A blocking issue in a Linear state of one of these types is done.
const (
	completedLinearStateType = "completed"
	canceledLinearStateType  = "canceled"
)

// The verbs take the agent kind that wrote the handoff, and the handoff document.
const delegatedHandoffPromptFormat = "\n\nThe %s agent worked on this issue before you, and it stopped near its usage limit. Its handoff document follows. Continue its work on the same branch.\n\n<handoff>\n%s\n</handoff>"

// The verb takes the handoff document that the agent on the old computer wrote.
const movedIssueHandoffPromptFormat = "\n\nThis issue moved to this computer from another computer. The agent there stopped and pushed its work to the branch of the issue. Its handoff document follows. Continue its work on the same branch.\n\n<handoff>\n%s\n</handoff>"

// The verb takes the message that the person wrote in the Linear agent session.
const linearFollowUpPromptFormat = "The person wrote this new message in the Linear agent session:\n\n%s"

// Linear sets this signal on a prompt when the person asks the agent to stop.
const linearStopSignal = "stop"

type LinearWebhookServiceInterface interface {
	RegisterAgentSession(ctx context.Context, input *RegisterAgentSessionInput) error
	RouteAgentSessionPrompt(ctx context.Context, input *RouteAgentSessionPromptInput) error
	// StartUnblockedAgentRuns checks the blocking issues of each blocked run again, and starts each run that no open issue blocks.
	StartUnblockedAgentRuns(ctx context.Context, input *StartUnblockedAgentRunsInput) error
}

type LinearWebhookService struct {
	inputValidator                *validator.Validator
	appLogger                     *logger.Logger
	unitOfWork                    repos.UnitOfWorkInterface
	webhookDeliveryReadRepo       webhookDeliveryRepo.WebhookDeliveryReadRepoInterface
	webhookDeliveryWriteRepo      webhookDeliveryRepo.WebhookDeliveryWriteRepoInterface
	projectReadRepo               projectRepo.ProjectReadRepoInterface
	issueReadRepo                 issueRepo.IssueReadRepoInterface
	issueWriteRepo                issueRepo.IssueWriteRepoInterface
	agentSessionReadRepo          agentSessionRepo.AgentSessionReadRepoInterface
	agentSessionWriteRepo         agentSessionRepo.AgentSessionWriteRepoInterface
	receivedIssueHandoffReadRepo  receivedIssueHandoffRepo.ReceivedIssueHandoffReadRepoInterface
	receivedIssueHandoffWriteRepo receivedIssueHandoffRepo.ReceivedIssueHandoffWriteRepoInterface
	linearReadClient              infra.LinearClientInterface
	linearClientRegistry          infra.LinearClientRegistryInterface
	agentRunService               agentRunServicePackage.AgentRunServiceInterface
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
	receivedIssueHandoffReadRepo receivedIssueHandoffRepo.ReceivedIssueHandoffReadRepoInterface,
	receivedIssueHandoffWriteRepo receivedIssueHandoffRepo.ReceivedIssueHandoffWriteRepoInterface,
	linearReadClient infra.LinearClientInterface,
	linearClientRegistry infra.LinearClientRegistryInterface,
	agentRunService agentRunServicePackage.AgentRunServiceInterface,
) *LinearWebhookService {
	return &LinearWebhookService{
		inputValidator:                inputValidator,
		appLogger:                     appLogger,
		unitOfWork:                    unitOfWork,
		webhookDeliveryReadRepo:       webhookDeliveryReadRepo,
		webhookDeliveryWriteRepo:      webhookDeliveryWriteRepo,
		projectReadRepo:               projectReadRepo,
		issueReadRepo:                 issueReadRepo,
		issueWriteRepo:                issueWriteRepo,
		agentSessionReadRepo:          agentSessionReadRepo,
		agentSessionWriteRepo:         agentSessionWriteRepo,
		receivedIssueHandoffReadRepo:  receivedIssueHandoffReadRepo,
		receivedIssueHandoffWriteRepo: receivedIssueHandoffWriteRepo,
		linearReadClient:              linearReadClient,
		linearClientRegistry:          linearClientRegistry,
		agentRunService:               agentRunService,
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
		linearWebhookService.appLogger.Info().
			Str("delivery_uuid", input.DeliveryUuid).
			Msg("linear webhook already processed")

		return nil
	}

	if input.LinearIssueUuid == "" {
		linearWebhookService.appLogger.Warn().
			Str("linear_agent_session_uuid", input.LinearAgentSessionUuid).
			Msg("linear agent session has no issue, so the bridge ignores it")

		linearWebhookService.postAgentActivityOrLogFailure(
			ctx,
			input.AgentKind,
			input.LinearAgentSessionUuid,
			&infra.LinearAgentActivityContent{
				Type: infra.ErrorLinearAgentActivityTypeEnum,
				Body: agentSessionWithoutIssueMessage,
			},
		)

		return nil
	}

	existingIssue, err := linearWebhookService.issueReadRepo.GetIssueByLinearIssueUuid(ctx, input.LinearIssueUuid)
	if err != nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	if input.StartedByAssignment && existingIssue != nil && existingIssue.MainAgentSessionUuid != nil {
		mainAgentSession, err := linearWebhookService.agentSessionReadRepo.GetAgentSessionByUuid(ctx, *existingIssue.MainAgentSessionUuid)
		if err != nil {
			return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
		}

		issueHasAgentRun, err := linearWebhookService.agentRunService.IssueHasAgentRun(ctx, &agentRunServicePackage.IssueHasAgentRunInput{
			IssueUuid: existingIssue.Uuid,
			AgentKind: input.AgentKind,
		})
		if err != nil {
			return err
		}

		issueBelongsToAgent := mainAgentSession != nil && mainAgentSession.AgentKind == input.AgentKind

		if issueBelongsToAgent && issueHasAgentRun {
			err := linearWebhookService.webhookDeliveryWriteRepo.CreateWebhookDelivery(ctx, &webhookDeliveryModel.WebhookDelivery{
				Provider:     webhookDeliveryModel.LinearWebhookProviderEnum,
				DeliveryUuid: input.DeliveryUuid,
				ReceivedAt:   time.Now(),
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

			waitingRunIsRetried, err := linearWebhookService.agentRunService.RetryUsageLimitedAgentRun(ctx, &agentRunServicePackage.RetryUsageLimitedAgentRunInput{
				IssueUuid: existingIssue.Uuid,
				AgentKind: input.AgentKind,
			})
			if err != nil {
				return err
			}

			assignmentReply := issueAlreadyInWorkMessage
			if waitingRunIsRetried {
				assignmentReply = usageLimitRetriedMessage
			}

			linearWebhookService.appLogger.Info().
				Str("issue_identifier", input.IssueIdentifier).
				Str("agent_kind", string(input.AgentKind)).
				Str("linear_agent_session_uuid", input.LinearAgentSessionUuid).
				Bool("waiting_run_retried", waitingRunIsRetried).
				Msg("the agent already has a run on the assigned issue, so the bridge starts no second run")

			linearWebhookService.postAgentActivityOrLogFailure(
				ctx,
				input.AgentKind,
				input.LinearAgentSessionUuid,
				&infra.LinearAgentActivityContent{
					Type: infra.ResponseLinearAgentActivityTypeEnum,
					Body: assignmentReply,
				},
			)

			return nil
		}
	}

	newIssue := &issueModel.Issue{
		Uuid:            uuid.NewString(),
		LinearIssueUuid: input.LinearIssueUuid,
		Identifier:      input.IssueIdentifier,
		Title:           input.IssueTitle,
	}

	if existingIssue == nil {
		project, projectRefusalMessage, err := linearWebhookService.findProjectOfNewIssue(ctx, input)
		if err != nil {
			return err
		}

		if project == nil {
			linearWebhookService.postAgentActivityOrLogFailure(
				ctx,
				input.AgentKind,
				input.LinearAgentSessionUuid,
				&infra.LinearAgentActivityContent{
					Type: infra.ErrorLinearAgentActivityTypeEnum,
					Body: projectRefusalMessage,
				},
			)

			return nil
		}

		newIssue.ProjectUuid = project.Uuid
	}

	openBlockingIssueIdentifiers, err := linearWebhookService.listOpenBlockingIssueIdentifiers(ctx, input.AgentKind, input.LinearIssueUuid)
	if err != nil {
		return services.Internal(sentinel_errors.LinearIssueLookupFailedErrCategory, err)
	}

	newAgentSession := &agentSessionModel.AgentSession{
		Uuid:                   uuid.NewString(),
		AgentKind:              input.AgentKind,
		LinearAgentSessionUuid: input.LinearAgentSessionUuid,
	}

	// A new mention of the same agent continues the CLI session of its newest earlier session on the issue.
	if existingIssue != nil {
		earlierAgentSession, err := linearWebhookService.agentSessionReadRepo.GetNewestAgentSessionWithCliSession(ctx, existingIssue.Uuid, input.AgentKind)
		if err != nil {
			return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
		}

		if earlierAgentSession != nil {
			newAgentSession.CliSessionId = earlierAgentSession.CliSessionId
		}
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
		Bool("continues_cli_session", newAgentSession.CliSessionId != nil).
		Msg("agent session registered")

	sessionStartActivity := &infra.LinearAgentActivityContent{
		Type: infra.ThoughtLinearAgentActivityTypeEnum,
		Body: agentSessionStartedMessage,
	}

	if len(openBlockingIssueIdentifiers) > 0 {
		sessionStartActivity.Body = fmt.Sprintf(blockedIssueMessageFormat, strings.Join(openBlockingIssueIdentifiers, ", "))
	}

	linearWebhookService.postAgentActivityOrLogFailure(ctx, input.AgentKind, input.LinearAgentSessionUuid, sessionStartActivity)

	agentRunPrompt := input.PromptContext
	if agentRunPrompt == "" {
		agentRunPrompt = fmt.Sprintf("Work on Linear issue %s: %s", input.IssueIdentifier, input.IssueTitle)
	}

	takesOverHandoff := existingIssue != nil &&
		existingIssue.HandoffDocument != nil &&
		existingIssue.HandoffAgentKind != nil &&
		*existingIssue.HandoffAgentKind != input.AgentKind

	if takesOverHandoff {
		agentRunPrompt += fmt.Sprintf(delegatedHandoffPromptFormat, *existingIssue.HandoffAgentKind, *existingIssue.HandoffDocument)
	}

	receivedIssueHandoff, err := linearWebhookService.receivedIssueHandoffReadRepo.GetReceivedIssueHandoffByLinearIssueUuid(ctx, input.LinearIssueUuid)
	if err != nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	if receivedIssueHandoff != nil {
		agentRunPrompt += fmt.Sprintf(movedIssueHandoffPromptFormat, receivedIssueHandoff.HandoffDocument)
	}

	newAgentRunInput := &agentRunServicePackage.StartAgentRunInput{
		AgentSessionUuid:       newAgentSession.Uuid,
		AgentKind:              input.AgentKind,
		LinearAgentSessionUuid: input.LinearAgentSessionUuid,
		IssueUuid:              newAgentSession.IssueUuid,
		Prompt:                 agentRunPrompt,
		ResumeCliSession:       newAgentSession.CliSessionId != nil,
	}

	if len(openBlockingIssueIdentifiers) > 0 {
		err = linearWebhookService.agentRunService.StoreBlockedAgentRun(ctx, newAgentRunInput)
	} else {
		err = linearWebhookService.agentRunService.StartAgentRun(ctx, newAgentRunInput)
	}

	if err != nil {
		return err
	}

	if len(openBlockingIssueIdentifiers) > 0 {
		linearWebhookService.appLogger.Info().
			Str("issue_identifier", input.IssueIdentifier).
			Strs("open_blocking_issues", openBlockingIssueIdentifiers).
			Msg("the issue is blocked, so its agent run waits")
	}

	issueHasAssigneeOrDelegate, err := linearWebhookService.linearClientRegistry.IssueHasAssigneeOrDelegate(ctx, input.AgentKind, input.LinearIssueUuid)
	if err != nil {
		linearWebhookService.appLogger.Error().
			Err(err).
			Str("issue_identifier", input.IssueIdentifier).
			Msg("failed to read the assignee and the delegate of the issue")
	} else if !issueHasAssigneeOrDelegate {
		err := linearWebhookService.linearClientRegistry.DelegateIssueToApp(ctx, input.AgentKind, input.LinearIssueUuid)
		if err != nil {
			linearWebhookService.appLogger.Error().
				Err(err).
				Str("issue_identifier", input.IssueIdentifier).
				Msg("failed to delegate the issue to the agent")
		} else {
			linearWebhookService.appLogger.Info().
				Str("issue_identifier", input.IssueIdentifier).
				Str("agent_kind", string(input.AgentKind)).
				Msg("issue delegated to the agent")
		}
	}

	// The handoff is used once.
	if takesOverHandoff {
		if err := linearWebhookService.issueWriteRepo.ClearIssueHandoff(ctx, existingIssue.Uuid); err != nil {
			return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
		}

		linearWebhookService.appLogger.Info().
			Str("issue_identifier", input.IssueIdentifier).
			Str("handoff_agent_kind", string(*existingIssue.HandoffAgentKind)).
			Msg("agent session takes over the handoff of the other agent")
	}

	// The handoff of the old computer is used once.
	if receivedIssueHandoff != nil {
		if err := linearWebhookService.receivedIssueHandoffWriteRepo.DeleteReceivedIssueHandoff(ctx, input.LinearIssueUuid); err != nil {
			return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
		}

		linearWebhookService.appLogger.Info().
			Str("issue_identifier", input.IssueIdentifier).
			Msg("agent session takes over the handoff of the old computer")
	}

	return nil
}

// findProjectOfNewIssue returns the set-up project of the issue, or no project and the message that refuses the issue.
func (linearWebhookService *LinearWebhookService) findProjectOfNewIssue(ctx context.Context, input *RegisterAgentSessionInput) (*projectModel.Project, string, error) {
	linearProjectUuid, err := linearWebhookService.linearReadClient.GetIssueProjectUuid(ctx, input.LinearIssueUuid)
	if err != nil {
		return nil, "", services.Internal(sentinel_errors.LinearIssueLookupFailedErrCategory, err)
	}

	if linearProjectUuid == "" {
		linearWebhookService.appLogger.Warn().
			Str("issue_identifier", input.IssueIdentifier).
			Msg("linear issue is in no project, so the bridge ignores it")

		return nil, issueWithoutProjectMessage, nil
	}

	project, err := linearWebhookService.projectReadRepo.GetProjectByLinearProjectUuid(ctx, linearProjectUuid)
	if err != nil {
		return nil, "", services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	if project == nil {
		linearWebhookService.appLogger.Warn().
			Str("issue_identifier", input.IssueIdentifier).
			Str("linear_project_uuid", linearProjectUuid).
			Msg("the project of the linear issue is not set up, so the bridge ignores it")

		return nil, projectNotSetUpMessage, nil
	}

	return project, "", nil
}

// RouteAgentSessionPrompt continues the CLI session of the agent session in which the person wrote, and registers an unknown session that has text.
func (linearWebhookService *LinearWebhookService) RouteAgentSessionPrompt(ctx context.Context, input *RouteAgentSessionPromptInput) error {
	if err := linearWebhookService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidWebhookInputErrCategory,
			sentinel_errors.InvalidWebhookInputErrMessage,
			err,
		)
	}

	agentSession, err := linearWebhookService.agentSessionReadRepo.GetAgentSessionByLinearAgentSessionUuid(ctx, input.LinearAgentSessionUuid)
	if err != nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	sessionMovedHere := agentSession == nil &&
		input.LinearIssueUuid != "" &&
		input.Signal != linearStopSignal &&
		strings.TrimSpace(input.PromptBody) != ""

	if sessionMovedHere {
		linearWebhookService.appLogger.Info().
			Str("linear_agent_session_uuid", input.LinearAgentSessionUuid).
			Str("issue_identifier", input.IssueIdentifier).
			Msg("linear prompt is for an agent session of another computer, so the bridge registers the session")

		return linearWebhookService.RegisterAgentSession(ctx, &RegisterAgentSessionInput{
			AgentKind:              input.AgentKind,
			DeliveryUuid:           input.DeliveryUuid,
			LinearAgentSessionUuid: input.LinearAgentSessionUuid,
			LinearIssueUuid:        input.LinearIssueUuid,
			IssueIdentifier:        input.IssueIdentifier,
			IssueTitle:             input.IssueTitle,
			PromptContext:          fmt.Sprintf(linearFollowUpPromptFormat, input.PromptBody),
		})
	}

	err = linearWebhookService.webhookDeliveryWriteRepo.CreateWebhookDelivery(ctx, &webhookDeliveryModel.WebhookDelivery{
		Provider:     webhookDeliveryModel.LinearWebhookProviderEnum,
		DeliveryUuid: input.DeliveryUuid,
		ReceivedAt:   time.Now(),
	})
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		linearWebhookService.appLogger.Info().
			Str("delivery_uuid", input.DeliveryUuid).
			Msg("linear webhook already processed")

		return nil
	}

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

	linearWebhookService.appLogger.Debug().
		Str("linear_agent_session_uuid", input.LinearAgentSessionUuid).
		Str("signal", input.Signal).
		Int("prompt_body_length", len(input.PromptBody)).
		Msg("linear prompt received")

	if input.Signal == linearStopSignal {
		linearWebhookService.appLogger.Info().
			Str("issue_identifier", issue.Identifier).
			Str("agent_session_uuid", agentSession.Uuid).
			Msg("linear stop signal routed")

		return linearWebhookService.agentRunService.StopAgentRuns(ctx, &agentRunServicePackage.StopAgentRunsInput{
			AgentSessionUuid:       agentSession.Uuid,
			AgentKind:              agentSession.AgentKind,
			LinearAgentSessionUuid: input.LinearAgentSessionUuid,
			IssueUuid:              issue.Uuid,
		})
	}

	if strings.TrimSpace(input.PromptBody) == "" {
		linearWebhookService.appLogger.Info().
			Str("issue_identifier", issue.Identifier).
			Str("signal", input.Signal).
			Msg("linear prompt has no message for the agent, so the bridge ignores it")

		return nil
	}

	blockedAgentRuns, err := linearWebhookService.agentRunService.ListBlockedAgentRuns(ctx)
	if err != nil {
		return err
	}

	blockedAgentRunIndex := slices.IndexFunc(blockedAgentRuns, func(blockedAgentRun agentRunServicePackage.BlockedAgentRunOutput) bool {
		return blockedAgentRun.AgentSessionUuid == agentSession.Uuid
	})

	if blockedAgentRunIndex >= 0 {
		openBlockingIssueIdentifiers, err := linearWebhookService.startBlockedAgentRunWithoutOpenBlockers(ctx, &blockedAgentRuns[blockedAgentRunIndex])
		if err != nil {
			return err
		}

		if len(openBlockingIssueIdentifiers) > 0 {
			linearWebhookService.appLogger.Info().
				Str("issue_identifier", issue.Identifier).
				Strs("open_blocking_issues", openBlockingIssueIdentifiers).
				Msg("linear prompt is for a blocked agent run, so the agent does not start")

			linearWebhookService.postAgentActivityOrLogFailure(
				ctx,
				agentSession.AgentKind,
				input.LinearAgentSessionUuid,
				&infra.LinearAgentActivityContent{
					Type: infra.ThoughtLinearAgentActivityTypeEnum,
					Body: fmt.Sprintf(blockedIssueMessageFormat, strings.Join(openBlockingIssueIdentifiers, ", ")),
				},
			)

			return nil
		}
	}

	linearWebhookService.appLogger.Info().
		Str("issue_identifier", issue.Identifier).
		Str("prompted_agent_session_uuid", agentSession.Uuid).
		Interface("main_agent_session_uuid", issue.MainAgentSessionUuid).
		Msg("linear prompt routed")

	return linearWebhookService.agentRunService.StartAgentRun(ctx, &agentRunServicePackage.StartAgentRunInput{
		AgentSessionUuid:       agentSession.Uuid,
		AgentKind:              agentSession.AgentKind,
		LinearAgentSessionUuid: input.LinearAgentSessionUuid,
		IssueUuid:              issue.Uuid,
		Prompt:                 fmt.Sprintf(linearFollowUpPromptFormat, input.PromptBody),
		ResumeCliSession:       true,
	})
}

func (linearWebhookService *LinearWebhookService) StartUnblockedAgentRuns(ctx context.Context, input *StartUnblockedAgentRunsInput) error {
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
		linearWebhookService.appLogger.Info().
			Str("delivery_uuid", input.DeliveryUuid).
			Msg("linear webhook already processed")

		return nil
	}

	blockedAgentRuns, err := linearWebhookService.agentRunService.ListBlockedAgentRuns(ctx)
	if err != nil {
		return err
	}

	startedAgentRunCount := 0

	for blockedAgentRunIndex := range blockedAgentRuns {
		blockedAgentRun := &blockedAgentRuns[blockedAgentRunIndex]

		if blockedAgentRun.LinearIssueUuid == input.FinishedLinearIssueUuid {
			if err := linearWebhookService.agentRunService.StopIssueAgentRuns(ctx, &agentRunServicePackage.StopIssueAgentRunsInput{
				IssueUuid: blockedAgentRun.IssueUuid,
				StopReply: finishedBlockedIssueStopMessage,
			}); err != nil {
				linearWebhookService.appLogger.Error().
					Err(err).
					AnErr("original_error", errors.Unwrap(err)).
					Str("issue_identifier", blockedAgentRun.IssueIdentifier).
					Msg("failed to remove the blocked agent run of the finished issue")
			}

			continue
		}

		openBlockingIssueIdentifiers, err := linearWebhookService.startBlockedAgentRunWithoutOpenBlockers(ctx, blockedAgentRun)
		if err != nil {
			linearWebhookService.appLogger.Error().
				Err(err).
				AnErr("original_error", errors.Unwrap(err)).
				Str("issue_identifier", blockedAgentRun.IssueIdentifier).
				Str("agent_session_uuid", blockedAgentRun.AgentSessionUuid).
				Msg("failed to start the blocked agent run")

			continue
		}

		if len(openBlockingIssueIdentifiers) == 0 {
			startedAgentRunCount++
		}
	}

	err = linearWebhookService.webhookDeliveryWriteRepo.CreateWebhookDelivery(ctx, &webhookDeliveryModel.WebhookDelivery{
		Provider:     webhookDeliveryModel.LinearWebhookProviderEnum,
		DeliveryUuid: input.DeliveryUuid,
		ReceivedAt:   time.Now(),
	})
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return nil
	}

	if err != nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	linearWebhookService.appLogger.Info().
		Str("finished_issue_identifier", input.FinishedIssueIdentifier).
		Int("blocked_runs", len(blockedAgentRuns)).
		Int("started_runs", startedAgentRunCount).
		Msg("blocked agent runs checked after a finished issue")

	return nil
}

// startBlockedAgentRunWithoutOpenBlockers starts the blocked run when no open Linear issue blocks its issue, and returns the open blocking issues otherwise.
func (linearWebhookService *LinearWebhookService) startBlockedAgentRunWithoutOpenBlockers(ctx context.Context, blockedAgentRun *agentRunServicePackage.BlockedAgentRunOutput) ([]string, error) {
	openBlockingIssueIdentifiers, err := linearWebhookService.listOpenBlockingIssueIdentifiers(ctx, blockedAgentRun.AgentKind, blockedAgentRun.LinearIssueUuid)
	if err != nil {
		return nil, services.Internal(sentinel_errors.LinearIssueLookupFailedErrCategory, err)
	}

	if len(openBlockingIssueIdentifiers) > 0 {
		return openBlockingIssueIdentifiers, nil
	}

	err = linearWebhookService.agentRunService.StartBlockedAgentRun(ctx, &agentRunServicePackage.StartBlockedAgentRunInput{
		PendingAgentRunUuid: blockedAgentRun.PendingAgentRunUuid,
	})
	if err != nil {
		return nil, err
	}

	linearWebhookService.appLogger.Info().
		Str("issue_identifier", blockedAgentRun.IssueIdentifier).
		Str("agent_session_uuid", blockedAgentRun.AgentSessionUuid).
		Msg("no open issue blocks the issue any more, so its agent run starts")

	return nil, nil
}

// listOpenBlockingIssueIdentifiers reads the blocking issues as the app of agentKind, and returns those that are not completed or canceled.
func (linearWebhookService *LinearWebhookService) listOpenBlockingIssueIdentifiers(ctx context.Context, agentKind agentSessionModel.AgentKindEnum, linearIssueUuid string) ([]string, error) {
	blockingIssues, err := linearWebhookService.linearClientRegistry.ListBlockingIssues(ctx, agentKind, linearIssueUuid)
	if err != nil {
		return nil, err
	}

	openBlockingIssueIdentifiers := []string{}

	for _, blockingIssue := range blockingIssues {
		if blockingIssue.StateType == completedLinearStateType || blockingIssue.StateType == canceledLinearStateType {
			continue
		}

		openBlockingIssueIdentifiers = append(openBlockingIssueIdentifiers, blockingIssue.Identifier)
	}

	return openBlockingIssueIdentifiers, nil
}

// postAgentActivityOrLogFailure posts as the app of agentKind, and logs a failed post instead of failing the webhook.
func (linearWebhookService *LinearWebhookService) postAgentActivityOrLogFailure(
	ctx context.Context,
	agentKind agentSessionModel.AgentKindEnum,
	linearAgentSessionUuid string,
	activityContent *infra.LinearAgentActivityContent,
) {
	err := linearWebhookService.linearClientRegistry.CreateAgentActivity(
		ctx,
		agentKind,
		linearAgentSessionUuid,
		activityContent,
	)
	if err != nil {
		linearWebhookService.appLogger.Error().
			Err(err).
			Str("linear_agent_session_uuid", linearAgentSessionUuid).
			Msg("failed to post the agent activity to Linear")
	}
}
