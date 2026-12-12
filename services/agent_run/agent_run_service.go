package agent_run

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/davidh16/coding-agent-bridge/infra"
	"github.com/davidh16/coding-agent-bridge/logger"
	agentSessionRepo "github.com/davidh16/coding-agent-bridge/repos/agent_session"
	issueRepo "github.com/davidh16/coding-agent-bridge/repos/issue"
	projectRepo "github.com/davidh16/coding-agent-bridge/repos/project"
	"github.com/davidh16/coding-agent-bridge/services"
	"github.com/davidh16/coding-agent-bridge/services/sentinel_errors"
	"github.com/davidh16/coding-agent-bridge/validator"
)

const defaultAgentRunTimeout = 2 * time.Hour

// The bridge gives Linear this long to accept one reply.
const linearReplyTimeout = 10 * time.Second

// A run keeps at most this many steps that wait to be posted to Linear. Later steps are dropped.
const maxWaitingAgentSteps = 100

// A final message that starts with this marker is a question to the person.
const agentQuestionMarker = "QUESTION:"

const agentRunQueuedMessage = "I am still working on this issue. I will work on your message when the current run ends."

// The verbs take the issue identifier, the branch name and the login of the GitHub App bot.
const bridgeInstructionsFormat = `You work on Linear issue %[1]s, and no person watches you while you work.
Ask a question only when the issue or the spec is unclear or not planned, and you cannot choose a reasonable option yourself. Then stop the work, and make the question your final message. Start that message with "QUESTION:". The person answers in Linear, and you then continue in this session.
In all other cases, do not ask. Choose a reasonable option, and explain it in your final message.
Work only in the current folder. It is a git worktree on branch %[2]s.
On GitHub you act as the GitHub App user %[3]s. gh and git already use its login, and new commits already have it as author and committer. Do not use another GitHub login, and do not change the git author. To verify the identity and its repository access, run: gh api /installation/repositories --jq '.repositories[].full_name'
When the work is done, commit the changes, push the branch to origin, and open a pull request with "gh pr create" against the default branch. Put %[1]s at the start of the pull request title.
Your final message is posted to the Linear issue. Summarize what you did, and give the URL of the pull request.`

type AgentRunServiceInterface interface {
	StartAgentRun(input *StartAgentRunInput) error
}

type AgentRunService struct {
	runContext              context.Context
	inputValidator          *validator.Validator
	appLogger               *logger.Logger
	projectReadRepo         projectRepo.ProjectReadRepoInterface
	issueReadRepo           issueRepo.IssueReadRepoInterface
	issueWriteRepo          issueRepo.IssueWriteRepoInterface
	agentSessionReadRepo    agentSessionRepo.AgentSessionReadRepoInterface
	agentSessionWriteRepo   agentSessionRepo.AgentSessionWriteRepoInterface
	gitClient               infra.GitClientInterface
	agentCLIClient          infra.AgentCLIClientInterface
	linearClientRegistry    *infra.LinearClientRegistry
	githubAppClientRegistry *infra.GithubAppClientRegistry
	worktreesPath           string
	agentRunTimeout         time.Duration
	agentRunQueueMutex      sync.Mutex
	// An issue is in this map while it has an active run. The slice holds the runs that wait for it.
	queuedAgentRunsByIssueUuid map[string][]*StartAgentRunInput
}

// NewAgentRunService reads WORKTREES_PATH and AGENT_RUN_TIMEOUT. Agent runs stop when runContext ends.
func NewAgentRunService(
	runContext context.Context,
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	projectReadRepo projectRepo.ProjectReadRepoInterface,
	issueReadRepo issueRepo.IssueReadRepoInterface,
	issueWriteRepo issueRepo.IssueWriteRepoInterface,
	agentSessionReadRepo agentSessionRepo.AgentSessionReadRepoInterface,
	agentSessionWriteRepo agentSessionRepo.AgentSessionWriteRepoInterface,
	gitClient infra.GitClientInterface,
	agentCLIClient infra.AgentCLIClientInterface,
	linearClientRegistry *infra.LinearClientRegistry,
	githubAppClientRegistry *infra.GithubAppClientRegistry,
) (*AgentRunService, error) {
	worktreesPath := os.Getenv("WORKTREES_PATH")
	if !filepath.IsAbs(worktreesPath) {
		return nil, errors.New("set WORKTREES_PATH to a full path")
	}

	agentRunTimeout := defaultAgentRunTimeout

	if agentRunTimeoutText := os.Getenv("AGENT_RUN_TIMEOUT"); agentRunTimeoutText != "" {
		parsedAgentRunTimeout, err := time.ParseDuration(agentRunTimeoutText)
		if err != nil || parsedAgentRunTimeout <= 0 {
			return nil, fmt.Errorf("set AGENT_RUN_TIMEOUT to a positive duration such as 2h, not %q", agentRunTimeoutText)
		}

		agentRunTimeout = parsedAgentRunTimeout
	}

	return &AgentRunService{
		runContext:                 runContext,
		inputValidator:             inputValidator,
		appLogger:                  appLogger,
		projectReadRepo:            projectReadRepo,
		issueReadRepo:              issueReadRepo,
		issueWriteRepo:             issueWriteRepo,
		agentSessionReadRepo:       agentSessionReadRepo,
		agentSessionWriteRepo:      agentSessionWriteRepo,
		gitClient:                  gitClient,
		agentCLIClient:             agentCLIClient,
		linearClientRegistry:       linearClientRegistry,
		githubAppClientRegistry:    githubAppClientRegistry,
		worktreesPath:              worktreesPath,
		agentRunTimeout:            agentRunTimeout,
		queuedAgentRunsByIssueUuid: map[string][]*StartAgentRunInput{},
	}, nil
}

// StartAgentRun starts the agent in the background and returns at once. Each issue has at most one run, and later runs wait in a queue.
func (agentRunService *AgentRunService) StartAgentRun(input *StartAgentRunInput) error {
	if err := agentRunService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidAgentRunInputErrCategory,
			sentinel_errors.InvalidAgentRunInputErrMessage,
			err,
		)
	}

	agentRunService.agentRunQueueMutex.Lock()
	queuedAgentRuns, issueHasActiveRun := agentRunService.queuedAgentRunsByIssueUuid[input.IssueUuid]
	agentRunService.queuedAgentRunsByIssueUuid[input.IssueUuid] = queuedAgentRuns

	if issueHasActiveRun {
		agentRunService.queuedAgentRunsByIssueUuid[input.IssueUuid] = append(queuedAgentRuns, input)
	}
	agentRunService.agentRunQueueMutex.Unlock()

	if issueHasActiveRun {
		agentRunService.appLogger.Info().
			Str("agent_session_uuid", input.AgentSessionUuid).
			Msg("agent run queued")

		agentRunService.postAgentActivityOrLogFailure(input, &infra.LinearAgentActivityContent{
			Type: infra.ThoughtLinearAgentActivityTypeEnum,
			Body: agentRunQueuedMessage,
		})

		return nil
	}

	go agentRunService.runIssueQueueInBackground(input)

	return nil
}

// runIssueQueueInBackground runs firstInput, and then each run that waits for the same issue.
func (agentRunService *AgentRunService) runIssueQueueInBackground(firstInput *StartAgentRunInput) {
	nextInput := firstInput

	for nextInput != nil {
		agentRunService.runAgent(nextInput)

		agentRunService.agentRunQueueMutex.Lock()
		queuedAgentRuns := agentRunService.queuedAgentRunsByIssueUuid[firstInput.IssueUuid]
		nextInput = nil

		if len(queuedAgentRuns) == 0 {
			delete(agentRunService.queuedAgentRunsByIssueUuid, firstInput.IssueUuid)
		} else {
			nextInput = queuedAgentRuns[0]
			agentRunService.queuedAgentRunsByIssueUuid[firstInput.IssueUuid] = queuedAgentRuns[1:]
		}
		agentRunService.agentRunQueueMutex.Unlock()
	}
}

// runAgent runs one agent and posts its answer or its failure to Linear.
func (agentRunService *AgentRunService) runAgent(input *StartAgentRunInput) {
	agentRunCtx, cancelAgentRun := context.WithTimeout(agentRunService.runContext, agentRunService.agentRunTimeout)
	defer cancelAgentRun()

	agentRunResult, err := agentRunService.executeAgentRun(agentRunCtx, input)
	if err != nil {
		agentRunService.appLogger.Error().
			Err(err).
			Str("agent_session_uuid", input.AgentSessionUuid).
			Msg("agent run failed")

		agentRunService.postAgentActivityOrLogFailure(input, &infra.LinearAgentActivityContent{
			Type: infra.ErrorLinearAgentActivityTypeEnum,
			Body: "The agent run failed: " + err.Error(),
		})

		return
	}

	agentRunService.appLogger.Info().
		Str("agent_session_uuid", input.AgentSessionUuid).
		Str("cli_session_id", agentRunResult.CliSessionId).
		Msg("agent run finished")

	finalActivityContent := &infra.LinearAgentActivityContent{
		Type: infra.ResponseLinearAgentActivityTypeEnum,
		Body: agentRunResult.FinalMessage,
	}

	agentQuestion, finalMessageIsQuestion := strings.CutPrefix(strings.TrimSpace(agentRunResult.FinalMessage), agentQuestionMarker)
	if finalMessageIsQuestion {
		finalActivityContent.Type = infra.ElicitationLinearAgentActivityTypeEnum
		finalActivityContent.Body = strings.TrimSpace(agentQuestion)
	}

	agentRunService.postAgentActivityOrLogFailure(input, finalActivityContent)
}

// executeAgentRun prepares the worktree of the issue and runs the agent in it.
func (agentRunService *AgentRunService) executeAgentRun(agentRunCtx context.Context, input *StartAgentRunInput) (*infra.AgentRunResult, error) {
	issue, err := agentRunService.issueReadRepo.GetIssueByUuid(agentRunCtx, input.IssueUuid)
	if err != nil {
		return nil, fmt.Errorf("read the issue: %w", err)
	}

	project, err := agentRunService.projectReadRepo.GetProjectByUuid(agentRunCtx, issue.ProjectUuid)
	if err != nil {
		return nil, fmt.Errorf("read the project: %w", err)
	}

	worktreePath := filepath.Join(agentRunService.worktreesPath, filepath.FromSlash(project.GithubRepository), strings.ToLower(issue.Identifier))
	branchName := strings.ToLower(issue.Identifier)

	if issue.WorktreePath != nil && issue.BranchName != nil {
		worktreePath = *issue.WorktreePath
		branchName = *issue.BranchName
	}

	if _, err := os.Stat(worktreePath); err != nil {
		if _, err := agentRunService.gitClient.RunGitCommand(agentRunCtx, project.LocalRepositoryPath, "fetch", "origin"); err != nil {
			return nil, err
		}

		if _, err := agentRunService.gitClient.RunGitCommand(agentRunCtx, project.LocalRepositoryPath, "remote", "set-head", "origin", "--auto"); err != nil {
			return nil, err
		}

		if _, err := agentRunService.gitClient.RunGitCommand(agentRunCtx, project.LocalRepositoryPath, "worktree", "prune"); err != nil {
			return nil, err
		}

		_, branchLookupErr := agentRunService.gitClient.RunGitCommand(
			agentRunCtx,
			project.LocalRepositoryPath,
			"rev-parse", "--verify", "--quiet", "refs/heads/"+branchName,
		)

		worktreeAddArgs := []string{"worktree", "add", "--no-track", "-b", branchName, worktreePath, "origin/HEAD"}
		if branchLookupErr == nil {
			worktreeAddArgs = []string{"worktree", "add", worktreePath, branchName}
		}

		if _, err := agentRunService.gitClient.RunGitCommand(agentRunCtx, project.LocalRepositoryPath, worktreeAddArgs...); err != nil {
			return nil, err
		}

		agentRunService.appLogger.Info().
			Str("issue_identifier", issue.Identifier).
			Str("worktree_path", worktreePath).
			Msg("worktree created")
	}

	if err := agentRunService.issueWriteRepo.SetIssueWorktree(agentRunCtx, issue.Uuid, worktreePath, branchName); err != nil {
		return nil, fmt.Errorf("store the worktree of the issue: %w", err)
	}

	resumeCliSessionId := ""

	if input.ResumeCliSession {
		agentSession, err := agentRunService.agentSessionReadRepo.GetAgentSessionByLinearAgentSessionUuid(agentRunCtx, input.LinearAgentSessionUuid)
		if err != nil {
			return nil, fmt.Errorf("read the agent session: %w", err)
		}

		if agentSession != nil && agentSession.CliSessionId != nil {
			resumeCliSessionId = *agentSession.CliSessionId
		}
	}

	githubAppClient, err := agentRunService.githubAppClientRegistry.GetGithubAppClient(input.AgentKind)
	if err != nil {
		return nil, err
	}

	githubLogin, err := newAgentGithubLogin(agentRunCtx, githubAppClient, project.GithubRepository)
	if err != nil {
		return nil, fmt.Errorf("log in as the GitHub App of the agent: %w", err)
	}

	tokenRenewalCtx, stopTokenRenewal := context.WithCancel(agentRunCtx)
	tokenRenewalStopped := make(chan struct{})

	go func() {
		defer close(tokenRenewalStopped)
		githubLogin.keepTokenRenewed(tokenRenewalCtx, agentRunService.appLogger)
	}()

	defer func() {
		stopTokenRenewal()
		<-tokenRenewalStopped
		githubLogin.remove()
	}()

	waitingAgentSteps := make(chan *infra.AgentStep, maxWaitingAgentSteps)
	agentStepsPosted := make(chan struct{})

	go func() {
		defer close(agentStepsPosted)
		agentRunService.postAgentSteps(input, waitingAgentSteps)
	}()

	// The steps are posted before the final message, so Linear shows them in order.
	defer func() {
		close(waitingAgentSteps)
		<-agentStepsPosted
	}()

	agentRunService.appLogger.Info().
		Str("agent_kind", string(input.AgentKind)).
		Str("issue_identifier", issue.Identifier).
		Str("github_login", githubLogin.botIdentity.Login).
		Str("resumed_cli_session_id", resumeCliSessionId).
		Msg("agent run started")

	return agentRunService.agentCLIClient.RunAgent(agentRunCtx, &infra.AgentRunRequest{
		AgentKind:          input.AgentKind,
		ResumeCliSessionId: resumeCliSessionId,
		WorkingDirectory:   worktreePath,
		Prompt:             input.Prompt,
		BridgeInstructions: fmt.Sprintf(bridgeInstructionsFormat, issue.Identifier, branchName, githubLogin.botIdentity.Login),
		AgentEnvironment:   githubLogin.agentEnvironment(),
		AgentStepTaken: func(agentStep *infra.AgentStep) {
			select {
			case waitingAgentSteps <- agentStep:
			default:
				agentRunService.appLogger.Warn().
					Str("agent_session_uuid", input.AgentSessionUuid).
					Msg("too many agent steps wait for Linear, so the bridge drops this step")
			}
		},
		CliSessionStarted: func(cliSessionId string) {
			err := agentRunService.agentSessionWriteRepo.SetCliSessionId(agentRunCtx, input.AgentSessionUuid, cliSessionId)
			if err != nil {
				agentRunService.appLogger.Error().
					Err(err).
					Str("agent_session_uuid", input.AgentSessionUuid).
					Msg("failed to store the CLI session ID")
			}
		},
	})
}

// postAgentSteps posts each step to Linear, one after the other, until waitingAgentSteps is closed.
func (agentRunService *AgentRunService) postAgentSteps(input *StartAgentRunInput, waitingAgentSteps <-chan *infra.AgentStep) {
	for agentStep := range waitingAgentSteps {
		// Linear needs a body for a thought, and a parameter for an action.
		if agentStep.Message == "" && agentStep.Parameter == "" {
			continue
		}

		stepActivityContent := &infra.LinearAgentActivityContent{
			Type:      infra.ActionLinearAgentActivityTypeEnum,
			Action:    agentStep.Action,
			Parameter: agentStep.Parameter,
		}

		if agentStep.Action == "" {
			stepActivityContent = &infra.LinearAgentActivityContent{
				Type: infra.ThoughtLinearAgentActivityTypeEnum,
				Body: agentStep.Message,
			}
		}

		agentRunService.postAgentActivityOrLogFailure(input, stepActivityContent)
	}
}

// postAgentActivityOrLogFailure posts with its own timeout, so a reply works also after the run timed out.
func (agentRunService *AgentRunService) postAgentActivityOrLogFailure(input *StartAgentRunInput, activityContent *infra.LinearAgentActivityContent) {
	replyCtx, cancelReply := context.WithTimeout(context.WithoutCancel(agentRunService.runContext), linearReplyTimeout)
	defer cancelReply()

	err := agentRunService.linearClientRegistry.CreateAgentActivity(replyCtx, input.AgentKind, input.LinearAgentSessionUuid, activityContent)
	if err != nil {
		agentRunService.appLogger.Error().
			Err(err).
			Str("linear_agent_session_uuid", input.LinearAgentSessionUuid).
			Msg("failed to post the agent activity to Linear")
	}
}
