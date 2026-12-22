package agent_run

import (
	"context"
	"time"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"
)

// The bridge renews the token of a run this long before the token expires.
const githubTokenRenewalMargin = 15 * time.Minute

// A run compares the clock with the renewal time of its token at least this often.
const githubTokenRenewalCheckInterval = time.Minute

// After a failed renewal, the bridge tries again after this time.
const githubTokenRetryInterval = time.Minute

// agentGithubLogin is the GitHub App login of one agent run. gh and git read it from its own folder.
type agentGithubLogin struct {
	agentGithubLoginClient infra.AgentGithubLoginClientInterface
	loginFolder            *infra.AgentGithubLoginFolder
	githubAppClient        infra.GithubAppClientInterface
	githubRepository       string
	botIdentity            *infra.GithubBotIdentity
	tokenExpiresAt         time.Time
}

// newAgentGithubLogin creates the folder of the login and writes the first token into it.
func newAgentGithubLogin(
	ctx context.Context,
	agentGithubLoginClient infra.AgentGithubLoginClientInterface,
	githubAppClient infra.GithubAppClientInterface,
	githubRepository string,
) (*agentGithubLogin, error) {
	loginFolder, err := agentGithubLoginClient.CreateAgentGithubLoginFolder()
	if err != nil {
		return nil, err
	}

	botIdentity, err := githubAppClient.GetBotIdentity(ctx)
	if err != nil {
		agentGithubLoginClient.RemoveAgentGithubLoginFolder(loginFolder)
		return nil, err
	}

	githubLogin := &agentGithubLogin{
		agentGithubLoginClient: agentGithubLoginClient,
		loginFolder:            loginFolder,
		githubAppClient:        githubAppClient,
		githubRepository:       githubRepository,
		botIdentity:            botIdentity,
	}

	if err := githubLogin.renewToken(ctx); err != nil {
		agentGithubLoginClient.RemoveAgentGithubLoginFolder(loginFolder)
		return nil, err
	}

	return githubLogin, nil
}

// agentEnvironment points gh and git at the login of the run, and makes the bot the author of commits.
func (githubLogin *agentGithubLogin) agentEnvironment() []string {
	return append(
		githubLogin.loginFolder.AgentEnvironment(),
		"GIT_AUTHOR_NAME="+githubLogin.botIdentity.Login,
		"GIT_AUTHOR_EMAIL="+githubLogin.botIdentity.Email,
		"GIT_COMMITTER_NAME="+githubLogin.botIdentity.Login,
		"GIT_COMMITTER_EMAIL="+githubLogin.botIdentity.Email,
	)
}

// renewToken writes a new token, and stores when it expires.
func (githubLogin *agentGithubLogin) renewToken(ctx context.Context) error {
	installationToken, err := githubLogin.githubAppClient.CreateInstallationToken(ctx, githubLogin.githubRepository)
	if err != nil {
		return err
	}

	if err := githubLogin.agentGithubLoginClient.WriteAgentGithubToken(
		githubLogin.loginFolder,
		githubLogin.botIdentity.Login,
		installationToken.Token,
	); err != nil {
		return err
	}

	githubLogin.tokenExpiresAt = installationToken.ExpiresAt

	return nil
}

// keepTokenRenewed renews the token before each expiry by the clock, until ctx ends.
func (githubLogin *agentGithubLogin) keepTokenRenewed(ctx context.Context, appLogger *logger.Logger) {
	for ctx.Err() == nil {
		tokenRenewalWait := min(time.Until(githubLogin.tokenExpiresAt.Add(-githubTokenRenewalMargin)), githubTokenRenewalCheckInterval)

		if tokenRenewalWait > 0 {
			renewalCheckTimer := time.NewTimer(tokenRenewalWait)

			select {
			case <-ctx.Done():
			case <-renewalCheckTimer.C:
			}

			renewalCheckTimer.Stop()

			continue
		}

		if err := githubLogin.renewToken(ctx); err != nil {
			appLogger.Error().
				Err(err).
				Str("github_repository", githubLogin.githubRepository).
				Msg("failed to renew the GitHub token of the agent run")

			// Round(0) drops the monotonic clock reading, so each comparison uses the clock time.
			githubLogin.tokenExpiresAt = time.Now().Add(githubTokenRenewalMargin + githubTokenRetryInterval).Round(0)

			continue
		}

		appLogger.Info().
			Str("github_repository", githubLogin.githubRepository).
			Time("token_expires_at", githubLogin.tokenExpiresAt).
			Msg("GitHub token of the agent run renewed")
	}
}
