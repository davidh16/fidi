package github_webhooktest

import (
	"context"

	githubWebhookServicePackage "github.com/davidh16/fidi/services/github_webhook"
)

// FakeGithubWebhookService records each routed webhook and does no work.
type FakeGithubWebhookService struct {
	githubWebhookServicePackage.GithubWebhookServiceInterface
	RegisteredPullRequests     []githubWebhookServicePackage.RegisterPullRequestInput
	RoutedComments             []githubWebhookServicePackage.RoutePullRequestCommentInput
	FinishedMergedPullRequests []githubWebhookServicePackage.FinishMergedPullRequestInput
}

func (fakeGithubWebhookService *FakeGithubWebhookService) RegisterPullRequest(ctx context.Context, input *githubWebhookServicePackage.RegisterPullRequestInput) error {
	fakeGithubWebhookService.RegisteredPullRequests = append(fakeGithubWebhookService.RegisteredPullRequests, *input)

	return nil
}

func (fakeGithubWebhookService *FakeGithubWebhookService) RoutePullRequestComment(ctx context.Context, input *githubWebhookServicePackage.RoutePullRequestCommentInput) error {
	fakeGithubWebhookService.RoutedComments = append(fakeGithubWebhookService.RoutedComments, *input)

	return nil
}

func (fakeGithubWebhookService *FakeGithubWebhookService) FinishMergedPullRequest(ctx context.Context, input *githubWebhookServicePackage.FinishMergedPullRequestInput) error {
	fakeGithubWebhookService.FinishedMergedPullRequests = append(fakeGithubWebhookService.FinishedMergedPullRequests, *input)

	return nil
}
