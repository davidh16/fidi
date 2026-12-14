package infratest

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/davidh16/fidi/infra"
)

// FakeGithubAppClient hands out the tokens "token-1", "token-2" and so on, and records the repository webhooks that it sets.
type FakeGithubAppClient struct {
	TokenLifetime                  time.Duration
	AppInstallPageUrl              string
	AppInstalled                   bool
	RepositoryWebhookErr           error
	RepositoryWebhookDeleteErr     error
	RepositoryWebhooksByRepository map[string]*infra.GithubRepositoryWebhook
	tokenCountMutex                sync.Mutex
	tokenCount                     int
}

func (fakeGithubApp *FakeGithubAppClient) CreateInstallationToken(ctx context.Context, githubRepository string) (*infra.GithubInstallationToken, error) {
	fakeGithubApp.tokenCountMutex.Lock()
	defer fakeGithubApp.tokenCountMutex.Unlock()

	fakeGithubApp.tokenCount++

	return &infra.GithubInstallationToken{
		Token:     fmt.Sprintf("token-%d", fakeGithubApp.tokenCount),
		ExpiresAt: time.Now().Add(fakeGithubApp.TokenLifetime),
	}, nil
}

func (fakeGithubApp *FakeGithubAppClient) GetBotIdentity(ctx context.Context) (*infra.GithubBotIdentity, error) {
	return &infra.GithubBotIdentity{
		Login: "claude-agent[bot]",
		Email: "99+claude-agent[bot]@users.noreply.github.com",
	}, nil
}

func (fakeGithubApp *FakeGithubAppClient) GetAppInstallPageUrl(ctx context.Context) (string, error) {
	return fakeGithubApp.AppInstallPageUrl, nil
}

func (fakeGithubApp *FakeGithubAppClient) IsAppInstalledOnRepository(ctx context.Context, githubRepository string) (bool, error) {
	return fakeGithubApp.AppInstalled, nil
}

func (fakeGithubApp *FakeGithubAppClient) SetRepositoryWebhook(ctx context.Context, githubRepository string, repositoryWebhook *infra.GithubRepositoryWebhook) error {
	if fakeGithubApp.RepositoryWebhookErr != nil {
		return fakeGithubApp.RepositoryWebhookErr
	}

	if fakeGithubApp.RepositoryWebhooksByRepository == nil {
		fakeGithubApp.RepositoryWebhooksByRepository = map[string]*infra.GithubRepositoryWebhook{}
	}

	fakeGithubApp.RepositoryWebhooksByRepository[githubRepository] = repositoryWebhook

	return nil
}

func (fakeGithubApp *FakeGithubAppClient) DeleteRepositoryWebhook(ctx context.Context, githubRepository string, webhookUrl string) error {
	if fakeGithubApp.RepositoryWebhookDeleteErr != nil {
		return fakeGithubApp.RepositoryWebhookDeleteErr
	}

	repositoryWebhook := fakeGithubApp.RepositoryWebhooksByRepository[githubRepository]
	if repositoryWebhook != nil && repositoryWebhook.Url == webhookUrl {
		delete(fakeGithubApp.RepositoryWebhooksByRepository, githubRepository)
	}

	return nil
}
