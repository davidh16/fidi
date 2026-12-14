package infra

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// The verbs take the bot login and the token.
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

type AgentGithubLoginClientInterface interface {
	// CreateAgentGithubLoginFolder creates a folder whose git settings let gh give the GitHub token to git.
	CreateAgentGithubLoginFolder() (*AgentGithubLoginFolder, error)
	// WriteAgentGithubToken replaces the token that gh reads from agentGithubLoginFolder.
	WriteAgentGithubToken(agentGithubLoginFolder *AgentGithubLoginFolder, botLogin string, githubToken string) error
	RemoveAgentGithubLoginFolder(agentGithubLoginFolder *AgentGithubLoginFolder)
}

// AgentGithubLoginFolder is the folder from which gh and git of one agent run read their GitHub login.
type AgentGithubLoginFolder struct {
	FolderPath string
}

// AgentEnvironment points gh and git at the folder, and stops their prompts.
func (agentGithubLoginFolder *AgentGithubLoginFolder) AgentEnvironment() []string {
	return []string{
		"GH_CONFIG_DIR=" + agentGithubLoginFolder.FolderPath,
		"GH_PROMPT_DISABLED=1",
		"GIT_CONFIG_GLOBAL=" + agentGithubLoginFolder.gitConfigPath(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
	}
}

func (agentGithubLoginFolder *AgentGithubLoginFolder) gitConfigPath() string {
	return filepath.Join(agentGithubLoginFolder.FolderPath, "gitconfig")
}

// AgentGithubLoginClient writes the GitHub login of each agent run into a temporary folder.
type AgentGithubLoginClient struct{}

func NewAgentGithubLoginClient() *AgentGithubLoginClient {
	return &AgentGithubLoginClient{}
}

func (agentGithubLoginClient *AgentGithubLoginClient) CreateAgentGithubLoginFolder() (*AgentGithubLoginFolder, error) {
	ghExecutablePath, err := exec.LookPath("gh")
	if err != nil {
		return nil, fmt.Errorf("find the gh CLI: %w", err)
	}

	folderPath, err := os.MkdirTemp("", "fidi-github-")
	if err != nil {
		return nil, fmt.Errorf("create the GitHub login folder: %w", err)
	}

	agentGithubLoginFolder := &AgentGithubLoginFolder{
		FolderPath: folderPath,
	}

	gitConfig := fmt.Sprintf(gitConfigFileFormat, ghExecutablePath)

	if err := os.WriteFile(agentGithubLoginFolder.gitConfigPath(), []byte(gitConfig), 0o600); err != nil {
		agentGithubLoginClient.RemoveAgentGithubLoginFolder(agentGithubLoginFolder)
		return nil, fmt.Errorf("write the git settings of the run: %w", err)
	}

	return agentGithubLoginFolder, nil
}

func (agentGithubLoginClient *AgentGithubLoginClient) WriteAgentGithubToken(agentGithubLoginFolder *AgentGithubLoginFolder, botLogin string, githubToken string) error {
	ghHostsFile := fmt.Sprintf(ghHostsFileFormat, botLogin, githubToken)
	ghHostsPath := filepath.Join(agentGithubLoginFolder.FolderPath, "hosts.yml")

	// A rename replaces the file in one step, so gh never reads a half-written file.
	if err := os.WriteFile(ghHostsPath+".new", []byte(ghHostsFile), 0o600); err != nil {
		return fmt.Errorf("write the GitHub token of the run: %w", err)
	}

	if err := os.Rename(ghHostsPath+".new", ghHostsPath); err != nil {
		return fmt.Errorf("replace the GitHub token of the run: %w", err)
	}

	return nil
}

func (agentGithubLoginClient *AgentGithubLoginClient) RemoveAgentGithubLoginFolder(agentGithubLoginFolder *AgentGithubLoginFolder) {
	_ = os.RemoveAll(agentGithubLoginFolder.FolderPath)
}
