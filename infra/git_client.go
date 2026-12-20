package infra

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

type GitClientInterface interface {
	RunGitCommand(ctx context.Context, repositoryPath string, gitArgs ...string) (string, error)
	// FindBranchWorktreePath returns the folder of the worktree that has branchName checked out, and empty when no worktree has it.
	FindBranchWorktreePath(ctx context.Context, repositoryPath string, branchName string) (string, error)
	// PathExists returns true when a file or a folder is at path.
	PathExists(path string) bool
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
		return "", fmt.Errorf(
			"git %s: %w: %s",
			strings.Join(gitArgs, " "),
			err,
			strings.TrimSpace(gitStderr.String()),
		)
	}

	return strings.TrimSpace(gitStdout.String()), nil
}

func (gitClient *GitClient) FindBranchWorktreePath(ctx context.Context, repositoryPath string, branchName string) (string, error) {
	worktreeList, err := gitClient.RunGitCommand(ctx, repositoryPath, "worktree", "list", "--porcelain")
	if err != nil {
		return "", err
	}

	listedWorktreePath := ""

	for _, worktreeListLine := range strings.Split(worktreeList, "\n") {
		worktreePath, isWorktreeLine := strings.CutPrefix(worktreeListLine, "worktree ")
		if isWorktreeLine {
			listedWorktreePath = worktreePath
			continue
		}

		if worktreeListLine == "branch refs/heads/"+branchName {
			return listedWorktreePath, nil
		}
	}

	return "", nil
}

func (gitClient *GitClient) PathExists(path string) bool {
	_, err := os.Stat(path)

	return err == nil
}
