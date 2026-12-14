//go:build integration

package tests

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidh16/fidi/infra"
	issueModel "github.com/davidh16/fidi/models/issue"
	projectModel "github.com/davidh16/fidi/models/project"
	issueMoveServicePackage "github.com/davidh16/fidi/services/issue_move"
	"github.com/davidh16/fidi/tests/infrastructure"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeWebhookRelayOutbox passes each handover to its channel.
type fakeWebhookRelayOutbox struct {
	sentIssueHandovers chan sentIssueHandover
}

type sentIssueHandover struct {
	linearIssueUuid string
	handoffDocument string
}

func (fakeOutbox *fakeWebhookRelayOutbox) SendIssueHandover(linearIssueUuid string, handoffDocument string) error {
	fakeOutbox.sentIssueHandovers <- sentIssueHandover{
		linearIssueUuid: linearIssueUuid,
		handoffDocument: handoffDocument,
	}

	return nil
}

type issueMoveTestSetup struct {
	issueMoveService       *issueMoveServicePackage.IssueMoveService
	testDependencies       *infrastructure.TestDependencies
	fakeOutbox             *fakeWebhookRelayOutbox
	cloneRepositoryPath    string
	otherComputerClonePath string
}

// newIssueMoveTestSetup creates an origin repository with one commit, the clone of this computer and the clone of the other computer.
func newIssueMoveTestSetup(t *testing.T) *issueMoveTestSetup {
	t.Helper()

	t.Setenv("GIT_AUTHOR_NAME", "Bridge Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "bridge-test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Bridge Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "bridge-test@example.com")

	repositoriesPath := t.TempDir()
	seedRepositoryPath := filepath.Join(repositoriesPath, "seed")
	originRepositoryPath := filepath.Join(repositoriesPath, "origin.git")
	cloneRepositoryPath := filepath.Join(repositoriesPath, "clone")
	otherComputerClonePath := filepath.Join(repositoriesPath, "other-computer-clone")

	runTestGit(t, "init", "-q", "-b", "main", seedRepositoryPath)
	require.NoError(t, os.WriteFile(filepath.Join(seedRepositoryPath, "README.md"), []byte("seed\n"), 0o600))
	runTestGit(t, "-C", seedRepositoryPath, "add", ".")
	runTestGit(t, "-C", seedRepositoryPath, "commit", "-q", "-m", "Seed")
	runTestGit(t, "clone", "-q", "--bare", seedRepositoryPath, originRepositoryPath)
	runTestGit(t, "clone", "-q", originRepositoryPath, cloneRepositoryPath)
	runTestGit(t, "clone", "-q", originRepositoryPath, otherComputerClonePath)

	testDependencies := infrastructure.NewTestDependencies(t)

	require.NoError(t, testDependencies.CentralRepo.ProjectWriteRepo.CreateProject(context.Background(), &projectModel.Project{
		Uuid:                "project-1",
		LinearProjectUuid:   "linear-project-1",
		Name:                "Bridge",
		GithubRepository:    "davidh16/political-spotlight",
		LocalRepositoryPath: cloneRepositoryPath,
	}))

	fakeOutbox := &fakeWebhookRelayOutbox{
		sentIssueHandovers: make(chan sentIssueHandover, 1),
	}

	issueMoveService := issueMoveServicePackage.NewIssueMoveService(
		testDependencies.InputValidator,
		testDependencies.AppLogger,
		testDependencies.CentralRepo.ProjectReadRepo,
		testDependencies.CentralRepo.IssueReadRepo,
		testDependencies.CentralRepo.ReceivedIssueHandoffWriteRepo,
		infra.NewGitClient(),
		fakeOutbox,
		&infrastructure.FakeAgentRunService{},
	)

	return &issueMoveTestSetup{
		issueMoveService:       issueMoveService,
		testDependencies:       testDependencies,
		fakeOutbox:             fakeOutbox,
		cloneRepositoryPath:    cloneRepositoryPath,
		otherComputerClonePath: otherComputerClonePath,
	}
}

// createTestIssueWithBranch stores issue PER-28 with the local branch per-28, which starts at the seed commit.
func createTestIssueWithBranch(t *testing.T, testSetup *issueMoveTestSetup, worktreePath *string) {
	t.Helper()

	branchName := "per-28"

	require.NoError(t, testSetup.testDependencies.CentralRepo.IssueWriteRepo.CreateIssue(context.Background(), &issueModel.Issue{
		Uuid:            "issue-1",
		ProjectUuid:     "project-1",
		LinearIssueUuid: "linear-issue-1",
		Identifier:      "PER-28",
		Title:           "Add the parser",
		BranchName:      &branchName,
		WorktreePath:    worktreePath,
	}))
}

// pushWorkFromOtherComputer pushes a commit with parser.go to the branch per-28 of origin.
func pushWorkFromOtherComputer(t *testing.T, testSetup *issueMoveTestSetup) {
	t.Helper()

	runTestGit(t, "-C", testSetup.otherComputerClonePath, "checkout", "-q", "-b", "per-28")
	require.NoError(t, os.WriteFile(filepath.Join(testSetup.otherComputerClonePath, "parser.go"), []byte("package parser\n"), 0o600))
	runTestGit(t, "-C", testSetup.otherComputerClonePath, "add", ".")
	runTestGit(t, "-C", testSetup.otherComputerClonePath, "commit", "-q", "-m", "Work in progress")
	runTestGit(t, "-C", testSetup.otherComputerClonePath, "push", "-q", "origin", "per-28")
}

func runTestGit(t *testing.T, gitArgs ...string) string {
	t.Helper()

	gitOutput, err := exec.Command("git", gitArgs...).CombinedOutput()
	require.NoError(t, err, string(gitOutput))

	return strings.TrimSpace(string(gitOutput))
}

func TestStartIssueHandover_Success_WhenIssueIsUnknown(t *testing.T) {
	testSetup := newIssueMoveTestSetup(t)

	require.NoError(t, testSetup.issueMoveService.StartIssueHandover(context.Background(), &issueMoveServicePackage.StartIssueHandoverInput{
		LinearIssueUuid: "linear-issue-unknown",
	}))

	assert.Equal(t, sentIssueHandover{
		linearIssueUuid: "linear-issue-unknown",
	}, <-testSetup.fakeOutbox.sentIssueHandovers)
}

func TestStartIssueHandover_Success_WhenIssueIsHandedOver(t *testing.T) {
	testSetup := newIssueMoveTestSetup(t)
	createTestIssueWithBranch(t, testSetup, nil)

	require.NoError(t, testSetup.issueMoveService.StartIssueHandover(context.Background(), &issueMoveServicePackage.StartIssueHandoverInput{
		LinearIssueUuid: "linear-issue-1",
	}))

	assert.Equal(t, sentIssueHandover{
		linearIssueUuid: "linear-issue-1",
	}, <-testSetup.fakeOutbox.sentIssueHandovers)
}

func TestReceiveIssueHandover_Success_WhenWorktreeCatchesUpWithPushedBranch(t *testing.T) {
	testSetup := newIssueMoveTestSetup(t)
	ctx := context.Background()

	worktreePath := filepath.Join(t.TempDir(), "per-28")
	runTestGit(t, "-C", testSetup.cloneRepositoryPath, "worktree", "add", "-q", "-b", "per-28", worktreePath, "origin/HEAD")
	createTestIssueWithBranch(t, testSetup, &worktreePath)
	pushWorkFromOtherComputer(t, testSetup)

	require.NoError(t, testSetup.issueMoveService.ReceiveIssueHandover(ctx, &issueMoveServicePackage.ReceiveIssueHandoverInput{
		LinearIssueUuid: "linear-issue-1",
		HandoffDocument: "The parser is done.",
	}))

	receivedIssueHandoff, err := testSetup.testDependencies.CentralRepo.ReceivedIssueHandoffReadRepo.GetReceivedIssueHandoff(ctx, "linear-issue-1")
	require.NoError(t, err)
	require.NotNil(t, receivedIssueHandoff)

	assert.Equal(t, "The parser is done.", receivedIssueHandoff.HandoffDocument)
	assert.FileExists(t, filepath.Join(worktreePath, "parser.go"))
}

func TestReceiveIssueHandover_Success_WhenBranchWithoutWorktreeCatchesUp(t *testing.T) {
	testSetup := newIssueMoveTestSetup(t)

	runTestGit(t, "-C", testSetup.cloneRepositoryPath, "branch", "per-28", "origin/HEAD")
	createTestIssueWithBranch(t, testSetup, nil)
	pushWorkFromOtherComputer(t, testSetup)

	require.NoError(t, testSetup.issueMoveService.ReceiveIssueHandover(context.Background(), &issueMoveServicePackage.ReceiveIssueHandoverInput{
		LinearIssueUuid: "linear-issue-1",
	}))

	pushedCommit := runTestGit(t, "-C", testSetup.otherComputerClonePath, "rev-parse", "HEAD")
	assert.Equal(t, pushedCommit, runTestGit(t, "-C", testSetup.cloneRepositoryPath, "rev-parse", "per-28"))
}

func TestReceiveIssueHandover_Success_WhenHandoffIsEmpty(t *testing.T) {
	testSetup := newIssueMoveTestSetup(t)
	ctx := context.Background()

	require.NoError(t, testSetup.issueMoveService.ReceiveIssueHandover(ctx, &issueMoveServicePackage.ReceiveIssueHandoverInput{
		LinearIssueUuid: "linear-issue-unknown",
	}))

	receivedIssueHandoff, err := testSetup.testDependencies.CentralRepo.ReceivedIssueHandoffReadRepo.GetReceivedIssueHandoff(ctx, "linear-issue-unknown")
	require.NoError(t, err)
	assert.Nil(t, receivedIssueHandoff)
}
