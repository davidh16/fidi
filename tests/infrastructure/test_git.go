//go:build integration

package infrastructure

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// SetTestGitIdentity sets the author and the committer of the git commits of the test.
func SetTestGitIdentity(t *testing.T) {
	t.Helper()

	t.Setenv("GIT_AUTHOR_NAME", "Bridge Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "bridge-test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Bridge Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "bridge-test@example.com")
}

// NewTestOriginRepository creates a bare repository with one commit on main in a temporary folder, and returns its path.
func NewTestOriginRepository(t *testing.T) string {
	t.Helper()

	repositoriesPath := t.TempDir()
	seedRepositoryPath := filepath.Join(repositoriesPath, "seed")
	originRepositoryPath := filepath.Join(repositoriesPath, "origin.git")

	RunTestGit(t, "init", "-q", "-b", "main", seedRepositoryPath)
	require.NoError(t, os.WriteFile(filepath.Join(seedRepositoryPath, "README.md"), []byte("seed\n"), 0o600))
	RunTestGit(t, "-C", seedRepositoryPath, "add", ".")
	RunTestGit(t, "-C", seedRepositoryPath, "commit", "-q", "-m", "Seed")
	RunTestGit(t, "clone", "-q", "--bare", seedRepositoryPath, originRepositoryPath)

	return originRepositoryPath
}

// RunTestGit fails the test when git fails, and returns the output without the surrounding whitespace.
func RunTestGit(t *testing.T, gitArgs ...string) string {
	t.Helper()

	gitOutput, err := exec.Command("git", gitArgs...).CombinedOutput()
	require.NoError(t, err, string(gitOutput))

	return strings.TrimSpace(string(gitOutput))
}
