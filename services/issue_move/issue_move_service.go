package issue_move

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"
	receivedIssueHandoffModel "github.com/davidh16/fidi/models/received_issue_handoff"
	issueRepo "github.com/davidh16/fidi/repos/issue"
	projectRepo "github.com/davidh16/fidi/repos/project"
	receivedIssueHandoffRepo "github.com/davidh16/fidi/repos/received_issue_handoff"
	"github.com/davidh16/fidi/services"
	agentRunServicePackage "github.com/davidh16/fidi/services/agent_run"
	"github.com/davidh16/fidi/services/sentinel_errors"
	"github.com/davidh16/fidi/validator"
)

// The bridge gives git this long to bring the local branch of an issue that moved back up to date.
const localBranchUpdateTimeout = time.Minute

type IssueMoveServiceInterface interface {
	// StartIssueHandover hands the issue over in the background, and then sends the handoff to the relay.
	// An issue that this computer does not know gets an empty handoff at once.
	StartIssueHandover(ctx context.Context, input *StartIssueHandoverInput) error
	// ReceiveIssueHandover stores the handoff for the next agent session of the issue,
	// and brings the local branch of the issue up to date with the pushed branch.
	ReceiveIssueHandover(ctx context.Context, input *ReceiveIssueHandoverInput) error
}

type IssueMoveService struct {
	inputValidator                *validator.Validator
	appLogger                     *logger.Logger
	projectReadRepo               projectRepo.ProjectReadRepoInterface
	issueReadRepo                 issueRepo.IssueReadRepoInterface
	receivedIssueHandoffWriteRepo receivedIssueHandoffRepo.ReceivedIssueHandoffWriteRepoInterface
	gitClient                     infra.GitClientInterface
	webhookRelayOutbox            infra.WebhookRelayOutboxInterface
	agentRunService               agentRunServicePackage.AgentRunServiceInterface
}

func NewIssueMoveService(
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	projectReadRepo projectRepo.ProjectReadRepoInterface,
	issueReadRepo issueRepo.IssueReadRepoInterface,
	receivedIssueHandoffWriteRepo receivedIssueHandoffRepo.ReceivedIssueHandoffWriteRepoInterface,
	gitClient infra.GitClientInterface,
	webhookRelayOutbox infra.WebhookRelayOutboxInterface,
	agentRunService agentRunServicePackage.AgentRunServiceInterface,
) *IssueMoveService {
	return &IssueMoveService{
		inputValidator:                inputValidator,
		appLogger:                     appLogger,
		projectReadRepo:               projectReadRepo,
		issueReadRepo:                 issueReadRepo,
		receivedIssueHandoffWriteRepo: receivedIssueHandoffWriteRepo,
		gitClient:                     gitClient,
		webhookRelayOutbox:            webhookRelayOutbox,
		agentRunService:               agentRunService,
	}
}

func (issueMoveService *IssueMoveService) StartIssueHandover(ctx context.Context, input *StartIssueHandoverInput) error {
	if err := issueMoveService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidIssueMoveInputErrCategory,
			sentinel_errors.InvalidIssueMoveInputErrMessage,
			err,
		)
	}

	issue, err := issueMoveService.issueReadRepo.GetIssueByLinearIssueUuid(ctx, input.LinearIssueUuid)
	if err != nil {
		return services.Internal(sentinel_errors.IssueMoveStorageFailedErrCategory, err)
	}

	if issue == nil {
		issueMoveService.sendIssueHandoverOrLogFailure(input.LinearIssueUuid, "")
		return nil
	}

	go func() {
		handoffDocument, err := issueMoveService.agentRunService.HandOverIssue(&agentRunServicePackage.HandOverIssueInput{
			IssueUuid: issue.Uuid,
		})
		if err != nil {
			issueMoveService.appLogger.Error().
				Err(err).
				AnErr("original_error", errors.Unwrap(err)).
				Str("issue_identifier", issue.Identifier).
				Msg("handover of the moving issue failed, the relay gets no handoff")
		}

		issueMoveService.sendIssueHandoverOrLogFailure(input.LinearIssueUuid, handoffDocument)
	}()

	return nil
}

func (issueMoveService *IssueMoveService) ReceiveIssueHandover(ctx context.Context, input *ReceiveIssueHandoverInput) error {
	if err := issueMoveService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidIssueMoveInputErrCategory,
			sentinel_errors.InvalidIssueMoveInputErrMessage,
			err,
		)
	}

	if strings.TrimSpace(input.HandoffDocument) != "" {
		err := issueMoveService.receivedIssueHandoffWriteRepo.SaveReceivedIssueHandoff(ctx, &receivedIssueHandoffModel.ReceivedIssueHandoff{
			LinearIssueUuid: input.LinearIssueUuid,
			HandoffDocument: input.HandoffDocument,
			ReceivedAt:      time.Now(),
		})
		if err != nil {
			return services.Internal(sentinel_errors.IssueMoveStorageFailedErrCategory, err)
		}
	}

	issue, err := issueMoveService.issueReadRepo.GetIssueByLinearIssueUuid(ctx, input.LinearIssueUuid)
	if err != nil {
		return services.Internal(sentinel_errors.IssueMoveStorageFailedErrCategory, err)
	}

	issueMoveService.appLogger.Info().
		Str("linear_issue_uuid", input.LinearIssueUuid).
		Bool("has_handoff", input.HandoffDocument != "").
		Msg("issue moved to this computer")

	// Only an issue that worked on this computer before has a local branch.
	if issue == nil || issue.BranchName == nil {
		return nil
	}

	project, err := issueMoveService.projectReadRepo.GetProjectByUuid(ctx, issue.ProjectUuid)
	if err != nil {
		return services.Internal(sentinel_errors.IssueMoveStorageFailedErrCategory, err)
	}

	gitCtx, cancelGit := context.WithTimeout(ctx, localBranchUpdateTimeout)
	defer cancelGit()

	branchName := *issue.BranchName
	worktreeExists := false

	if issue.WorktreePath != nil {
		_, statErr := os.Stat(*issue.WorktreePath)
		worktreeExists = statErr == nil
	}

	// A branch in a worktree changes only in that worktree. Both commands refuse a change that is not a fast-forward.
	branchUpdateRepositoryPath := project.LocalRepositoryPath
	branchUpdateArgs := []string{"fetch", "origin", branchName + ":" + branchName}

	if worktreeExists {
		branchUpdateRepositoryPath = *issue.WorktreePath
		branchUpdateArgs = []string{"merge", "--ff-only", "origin/" + branchName}
	}

	_, err = issueMoveService.gitClient.RunGitCommand(gitCtx, project.LocalRepositoryPath, "fetch", "origin")
	if err == nil {
		_, err = issueMoveService.gitClient.RunGitCommand(gitCtx, branchUpdateRepositoryPath, branchUpdateArgs...)
	}

	if err != nil {
		issueMoveService.appLogger.Warn().
			Err(err).
			Str("issue_identifier", issue.Identifier).
			Msg("the local branch of the moved issue is not up to date with the pushed branch")
	}

	return nil
}

func (issueMoveService *IssueMoveService) sendIssueHandoverOrLogFailure(linearIssueUuid string, handoffDocument string) {
	if err := issueMoveService.webhookRelayOutbox.SendIssueHandover(linearIssueUuid, handoffDocument); err != nil {
		issueMoveService.appLogger.Error().
			Err(err).
			Str("linear_issue_uuid", linearIssueUuid).
			Msg("failed to send the handoff to the relay")
	}
}
