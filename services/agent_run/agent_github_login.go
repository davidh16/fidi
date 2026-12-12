package agent_run

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/davidh16/coding-agent-bridge/infra"
	"github.com/davidh16/coding-agent-bridge/logger"
)

// The bridge renews the token of a run this long before the token expires.
const githubTokenRenewalMargin = 15 * time.Minute

// After a failed renewal, the bridge tries again after this time.
const githubTokenRetryInterval = time.Minute

// The verbs take the bot login and the token. gh reads this file again at each command.
const ghHostsFileFormat = `github.com:
    users:
        "%[1]s":
            oauth_token: "%[2]s"
    user: "%[1]s"
    oauth_token: "%[2]s"
    git_protocol: https
`

// The verb takes the path of gh. The empty helper removes the helpers of other git settings, such as the keychain.
const gitConfigFileFormat = `[credential "https://github.com"]
	helper =
	helper = "!'%s' auth git-credential"
`

// agentGithubLogin is the GitHub App login of one agent run. gh and git read it from its own folder.
type agentGithubLogin struct {
	configFolderPath string
	githubAppClient  infra.GithubAppClientInterface
	githubRepository string
	botIdentity      *infra.GithubBotIdentity
	tokenExpiresAt   time.Time
}

// newAgentGithubLogin creates the folder of the login and writes the first token into it.
func newAgentGithubLogin(ctx context.Context, githubAppClient infra.GithubAppClientInterface, githubRepository string) (*agentGithubLogin, error) {
	ghExecutablePath, err := exec.LookPath("gh")
	if err != nil {
		return nil, fmt.Errorf("find the gh CLI: %w", err)
	}

	botIdentity, err := githubAppClient.GetBotIdentity(ctx)
	if err != nil {
		return nil, err
	}

	configFolderPath, err := os.MkdirTemp("", "coding-agent-bridge-github-")
	if err != nil {
		return nil, fmt.Errorf("create the GitHub login folder: %w", err)
	}

	githubLogin := &agentGithubLogin{
		configFolderPath: configFolderPath,
		githubAppClient:  githubAppClient,
		githubRepository: githubRepository,
		botIdentity:      botIdentity,
	}

	gitConfig := fmt.Sprintf(gitConfigFileFormat, ghExecutablePath)

	if err := os.WriteFile(githubLogin.gitConfigPath(), []byte(gitConfig), 0o600); err != nil {
		githubLogin.remove()
		return nil, fmt.Errorf("write the git settings of the run: %w", err)
	}

	if err := githubLogin.renewToken(ctx); err != nil {
		githubLogin.remove()
		return nil, err
	}

	return githubLogin, nil
}

// agentEnvironment points gh and git at the login of the run, and makes the bot the author of commits.
func (githubLogin *agentGithubLogin) agentEnvironment() []string {
	return []string{
		"GH_CONFIG_DIR=" + githubLogin.configFolderPath,
		"GH_PROMPT_DISABLED=1",
		"GIT_CONFIG_GLOBAL=" + githubLogin.gitConfigPath(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=" + githubLogin.botIdentity.Login,
		"GIT_AUTHOR_EMAIL=" + githubLogin.botIdentity.Email,
		"GIT_COMMITTER_NAME=" + githubLogin.botIdentity.Login,
		"GIT_COMMITTER_EMAIL=" + githubLogin.botIdentity.Email,
	}
}

// renewToken writes a new token, and stores when it expires.
func (githubLogin *agentGithubLogin) renewToken(ctx context.Context) error {
	installationToken, err := githubLogin.githubAppClient.CreateInstallationToken(ctx, githubLogin.githubRepository)
	if err != nil {
		return err
	}

	ghHostsFile := fmt.Sprintf(ghHostsFileFormat, githubLogin.botIdentity.Login, installationToken.Token)
	ghHostsPath := filepath.Join(githubLogin.configFolderPath, "hosts.yml")

	// A rename replaces the file in one step, so gh never reads a half-written file.
	if err := os.WriteFile(ghHostsPath+".new", []byte(ghHostsFile), 0o600); err != nil {
		return fmt.Errorf("write the GitHub token of the run: %w", err)
	}

	if err := os.Rename(ghHostsPath+".new", ghHostsPath); err != nil {
		return fmt.Errorf("replace the GitHub token of the run: %w", err)
	}

	githubLogin.tokenExpiresAt = installationToken.ExpiresAt

	return nil
}

// keepTokenRenewed renews the token before each expiry, until ctx ends.
func (githubLogin *agentGithubLogin) keepTokenRenewed(ctx context.Context, appLogger *logger.Logger) {
	for {
		renewalTimer := time.NewTimer(time.Until(githubLogin.tokenExpiresAt.Add(-githubTokenRenewalMargin)))

		select {
		case <-ctx.Done():
			renewalTimer.Stop()
			return
		case <-renewalTimer.C:
		}

		if err := githubLogin.renewToken(ctx); err != nil {
			appLogger.Error().
				Err(err).
				Str("github_repository", githubLogin.githubRepository).
				Msg("failed to renew the GitHub token of the agent run")

			githubLogin.tokenExpiresAt = time.Now().Add(githubTokenRenewalMargin + githubTokenRetryInterval)

			continue
		}

		appLogger.Info().
			Str("github_repository", githubLogin.githubRepository).
			Time("token_expires_at", githubLogin.tokenExpiresAt).
			Msg("GitHub token of the agent run renewed")
	}
}

func (githubLogin *agentGithubLogin) gitConfigPath() string {
	return filepath.Join(githubLogin.configFolderPath, "gitconfig")
}

func (githubLogin *agentGithubLogin) remove() {
	_ = os.RemoveAll(githubLogin.configFolderPath)
}
