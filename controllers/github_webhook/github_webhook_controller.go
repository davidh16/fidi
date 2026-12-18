package github_webhook

import (
	"net/http"

	"github.com/davidh16/fidi/controllers/controller_errors"
	"github.com/davidh16/fidi/logger"
	githubWebhookServicePackage "github.com/davidh16/fidi/services/github_webhook"
	"github.com/davidh16/fidi/validator"

	"github.com/labstack/echo/v4"
)

const githubBotUserType = "Bot"

const (
	githubPullRequestEvent              = "pull_request"
	githubIssueCommentEvent             = "issue_comment"
	githubPullRequestReviewCommentEvent = "pull_request_review_comment"
	githubPullRequestReviewEvent        = "pull_request_review"
	githubOpenedAction                  = "opened"
	githubClosedAction                  = "closed"
	githubCreatedAction                 = "created"
	githubSubmittedAction               = "submitted"
)

type GithubWebhookController struct {
	inputValidator       *validator.Validator
	appLogger            *logger.Logger
	GithubWebhookService githubWebhookServicePackage.GithubWebhookServiceInterface
}

func NewGithubWebhookController(
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	githubWebhookService githubWebhookServicePackage.GithubWebhookServiceInterface,
) *GithubWebhookController {
	return &GithubWebhookController{
		inputValidator:       inputValidator,
		appLogger:            appLogger,
		GithubWebhookService: githubWebhookService,
	}
}

// ReceiveGithubWebhook answers 200 with no work for the events that the bridge does not use.
func (githubWebhookController *GithubWebhookController) ReceiveGithubWebhook(echoContext echo.Context) error {
	ctx := echoContext.Request().Context()

	githubRequest := new(GithubWebhookRequest)
	if err := echoContext.Bind(githubRequest); err != nil {
		return controller_errors.RequestBindingError(err)
	}

	if err := (&echo.DefaultBinder{}).BindHeaders(echoContext, githubRequest); err != nil {
		return controller_errors.RequestBindingError(err)
	}

	if err := githubWebhookController.inputValidator.ValidateRequest(githubRequest); err != nil {
		return controller_errors.RequestValidationError(err)
	}

	if githubRequest.Repository == nil {
		githubWebhookController.appLogger.Info().
			Str("event_name", githubRequest.EventName).
			Str("action", githubRequest.Action).
			Msg("github webhook ignored")

		return echoContext.NoContent(http.StatusOK)
	}

	isPullRequestOpened := githubRequest.EventName == githubPullRequestEvent &&
		githubRequest.Action == githubOpenedAction &&
		githubRequest.PullRequest != nil &&
		githubRequest.PullRequest.Head != nil

	if isPullRequestOpened {
		registerInput := &githubWebhookServicePackage.RegisterPullRequestInput{
			DeliveryUuid:       githubRequest.DeliveryUuid,
			RepositoryFullName: githubRequest.Repository.FullName,
			PullRequestNumber:  githubRequest.PullRequest.Number,
			BranchName:         githubRequest.PullRequest.Head.Ref,
		}

		if err := githubWebhookController.GithubWebhookService.RegisterPullRequest(ctx, registerInput); err != nil {
			return err
		}

		return echoContext.NoContent(http.StatusOK)
	}

	isPullRequestMerged := githubRequest.EventName == githubPullRequestEvent &&
		githubRequest.Action == githubClosedAction &&
		githubRequest.PullRequest != nil &&
		githubRequest.PullRequest.Merged

	if isPullRequestMerged {
		finishInput := &githubWebhookServicePackage.FinishMergedPullRequestInput{
			DeliveryUuid:       githubRequest.DeliveryUuid,
			RepositoryFullName: githubRequest.Repository.FullName,
			PullRequestNumber:  githubRequest.PullRequest.Number,
		}

		if err := githubWebhookController.GithubWebhookService.FinishMergedPullRequest(ctx, finishInput); err != nil {
			return err
		}

		return echoContext.NoContent(http.StatusOK)
	}

	commentedPullRequestNumber := 0

	switch {
	case githubRequest.EventName == githubIssueCommentEvent &&
		githubRequest.Action == githubCreatedAction &&
		githubRequest.Issue != nil &&
		githubRequest.Issue.PullRequest != nil:
		commentedPullRequestNumber = githubRequest.Issue.Number
	case githubRequest.EventName == githubPullRequestReviewCommentEvent &&
		githubRequest.Action == githubCreatedAction &&
		githubRequest.PullRequest != nil:
		commentedPullRequestNumber = githubRequest.PullRequest.Number
	case githubRequest.EventName == githubPullRequestReviewEvent &&
		githubRequest.Action == githubSubmittedAction &&
		githubRequest.PullRequest != nil:
		commentedPullRequestNumber = githubRequest.PullRequest.Number
	}

	if commentedPullRequestNumber == 0 {
		githubWebhookController.appLogger.Info().
			Str("event_name", githubRequest.EventName).
			Str("action", githubRequest.Action).
			Msg("github webhook ignored")

		return echoContext.NoContent(http.StatusOK)
	}

	routeInput := &githubWebhookServicePackage.RoutePullRequestCommentInput{
		EventName:          githubRequest.EventName,
		DeliveryUuid:       githubRequest.DeliveryUuid,
		RepositoryFullName: githubRequest.Repository.FullName,
		PullRequestNumber:  commentedPullRequestNumber,
	}

	if githubRequest.Sender != nil {
		routeInput.SenderLogin = githubRequest.Sender.Login
		routeInput.SenderIsBot = githubRequest.Sender.Type == githubBotUserType
	}

	if githubRequest.Comment != nil {
		routeInput.CommentBody = githubRequest.Comment.Body
		routeInput.CommentUrl = githubRequest.Comment.HtmlUrl
		routeInput.CommentFilePath = githubRequest.Comment.Path
		routeInput.CommentLineNumber = githubRequest.Comment.Line
	}

	if githubRequest.Review != nil {
		routeInput.CommentBody = githubRequest.Review.Body
		routeInput.CommentUrl = githubRequest.Review.HtmlUrl
		routeInput.ReviewState = githubRequest.Review.State
	}

	if err := githubWebhookController.GithubWebhookService.RoutePullRequestComment(ctx, routeInput); err != nil {
		return err
	}

	return echoContext.NoContent(http.StatusOK)
}
