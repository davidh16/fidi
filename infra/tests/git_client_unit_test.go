package tests

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/davidh16/fidi/infra"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFindBranchWorktreePath_Success_WhenOtherWorktreeHasBranch(t *testing.T) {
	repositoryPath := newTestGitRepository(t)
	otherWorktreePath := filepath.Join(t.TempDir(), "other-worktree")
	runTestGitCommand(t, repositoryPath, "worktree", "add", "-q", "-b", "per-28", otherWorktreePath)

	branchWorktreePath, err := infra.NewGitClient().FindBranchWorktreePath(context.Background(), repositoryPath, "per-28")
	require.NoError(t, err)

	resolvedOtherWorktreePath, err := filepath.EvalSymlinks(otherWorktreePath)
	require.NoError(t, err)

	assert.Equal(t, resolvedOtherWorktreePath, branchWorktreePath)
}

func TestFindBranchWorktreePath_Success_WhenNoWorktreeHasBranch(t *testing.T) {
	repositoryPath := newTestGitRepository(t)
	runTestGitCommand(t, repositoryPath, "branch", "per-2")
	runTestGitCommand(t, repositoryPath, "worktree", "add", "-q", "-b", "per-28", filepath.Join(t.TempDir(), "other-worktree"))

	branchWorktreePath, err := infra.NewGitClient().FindBranchWorktreePath(context.Background(), repositoryPath, "per-2")
	require.NoError(t, err)

	assert.Empty(t, branchWorktreePath)
}

func TestFindBranchWorktreePath_Failure_WhenFolderIsNoRepository(t *testing.T) {
	_, err := infra.NewGitClient().FindBranchWorktreePath(context.Background(), t.TempDir(), "per-28")

	assert.Error(t, err)
}

// newTestGitRepository creates a repository with one commit on main in a temporary folder, and returns its path.
func newTestGitRepository(t *testing.T) string {
	t.Helper()

	t.Setenv("GIT_AUTHOR_NAME", "Bridge Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "bridge-test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Bridge Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "bridge-test@example.com")

	repositoryPath := t.TempDir()
	runTestGitCommand(t, repositoryPath, "init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(repositoryPath, "README.md"), []byte("seed\n"), 0o600))
	runTestGitCommand(t, repositoryPath, "add", ".")
	runTestGitCommand(t, repositoryPath, "commit", "-q", "-m", "Seed")

	return repositoryPath
}

func runTestGitCommand(t *testing.T, repositoryPath string, gitArgs ...string) {
	t.Helper()

	gitOutput, err := exec.Command("git", append([]string{"-C", repositoryPath}, gitArgs...)...).CombinedOutput()
	require.NoError(t, err, string(gitOutput))
}
