package github_webhook

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"
	issueModel "github.com/davidh16/fidi/models/issue"
	pullRequestModel "github.com/davidh16/fidi/models/pull_request"
	webhookDeliveryModel "github.com/davidh16/fidi/models/webhook_delivery"
	"github.com/davidh16/fidi/repos"
	agentSessionRepo "github.com/davidh16/fidi/repos/agent_session"
	issueRepo "github.com/davidh16/fidi/repos/issue"
	projectRepo "github.com/davidh16/fidi/repos/project"
	pullRequestRepo "github.com/davidh16/fidi/repos/pull_request"
	webhookDeliveryRepo "github.com/davidh16/fidi/repos/webhook_delivery"
	"github.com/davidh16/fidi/services"
	agentRunServicePackage "github.com/davidh16/fidi/services/agent_run"
	"github.com/davidh16/fidi/services/sentinel_errors"
	"github.com/davidh16/fidi/validator"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// The verbs take the pull request number and the comments.
const pullRequestCommentsPromptFormat = `New comments on pull request #%d:

%s

Work on the comments, and push your changes to the branch of the pull request. When a comment asks a question, answer it on the pull request with "gh pr comment".`

const pullRequestCommentSeparator = "\n\n---\n\n"

const allowedGithubLoginsSettingName = "GITHUB_ALLOWED_LOGINS"

const maxGithubLoginLength = 39

// Matches a Linear issue identifier such as "ENG-123" inside a branch name.
var linearIssueIdentifierPattern = regexp.MustCompile(`[A-Za-z][A-Za-z0-9]*-[0-9]+`)

// Matches a lowercase GitHub login: letters and digits, with single hyphens between them.
var githubLoginPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

type GithubWebhookServiceInterface interface {
	RegisterPullRequest(ctx context.Context, input *RegisterPullRequestInput) error
	RoutePullRequestComment(ctx context.Context, input *RoutePullRequestCommentInput) error
	HandOverCollectedPullRequestComments(ctx context.Context)
	GetAllowedGithubLogins(ctx context.Context) []string
	SaveAllowedGithubLogins(ctx context.Context, input *SaveAllowedGithubLoginsInput) ([]string, error)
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
	agentSessionReadRepo     agentSessionRepo.AgentSessionReadRepoInterface
	agentRunService          agentRunServicePackage.AgentRunServiceInterface
	bridgeSettingsClient     infra.BridgeSettingsClientInterface
	// Empty lets no comment reach an agent.
	allowedGithubLogins      map[string]struct{}
	allowedGithubLoginsMutex sync.RWMutex
	commentCollector         *pullRequestCommentCollector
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
	agentSessionReadRepo agentSessionRepo.AgentSessionReadRepoInterface,
	agentRunService agentRunServicePackage.AgentRunServiceInterface,
	bridgeSettingsClient infra.BridgeSettingsClientInterface,
	pullRequestCommentCollectionWait time.Duration,
) *GithubWebhookService {
	allowedGithubLogins := map[string]struct{}{}

	// GITHUB_ALLOWED_LOGINS is a list of GitHub logins such as "davidh16,octocat", separated by commas or spaces.
	for _, allowedGithubLogin := range splitGithubLogins(bridgeSettingsClient.ReadSetting(allowedGithubLoginsSettingName)) {
		allowedGithubLogins[allowedGithubLogin] = struct{}{}
	}

	return &GithubWebhookService{
		agentSessionReadRepo:     agentSessionReadRepo,
		agentRunService:          agentRunService,
		bridgeSettingsClient:     bridgeSettingsClient,
		allowedGithubLogins:      allowedGithubLogins,
		commentCollector:         newPullRequestCommentCollector(pullRequestCommentCollectionWait),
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
		BranchName:               input.BranchName,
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

// RoutePullRequestComment sends a comment of an allowed person to the main session of the issue of the pull request.
func (githubWebhookService *GithubWebhookService) RoutePullRequestComment(ctx context.Context, input *RoutePullRequestCommentInput) error {
	if err := githubWebhookService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidWebhookInputErrCategory,
			sentinel_errors.InvalidWebhookInputErrMessage,
			err,
		)
	}

	githubWebhookService.allowedGithubLoginsMutex.RLock()
	_, senderIsAllowed := githubWebhookService.allowedGithubLogins[strings.ToLower(input.SenderLogin)]
	githubWebhookService.allowedGithubLoginsMutex.RUnlock()

	if input.SenderIsBot || !senderIsAllowed || strings.TrimSpace(input.CommentBody) == "" {
		githubWebhookService.appLogger.Info().
			Str("event_name", input.EventName).
			Str("sender_login", input.SenderLogin).
			Bool("sender_is_bot", input.SenderIsBot).
			Bool("sender_is_allowed", senderIsAllowed).
			Msg("pull request comment is not for an agent, so the bridge ignores it")

		return nil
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

	if issue.MainAgentSessionUuid == nil {
		githubWebhookService.appLogger.Warn().
			Str("issue_identifier", issue.Identifier).
			Msg("the issue of the pull request has no main agent session, so the bridge ignores the comment")

		return nil
	}

	mainAgentSession, err := githubWebhookService.agentSessionReadRepo.GetAgentSessionByUuid(ctx, *issue.MainAgentSessionUuid)
	if err != nil || mainAgentSession == nil {
		return services.Internal(sentinel_errors.WebhookStorageFailedErrCategory, errors.Join(errors.New("read the main agent session"), err))
	}

	formattedComment := fmt.Sprintf(
		"Comment by @%s (%s):\n%s",
		input.SenderLogin,
		input.CommentUrl,
		input.CommentBody,
	)

	if input.CommentFilePath != "" {
		formattedComment = fmt.Sprintf(
			"Comment by @%s on %s, line %d (%s):\n%s",
			input.SenderLogin,
			input.CommentFilePath,
			input.CommentLineNumber,
			input.CommentUrl,
			input.CommentBody,
		)
	}

	if input.ReviewState != "" {
		formattedComment = fmt.Sprintf(
			"Review by @%s with state %s (%s):\n%s",
			input.SenderLogin,
			input.ReviewState,
			input.CommentUrl,
			input.CommentBody,
		)
	}

	githubWebhookService.appLogger.Info().
		Str("event_name", input.EventName).
		Str("sender_login", input.SenderLogin).
		Int("pull_request_number", input.PullRequestNumber).
		Str("issue_identifier", issue.Identifier).
		Str("main_agent_session_uuid", mainAgentSession.Uuid).
		Msg("pull request comment routed")

	// The comments start the run after the webhook request ends.
	collectionCtx := context.WithoutCancel(ctx)

	githubWebhookService.commentCollector.addComment(pullRequest.Uuid, formattedComment, func(formattedComments []string) {
		err := githubWebhookService.agentRunService.StartAgentRun(collectionCtx, &agentRunServicePackage.StartAgentRunInput{
			AgentSessionUuid:       mainAgentSession.Uuid,
			AgentKind:              mainAgentSession.AgentKind,
			LinearAgentSessionUuid: mainAgentSession.LinearAgentSessionUuid,
			IssueUuid:              issue.Uuid,
			Prompt:                 fmt.Sprintf(pullRequestCommentsPromptFormat, input.PullRequestNumber, strings.Join(formattedComments, pullRequestCommentSeparator)),
			ResumeCliSession:       true,
		})
		if err != nil {
			githubWebhookService.appLogger.Error().
				Err(err).
				Int("pull_request_number", input.PullRequestNumber).
				Msg("failed to start the agent run for the pull request comments")
		}
	})

	return nil
}

// HandOverCollectedPullRequestComments sends the waiting comments to the agents now, when the bridge stops.
func (githubWebhookService *GithubWebhookService) HandOverCollectedPullRequestComments(ctx context.Context) {
	githubWebhookService.commentCollector.collectAllCommentsNow()
}

// GetAllowedGithubLogins returns the logins whose pull request comments reach the agents, in alphabetical order.
func (githubWebhookService *GithubWebhookService) GetAllowedGithubLogins(ctx context.Context) []string {
	githubWebhookService.allowedGithubLoginsMutex.RLock()
	defer githubWebhookService.allowedGithubLoginsMutex.RUnlock()

	return slices.Sorted(maps.Keys(githubWebhookService.allowedGithubLogins))
}

// SaveAllowedGithubLogins replaces and saves the allowed logins, and returns them in alphabetical order.
func (githubWebhookService *GithubWebhookService) SaveAllowedGithubLogins(ctx context.Context, input *SaveAllowedGithubLoginsInput) ([]string, error) {
	if err := githubWebhookService.inputValidator.Struct(input); err != nil {
		return nil, services.BadRequest(
			sentinel_errors.InvalidGithubLoginErrCategory,
			sentinel_errors.InvalidGithubLoginErrMessage,
			err,
		)
	}

	allowedGithubLogins := map[string]struct{}{}

	for _, allowedGithubLogin := range splitGithubLogins(input.AllowedGithubLoginsText) {
		if len(allowedGithubLogin) > maxGithubLoginLength || !githubLoginPattern.MatchString(allowedGithubLogin) {
			return nil, services.BadRequest(
				sentinel_errors.InvalidGithubLoginErrCategory,
				sentinel_errors.InvalidGithubLoginErrMessage,
				fmt.Errorf("login %q", allowedGithubLogin),
			)
		}

		allowedGithubLogins[allowedGithubLogin] = struct{}{}
	}

	savedGithubLogins := slices.Sorted(maps.Keys(allowedGithubLogins))
	allowedGithubLoginsSetting := strings.Join(savedGithubLogins, ",")

	if err := githubWebhookService.bridgeSettingsClient.SaveBridgeSettings(map[string]string{allowedGithubLoginsSettingName: allowedGithubLoginsSetting}); err != nil {
		return nil, services.Internal(sentinel_errors.AllowedGithubLoginsStorageFailedErrCategory, err)
	}

	if err := githubWebhookService.bridgeSettingsClient.SetProcessSetting(allowedGithubLoginsSettingName, allowedGithubLoginsSetting); err != nil {
		return nil, services.Internal(sentinel_errors.AllowedGithubLoginsStorageFailedErrCategory, err)
	}

	githubWebhookService.allowedGithubLoginsMutex.Lock()
	githubWebhookService.allowedGithubLogins = allowedGithubLogins
	githubWebhookService.allowedGithubLoginsMutex.Unlock()

	githubWebhookService.appLogger.Info().Strs("allowed_github_logins", savedGithubLogins).Msg("allowed GitHub logins saved")

	return savedGithubLogins, nil
}

// splitGithubLogins returns the lowercase logins in loginsText, which separates them with commas or spaces.
func splitGithubLogins(loginsText string) []string {
	return strings.FieldsFunc(strings.ToLower(loginsText), func(loginsTextRune rune) bool {
		return loginsTextRune == ',' || unicode.IsSpace(loginsTextRune)
	})
}
