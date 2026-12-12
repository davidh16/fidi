package github_webhook

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/davidh16/coding-agent-bridge/logger"
	issueModel "github.com/davidh16/coding-agent-bridge/models/issue"
	pullRequestModel "github.com/davidh16/coding-agent-bridge/models/pull_request"
	webhookDeliveryModel "github.com/davidh16/coding-agent-bridge/models/webhook_delivery"
	"github.com/davidh16/coding-agent-bridge/repos"
	issueRepo "github.com/davidh16/coding-agent-bridge/repos/issue"
	projectRepo "github.com/davidh16/coding-agent-bridge/repos/project"
	pullRequestRepo "github.com/davidh16/coding-agent-bridge/repos/pull_request"
	webhookDeliveryRepo "github.com/davidh16/coding-agent-bridge/repos/webhook_delivery"
	"github.com/davidh16/coding-agent-bridge/services"
	"github.com/davidh16/coding-agent-bridge/services/sentinel_errors"
	"github.com/davidh16/coding-agent-bridge/validator"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Matches a Linear issue identifier such as "ENG-123" inside a branch name.
var linearIssueIdentifierPattern = regexp.MustCompile(`[A-Za-z][A-Za-z0-9]*-[0-9]+`)

type GithubWebhookServiceInterface interface {
	RegisterPullRequest(ctx context.Context, input *RegisterPullRequestInput) error
	RoutePullRequestComment(ctx context.Context, input *RoutePullRequestCommentInput) error
}

type GithubWebhookService struct {
	inputValidator           *validator.Validator
	appLogger                *logger.Logger
	unitOfWork               repos.UnitOfWorkInterface
	webhookDeliveryReadRepo  webhookDeliveryRepo.WebhookDeliveryReadRepoInterface
	webhookDeliveryWriteRepo webhookDeliveryRepo.WebhookDeliveryWriteRepoInterface
	projectReadRepo          projectRepo.ProjectReadRepoInterface
	issueReadRepo            issueRepo.IssueReadRepoInterface
	pullRequestReadRepo      pullRequestRepo.PullRequestReadRepoInterface
	pullRequestWriteRepo     pullRequestRepo.PullRequestWriteRepoInterface
}

func NewGithubWebhookService(
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	unitOfWork repos.UnitOfWorkInterface,
	webhookDeliveryReadRepo webhookDeliveryRepo.WebhookDeliveryReadRepoInterface,
	webhookDeliveryWriteRepo webhookDeliveryRepo.WebhookDeliveryWriteRepoInterface,
	projectReadRepo projectRepo.ProjectReadRepoInterface,
	issueReadRepo issueRepo.IssueReadRepoInterface,
	pullRequestReadRepo pullRequestRepo.PullRequestReadRepoInterface,
	pullRequestWriteRepo pullRequestRepo.PullRequestWriteRepoInterface,
) *GithubWebhookService {
	return &GithubWebhookService{
		inputValidator:           inputValidator,
		appLogger:                appLogger,
		unitOfWork:               unitOfWork,
		webhookDeliveryReadRepo:  webhookDeliveryReadRepo,
		webhookDeliveryWriteRepo: webhookDeliveryWriteRepo,
		projectReadRepo:          projectReadRepo,
		issueReadRepo:            issueReadRepo,
		pullRequestReadRepo:      pullRequestReadRepo,
		pullRequestWriteRepo:     pullRequestWriteRepo,
	}
}

// RegisterPullRequest links a new pull request to the issue whose identifier is in the branch name.
func (githubWebhookService *GithubWebhookService) RegisterPullRequest(ctx context.Context, input *RegisterPullRequestInput) error {
	if err := githubWebhookService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidWebhookInputErrCategory,
			sentinel_errors.InvalidWebhookInputErrMessage,
			err,
		)
	}

	deliveryExists, err := githubWebhookService.webhookDeliveryReadRepo.WebhookDeliveryExists(
		ctx,
		webhookDeliveryModel.GithubWebhookProviderEnum,
		input.DeliveryUuid,
	)
	if err != nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	if deliveryExists {
		githubWebhookService.appLogger.Info().Str("delivery_uuid", input.DeliveryUuid).Msg("github webhook already processed")
		return nil
	}

	project, err := githubWebhookService.projectReadRepo.GetProjectByGithubRepository(ctx, input.RepositoryFullName)
	if err != nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	if project == nil {
		githubWebhookService.appLogger.Warn().
			Str("repository", input.RepositoryFullName).
			Msg("the repository of the pull request is in no project, so the bridge ignores it")

		return nil
	}

	var linkedIssue *issueModel.Issue

	for _, issueIdentifierCandidate := range linearIssueIdentifierPattern.FindAllString(input.BranchName, -1) {
		linkedIssue, err = githubWebhookService.issueReadRepo.GetIssueByProjectAndIdentifier(ctx, project.Uuid, issueIdentifierCandidate)
		if err != nil {
			return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
		}

		if linkedIssue != nil {
			break
		}
	}

	if linkedIssue == nil {
		githubWebhookService.appLogger.Warn().
			Str("repository", input.RepositoryFullName).
			Str("branch", input.BranchName).
			Msg("the branch of the pull request names no known issue, so the bridge ignores it")

		return nil
	}

	newPullRequest := &pullRequestModel.PullRequest{
		Uuid:                     uuid.NewString(),
		ProjectUuid:              project.Uuid,
		IssueUuid:                linkedIssue.Uuid,
		OpenedByAgentSessionUuid: linkedIssue.MainAgentSessionUuid,
		Number:                   input.PullRequestNumber,
		Branch:                   input.BranchName,
	}

	err = githubWebhookService.unitOfWork.RunInTransaction(ctx, func(tx *gorm.DB) error {
		err := githubWebhookService.webhookDeliveryWriteRepo.WithTx(tx).CreateWebhookDelivery(ctx, &webhookDeliveryModel.WebhookDelivery{
			Provider:     webhookDeliveryModel.GithubWebhookProviderEnum,
			DeliveryUuid: input.DeliveryUuid,
			ReceivedAt:   time.Now(),
		})
		if err != nil {
			return err
		}

		return githubWebhookService.pullRequestWriteRepo.WithTx(tx).CreatePullRequest(ctx, newPullRequest)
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

	githubWebhookService.appLogger.Info().
		Str("repository", input.RepositoryFullName).
		Int("pull_request_number", input.PullRequestNumber).
		Str("issue_identifier", linkedIssue.Identifier).
		Msg("pull request registered")

	return nil
}

// RoutePullRequestComment finds the main session of the issue that a pull request comment belongs to.
func (githubWebhookService *GithubWebhookService) RoutePullRequestComment(ctx context.Context, input *RoutePullRequestCommentInput) error {
	if err := githubWebhookService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidWebhookInputErrCategory,
			sentinel_errors.InvalidWebhookInputErrMessage,
			err,
		)
	}

	err := githubWebhookService.webhookDeliveryWriteRepo.CreateWebhookDelivery(ctx, &webhookDeliveryModel.WebhookDelivery{
		Provider:     webhookDeliveryModel.GithubWebhookProviderEnum,
		DeliveryUuid: input.DeliveryUuid,
		ReceivedAt:   time.Now(),
	})
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		githubWebhookService.appLogger.Info().Str("delivery_uuid", input.DeliveryUuid).Msg("github webhook already processed")
		return nil
	}

	if err != nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	project, err := githubWebhookService.projectReadRepo.GetProjectByGithubRepository(ctx, input.RepositoryFullName)
	if err != nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	if project == nil {
		githubWebhookService.appLogger.Warn().
			Str("repository", input.RepositoryFullName).
			Msg("the repository of the comment is in no project, so the bridge ignores it")

		return nil
	}

	pullRequest, err := githubWebhookService.pullRequestReadRepo.GetPullRequestByProjectAndNumber(ctx, project.Uuid, input.PullRequestNumber)
	if err != nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	if pullRequest == nil {
		githubWebhookService.appLogger.Warn().
			Str("repository", input.RepositoryFullName).
			Int("pull_request_number", input.PullRequestNumber).
			Msg("the comment is on a pull request that the bridge does not know, so the bridge ignores it")

		return nil
	}

	issue, err := githubWebhookService.issueReadRepo.GetIssueByUuid(ctx, pullRequest.IssueUuid)
	if err != nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, err)
	}

	githubWebhookService.appLogger.Info().
		Str("event_name", input.EventName).
		Str("sender_login", input.SenderLogin).
		Int("pull_request_number", input.PullRequestNumber).
		Str("issue_identifier", issue.Identifier).
		Interface("main_agent_session_uuid", issue.MainAgentSessionUuid).
		Msg("pull request comment routed")

	return nil
}
