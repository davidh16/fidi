//go:build integration

package tests

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/infra/infratest"
	issueModel "github.com/davidh16/fidi/models/issue"
	projectModel "github.com/davidh16/fidi/models/project"
	"github.com/davidh16/fidi/services/agent_run/agent_runtest"
	issueMoveServicePackage "github.com/davidh16/fidi/services/issue_move"
	"github.com/davidh16/fidi/tests/infrastructure"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type issueMoveTestSetup struct {
	issueMoveService       *issueMoveServicePackage.IssueMoveService
	testDependencies       *infrastructure.TestDependencies
	fakeOutbox             *infratest.FakeWebhookRelayOutbox
	cloneRepositoryPath    string
	otherComputerClonePath string
}

// newIssueMoveTestSetup creates an origin repository with one commit, the clone of this computer and the clone of the other computer.
func newIssueMoveTestSetup(t *testing.T) *issueMoveTestSetup {
	t.Helper()

	infrastructure.SetTestGitIdentity(t)

	originRepositoryPath := infrastructure.NewTestOriginRepository(t)
	clonesPath := t.TempDir()
	cloneRepositoryPath := filepath.Join(clonesPath, "clone")
	otherComputerClonePath := filepath.Join(clonesPath, "other-computer-clone")

	infrastructure.RunTestGit(t, "clone", "-q", originRepositoryPath, cloneRepositoryPath)
	infrastructure.RunTestGit(t, "clone", "-q", originRepositoryPath, otherComputerClonePath)

	testDependencies := infrastructure.NewTestDependencies(t)

	require.NoError(t, testDependencies.CentralRepo.ProjectWriteRepo.CreateProject(context.Background(), &projectModel.Project{
		Uuid:                "project-1",
		LinearProjectUuid:   "linear-project-1",
		Name:                "Bridge",
		GithubRepository:    "davidh16/political-spotlight",
		LocalRepositoryPath: cloneRepositoryPath,
	}))

	fakeOutbox := &infratest.FakeWebhookRelayOutbox{
		SentIssueHandovers: make(chan infratest.SentIssueHandover, 1),
	}

	issueMoveService := issueMoveServicePackage.NewIssueMoveService(
		testDependencies.InputValidator,
		testDependencies.AppLogger,
		testDependencies.CentralRepo.ProjectReadRepo,
		testDependencies.CentralRepo.IssueReadRepo,
		testDependencies.CentralRepo.ReceivedIssueHandoffWriteRepo,
		infra.NewGitClient(),
		fakeOutbox,
		&agent_runtest.FakeAgentRunService{},
	)

	return &issueMoveTestSetup{
		issueMoveService:       issueMoveService,
		testDependencies:       testDependencies,
		fakeOutbox:             fakeOutbox,
		cloneRepositoryPath:    cloneRepositoryPath,
		otherComputerClonePath: otherComputerClonePath,
	}
}

func TestStartIssueHandover_Success_WhenIssueIsUnknown(t *testing.T) {
	testSetup := newIssueMoveTestSetup(t)

	require.NoError(t, testSetup.issueMoveService.StartIssueHandover(context.Background(), &issueMoveServicePackage.StartIssueHandoverInput{
		LinearIssueUuid: "linear-issue-unknown",
	}))

	assert.Equal(t, infratest.SentIssueHandover{
		LinearIssueUuid: "linear-issue-unknown",
	}, <-testSetup.fakeOutbox.SentIssueHandovers)
}

func TestStartIssueHandover_Success_WhenIssueIsHandedOver(t *testing.T) {
	testSetup := newIssueMoveTestSetup(t)
	createTestIssueWithBranch(t, testSetup, nil)

	require.NoError(t, testSetup.issueMoveService.StartIssueHandover(context.Background(), &issueMoveServicePackage.StartIssueHandoverInput{
		LinearIssueUuid: "linear-issue-1",
	}))

	assert.Equal(t, infratest.SentIssueHandover{
		LinearIssueUuid: "linear-issue-1",
	}, <-testSetup.fakeOutbox.SentIssueHandovers)
}

func TestReceiveIssueHandover_Success_WhenWorktreeCatchesUpWithPushedBranch(t *testing.T) {
	testSetup := newIssueMoveTestSetup(t)
	ctx := context.Background()

	worktreePath := filepath.Join(t.TempDir(), "per-28")
	infrastructure.RunTestGit(t, "-C", testSetup.cloneRepositoryPath, "worktree", "add", "-q", "-b", "per-28", worktreePath, "origin/HEAD")
	createTestIssueWithBranch(t, testSetup, &worktreePath)
	pushWorkFromOtherComputer(t, testSetup)

	require.NoError(t, testSetup.issueMoveService.ReceiveIssueHandover(ctx, &issueMoveServicePackage.ReceiveIssueHandoverInput{
		LinearIssueUuid: "linear-issue-1",
		HandoffDocument: "The parser is done.",
	}))

	receivedIssueHandoff, err := testSetup.testDependencies.CentralRepo.ReceivedIssueHandoffReadRepo.GetReceivedIssueHandoffByLinearIssueUuid(ctx, "linear-issue-1")
	require.NoError(t, err)
	require.NotNil(t, receivedIssueHandoff)

	assert.Equal(t, "The parser is done.", receivedIssueHandoff.HandoffDocument)
	assert.FileExists(t, filepath.Join(worktreePath, "parser.go"))
}

func TestReceiveIssueHandover_Success_WhenBranchWithoutWorktreeCatchesUp(t *testing.T) {
	testSetup := newIssueMoveTestSetup(t)

	infrastructure.RunTestGit(t, "-C", testSetup.cloneRepositoryPath, "branch", "per-28", "origin/HEAD")
	createTestIssueWithBranch(t, testSetup, nil)
	pushWorkFromOtherComputer(t, testSetup)

	require.NoError(t, testSetup.issueMoveService.ReceiveIssueHandover(context.Background(), &issueMoveServicePackage.ReceiveIssueHandoverInput{
		LinearIssueUuid: "linear-issue-1",
	}))

	pushedCommit := infrastructure.RunTestGit(t, "-C", testSetup.otherComputerClonePath, "rev-parse", "HEAD")
	assert.Equal(t, pushedCommit, infrastructure.RunTestGit(t, "-C", testSetup.cloneRepositoryPath, "rev-parse", "per-28"))
}

func TestReceiveIssueHandover_Success_WhenHandoffIsEmpty(t *testing.T) {
	testSetup := newIssueMoveTestSetup(t)
	ctx := context.Background()

	require.NoError(t, testSetup.issueMoveService.ReceiveIssueHandover(ctx, &issueMoveServicePackage.ReceiveIssueHandoverInput{
		LinearIssueUuid: "linear-issue-unknown",
	}))

	receivedIssueHandoff, err := testSetup.testDependencies.CentralRepo.ReceivedIssueHandoffReadRepo.GetReceivedIssueHandoffByLinearIssueUuid(ctx, "linear-issue-unknown")
	require.NoError(t, err)
	assert.Nil(t, receivedIssueHandoff)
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

	infrastructure.RunTestGit(t, "-C", testSetup.otherComputerClonePath, "checkout", "-q", "-b", "per-28")
	require.NoError(t, os.WriteFile(filepath.Join(testSetup.otherComputerClonePath, "parser.go"), []byte("package parser\n"), 0o600))
	infrastructure.RunTestGit(t, "-C", testSetup.otherComputerClonePath, "add", ".")
	infrastructure.RunTestGit(t, "-C", testSetup.otherComputerClonePath, "commit", "-q", "-m", "Work in progress")
	infrastructure.RunTestGit(t, "-C", testSetup.otherComputerClonePath, "push", "-q", "origin", "per-28")
}
