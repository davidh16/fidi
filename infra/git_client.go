package infra

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

type GitClientInterface interface {
	RunGitCommand(ctx context.Context, repositoryPath string, gitArgs ...string) (string, error)
}

type GitClient struct{}

func NewGitClient() *GitClient {
	return &GitClient{}
}

// RunGitCommand runs git in repositoryPath and returns its trimmed standard output.
func (gitClient *GitClient) RunGitCommand(ctx context.Context, repositoryPath string, gitArgs ...string) (string, error) {
	gitCommand := exec.CommandContext(ctx, "git", append([]string{"-C", repositoryPath}, gitArgs...)...)

	var gitStdout bytes.Buffer
	var gitStderr bytes.Buffer

	gitCommand.Stdout = &gitStdout
	gitCommand.Stderr = &gitStderr

	if err := gitCommand.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(gitArgs, " "), err, strings.TrimSpace(gitStderr.String()))
	}

	return strings.TrimSpace(gitStdout.String()), nil
}
