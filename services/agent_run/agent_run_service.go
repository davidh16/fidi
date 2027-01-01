package agent_run

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	pendingAgentRunModel "github.com/davidh16/fidi/models/pending_agent_run"
	agentSessionRepo "github.com/davidh16/fidi/repos/agent_session"
	issueRepo "github.com/davidh16/fidi/repos/issue"
	pendingAgentRunRepo "github.com/davidh16/fidi/repos/pending_agent_run"
	projectRepo "github.com/davidh16/fidi/repos/project"
	"github.com/davidh16/fidi/services"
	"github.com/davidh16/fidi/services/sentinel_errors"
	"github.com/davidh16/fidi/validator"

	"github.com/google/uuid"
)

const defaultAgentRunTimeout = 2 * time.Hour

const (
	defaultContextHandoffTokens = 250000
	MinContextHandoffTokens     = 50000
	MaxContextHandoffTokens     = 1000000
)

const usageLimitWaitWithoutResetTime = 30 * time.Minute

// The bridge wakes an agent this long after the reported reset time.
const usageLimitResetMargin = time.Minute

// A run that waits for its usage limit compares the clock with the reset time at least this often.
const usageLimitResetCheckInterval = time.Minute

// The bridge gives Linear this long to accept one reply.
const linearReplyTimeout = 10 * time.Second

// A run keeps at most this many steps that wait to be posted to Linear, and drops later steps.
const maxWaitingAgentSteps = 100

// A final message that starts with this marker is a question to the person.
const agentQuestionMarker = "QUESTION:"

// The bridge gives the database this long for one call.
const databaseCallTimeout = 5 * time.Second

// The verbs take the branch name and the folder of the other worktree.
const branchInOtherWorktreeMessageFormat = "the branch %s is checked out in another folder: %s. Switch that folder to another branch, then write to me again"

const agentRunQueuedMessage = "An earlier run on this issue has not ended yet. I will work on your message when it ends."

const agentRunInterruptedMessage = "Fidi stopped. I will continue the work when it starts again."

const agentRunContinuedMessage = "Fidi started again. I continue the work."

const agentRunStoppedMessage = "I stopped the work, as you asked. Write a new message to continue."

const noAgentRunToStopMessage = "No work was running or waiting in this session, so there was nothing to stop."

const issueMovedAwayMessage = "I stopped the work, because this issue moves to another computer."

// The bridge checks at this interval whether the stopped runs of a moving issue have ended.
const issueRunsStopCheckInterval = 100 * time.Millisecond

// The bridge waits this long for the stopped runs of an issue to end.
const issueRunsStopTimeout = 30 * time.Second

// The agent gets this long to write the handoff of a moving issue.
const issueMoveHandoffTimeout = 8 * time.Minute

// The agent receives this prompt in the CLI session of the main agent session when the issue moves to another computer.
const issueMoveHandoffPrompt = `This issue moves to another computer now, and another session continues your work there. First commit all changes in the worktree as work in progress, and push the branch to origin.
Then write a handoff document for the new session. Include the goal, what is done, what is still open, the decisions and their reasons, the important files, and the state of the branch and the pull request.
Your final message is the handoff document, and nothing else.`

const contextHandoffStartedMessageFormat = "My context has %d tokens, so I write a handoff and continue in a fresh session."

const contextHandoffFinishedMessage = "I continue in a fresh session. It starts from my handoff."

const contextHandoffFailedMessage = "The handoff to a fresh session failed, so I keep the current session."

// The agent receives this prompt in its full CLI session, and its final message becomes the first prompt of the fresh session.
const contextHandoffPrompt = `Your context is large, so a fresh session will continue your work on this issue. Write a handoff document for that session.
Include the goal, what is done, what is still open, the decisions and their reasons, the important files, and the state of the branch and the pull request.
Do not change any file. Your final message is the handoff document, and nothing else.`

// The verb takes the handoff document.
const freshCliSessionPromptFormat = `You continue the work of an earlier session on this issue. Its handoff document follows.

<handoff>
%s
</handoff>

Read the handoff, and check the state of the worktree. Do not start new work. Reply only with "Ready."`

const usageHandoffStartedMessageFormat = "My usage is at %.0f%%, so I write a handoff in case you delegate this issue to the other agent."

const usageHandoffFinishedMessageFormat = "I wrote a handoff. If you delegate this issue to the other agent, it starts from this handoff:\n\n%s"

const usageHandoffFailedMessage = "I could not write the handoff for the other agent."

// The verb takes the time at which the agent continues.
const usageLimitReachedMessageFormat = "I stopped because I reached my usage limit. I continue at %s. Write to me to try again sooner, or delegate this issue to the other agent."

// The verbs take the used percentage, the window of the limit, and the time at which the agent continues.
const usageStopMessageFormat = "I stopped at %.0f%% of my %s usage limit. I continue at %s. Write to me to try again sooner, or delegate this issue to the other agent."

// The verbs take the used percentage, the name of the limit, and the time at which the agent starts.
const usageStopBeforeStartMessageFormat = "I am at %.0f%% of my %s, so I start at %s. Write to me to try sooner, or delegate this issue to the other agent."

// usageLimitResetTimeLayout is the Go time layout of the reset time in the usage messages, for example "18:00 on 14 December".
const usageLimitResetTimeLayout = "15:04 on 2 January"

const usageLimitResetMessage = "My usage limit has reset, so I continue the work."

const usageLimitRetryMessage = "I try again now, before the reset time of my usage limit."

const issueDelegatedMessage = "This issue now belongs to the other agent, so I do not continue."

// The verbs take the agent that stopped, and its unfinished messages.
const unfinishedMessagesPromptFormat = "\n\nThe %s agent worked on this issue before you, and it stopped at its usage limit. Continue its work on the same branch. It did not finish the messages below, so work on them too.\n\n<unfinished_messages>\n%s\n</unfinished_messages>"

// The verb takes the handoff document of the agent that stopped.
const unfinishedWorkHandoffPromptFormat = "\n\nIts handoff document follows.\n\n<handoff>\n%s\n</handoff>"

// The agent receives this prompt in its full CLI session near its usage limit.
const usageHandoffPrompt = `Your usage limit is near, so the other coding agent may continue your work on this issue. Write a handoff document for it.
Include the goal, what is done, what is still open, the decisions and their reasons, the important files, and the state of the branch and the pull request.
Do not change any file. Your final message is the handoff document, and nothing else.`

// The agent receives this prompt in its CLI session after its usage limit has reset.
const usageLimitContinuePrompt = "Your last run stopped at the usage limit of your subscription, and the limit has reset now. Check the state of the worktree, and then continue the work from the last message of the person."

// The agent receives this prompt in its CLI session when the bridge stopped during the run.
const interruptedAgentRunPrompt = "Fidi stopped while you worked, and it stopped your last command. Check the state of the worktree, and then continue the work."

// The verbs take the issue identifier, the branch name and the login of the GitHub App bot.
const bridgeInstructionsFormat = `You work on Linear issue %[1]s, and no person watches you while you work.
Ask a question only when the issue or the spec is unclear or not planned, and you cannot choose a reasonable option yourself. Then stop the work, and make the question your final message. Start that message with "QUESTION:". The person answers in Linear, and you then continue in this session.
In all other cases, do not ask. Choose a reasonable option, and explain it in your final message.
Work only in the current folder. It is a git worktree on branch %[2]s.
On GitHub you act as the GitHub App user %[3]s. gh and git already use its login, and new commits already have it as author and committer. Do not use another GitHub login, and do not change the git author. To verify the identity and its repository access, run: gh api /installation/repositories --jq '.repositories[].full_name'
When the work is done, commit the changes, push the branch to origin, and open a pull request with "gh pr create" against the default branch. Put %[1]s at the start of the pull request title.
Your final message is posted to the Linear issue. Summarize what you did, and give the URL of the pull request.`

// An agent stops at this usage of a window, and it works until the limit of a window that is not in this map.
var usageStopPercentsByWindow = map[infra.AgentUsageWindowEnum]float64{
	infra.FiveHourAgentUsageWindowEnum: 95,
	infra.WeeklyAgentUsageWindowEnum:   99,
}

// Each agent has its own context handoff limit.
var contextHandoffTokensSettingNamesByAgentKind = map[agentSessionModel.AgentKindEnum]string{
	agentSessionModel.ClaudeAgentKindEnum: "CONTEXT_HANDOFF_CLAUDE_TOKENS",
	agentSessionModel.CodexAgentKindEnum:  "CONTEXT_HANDOFF_CODEX_TOKENS",
}

// queuedAgentRun is a run in memory, with the database row that keeps it over a restart.
type queuedAgentRun struct {
	input               *StartAgentRunInput
	pendingAgentRunUuid string
	// continuesInterruptedRun is set when the bridge stopped during this run before.
	continuesInterruptedRun bool
	// notBefore is the reset time of the usage limit, zero for at once, and guarded by agentRunQueueMutex.
	notBefore time.Time
	// usageLimitWindow is the window of the reached usage limit, empty after a restart, and guarded by agentRunQueueMutex.
	usageLimitWindow infra.AgentUsageWindowEnum
	// handoffUsageResetsAt is the reset time of the usage at which the agent last wrote a handoff in this run, and only the run itself uses it.
	handoffUsageResetsAt time.Time
	// cancelAgentRun is set while the agent runs, and guarded by agentRunQueueMutex.
	cancelAgentRun context.CancelFunc
	// waitInterrupted receives a signal when this active run must check again whether it still waits for the usage limit.
	waitInterrupted chan struct{}
	// retriesBeforeReset is set when the run must not wait for the reset of the usage limit, and guarded by agentRunQueueMutex.
	retriesBeforeReset bool
	// stopReply is the reply of a run that the person or an issue move stopped, and guarded by agentRunQueueMutex.
	stopReply string
}

type AgentRunServiceInterface interface {
	StartAgentRun(ctx context.Context, input *StartAgentRunInput) error
	// StoreBlockedAgentRun stores the run as blocked, and the run starts only at StartBlockedAgentRun.
	StoreBlockedAgentRun(ctx context.Context, input *StartAgentRunInput) error
	// ListBlockedAgentRuns returns the blocked runs from the oldest to the newest.
	ListBlockedAgentRuns(ctx context.Context) ([]BlockedAgentRunOutput, error)
	// IssueHasAgentRun returns true when a run of the agent works or waits on the issue, also when open issues block the run.
	IssueHasAgentRun(ctx context.Context, input *IssueHasAgentRunInput) (bool, error)
	// RetryUsageLimitedAgentRun starts the run of the agent that waits for its usage limit, and returns false when the issue has no such run.
	RetryUsageLimitedAgentRun(ctx context.Context, input *RetryUsageLimitedAgentRunInput) (bool, error)
	// StartBlockedAgentRun starts the blocked run, and does nothing when the run is no longer stored or no longer blocked.
	StartBlockedAgentRun(ctx context.Context, input *StartBlockedAgentRunInput) error
	StopAgentRuns(ctx context.Context, input *StopAgentRunsInput) error
	// StopIssueAgentRuns stops every run of the issue, and returns when its active run has ended.
	StopIssueAgentRuns(ctx context.Context, input *StopIssueAgentRunsInput) error
	// HandOverIssue stops every run of the issue, and returns the handoff of the main session, or "" when the issue has no CLI session.
	HandOverIssue(ctx context.Context, input *HandOverIssueInput) (string, error)
	ContinuePendingAgentRuns(ctx context.Context) error
	WaitForAgentRuns(ctx context.Context) error
	// ListAgentRunStatuses returns the runs that work or wait now, sorted by issue.
	ListAgentRunStatuses(ctx context.Context) ([]AgentRunStatus, error)
	// GetLatestAgentUsages returns the last usage that the CLI of each agent reported since the bridge started.
	GetLatestAgentUsages(ctx context.Context) map[agentSessionModel.AgentKindEnum]infra.AgentUsage
	GetContextHandoffTokens(ctx context.Context) map[agentSessionModel.AgentKindEnum]int
	// SaveContextHandoffTokens saves the limit for the next runs, and returns the saved limit.
	SaveContextHandoffTokens(ctx context.Context, input *SaveContextHandoffTokensInput) (int, error)
}

type AgentRunService struct {
	runContext                      context.Context
	inputValidator                  *validator.Validator
	appLogger                       *logger.Logger
	projectReadRepo                 projectRepo.ProjectReadRepoInterface
	issueReadRepo                   issueRepo.IssueReadRepoInterface
	issueWriteRepo                  issueRepo.IssueWriteRepoInterface
	agentSessionReadRepo            agentSessionRepo.AgentSessionReadRepoInterface
	agentSessionWriteRepo           agentSessionRepo.AgentSessionWriteRepoInterface
	pendingAgentRunReadRepo         pendingAgentRunRepo.PendingAgentRunReadRepoInterface
	pendingAgentRunWriteRepo        pendingAgentRunRepo.PendingAgentRunWriteRepoInterface
	gitClient                       infra.GitClientInterface
	agentCliClient                  infra.AgentCliClientInterface
	linearClientRegistry            infra.LinearClientRegistryInterface
	githubAppClientRegistry         infra.GithubAppClientRegistryInterface
	agentGithubLoginClient          infra.AgentGithubLoginClientInterface
	bridgeSettingsClient            infra.BridgeSettingsClientInterface
	worktreesPath                   string
	agentRunTimeout                 time.Duration
	contextHandoffTokensMutex       sync.RWMutex
	contextHandoffTokensByAgentKind map[agentSessionModel.AgentKindEnum]int
	agentRunQueueMutex              sync.Mutex
	// An issue is in this map while it has an active run, with the runs that wait for it.
	queuedAgentRunsByIssueUuid   map[string][]*queuedAgentRun
	activeAgentRunsByIssueUuid   map[string]*queuedAgentRun
	runningIssueQueuesWaitGroup  sync.WaitGroup
	latestAgentUsageMutex        sync.Mutex
	latestAgentUsagesByAgentKind map[agentSessionModel.AgentKindEnum]infra.AgentUsage
	// An agent is in this map while its last known usage is at the stop, and latestAgentUsageMutex guards it.
	usageStopsByAgentKind map[agentSessionModel.AgentKindEnum]infra.AgentUsage
}

// NewAgentRunService reads WORKTREES_PATH, AGENT_RUN_TIMEOUT and CONTEXT_HANDOFF_<AGENT>_TOKENS, and stops the agent runs when runContext ends.
func NewAgentRunService(
	runContext context.Context,
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	projectReadRepo projectRepo.ProjectReadRepoInterface,
	issueReadRepo issueRepo.IssueReadRepoInterface,
	issueWriteRepo issueRepo.IssueWriteRepoInterface,
	agentSessionReadRepo agentSessionRepo.AgentSessionReadRepoInterface,
	agentSessionWriteRepo agentSessionRepo.AgentSessionWriteRepoInterface,
	pendingAgentRunReadRepo pendingAgentRunRepo.PendingAgentRunReadRepoInterface,
	pendingAgentRunWriteRepo pendingAgentRunRepo.PendingAgentRunWriteRepoInterface,
	gitClient infra.GitClientInterface,
	agentCliClient infra.AgentCliClientInterface,
	linearClientRegistry infra.LinearClientRegistryInterface,
	githubAppClientRegistry infra.GithubAppClientRegistryInterface,
	agentGithubLoginClient infra.AgentGithubLoginClientInterface,
	bridgeSettingsClient infra.BridgeSettingsClientInterface,
) (*AgentRunService, error) {
	worktreesPath, err := bridgeSettingsClient.PathSetting("WORKTREES_PATH", "worktrees")
	if err != nil {
		return nil, err
	}

	if !filepath.IsAbs(worktreesPath) {
		return nil, errors.New("set WORKTREES_PATH to a full path")
	}

	agentRunTimeout := defaultAgentRunTimeout

	agentRunTimeoutText := bridgeSettingsClient.ReadSetting("AGENT_RUN_TIMEOUT")
	if agentRunTimeoutText != "" {
		parsedAgentRunTimeout, err := time.ParseDuration(agentRunTimeoutText)
		if err != nil || parsedAgentRunTimeout <= 0 {
			return nil, fmt.Errorf("set AGENT_RUN_TIMEOUT to a positive duration such as 2h, not %q", agentRunTimeoutText)
		}

		agentRunTimeout = parsedAgentRunTimeout
	}

	contextHandoffTokensByAgentKind := map[agentSessionModel.AgentKindEnum]int{}

	for agentKind, contextHandoffTokensSettingName := range contextHandoffTokensSettingNamesByAgentKind {
		contextHandoffTokensByAgentKind[agentKind] = defaultContextHandoffTokens

		contextHandoffTokensText := bridgeSettingsClient.ReadSetting(contextHandoffTokensSettingName)
		if contextHandoffTokensText == "" {
			continue
		}

		parsedContextHandoffTokens, err := parseContextHandoffTokens(contextHandoffTokensText)
		if err != nil {
			return nil, fmt.Errorf(
				"set %s to a number from %d to %d, such as %d: %w",
				contextHandoffTokensSettingName,
				MinContextHandoffTokens,
				MaxContextHandoffTokens,
				defaultContextHandoffTokens,
				err,
			)
		}

		contextHandoffTokensByAgentKind[agentKind] = parsedContextHandoffTokens
	}

	return &AgentRunService{
		runContext:                      runContext,
		inputValidator:                  inputValidator,
		appLogger:                       appLogger,
		projectReadRepo:                 projectReadRepo,
		issueReadRepo:                   issueReadRepo,
		issueWriteRepo:                  issueWriteRepo,
		agentSessionReadRepo:            agentSessionReadRepo,
		agentSessionWriteRepo:           agentSessionWriteRepo,
		pendingAgentRunReadRepo:         pendingAgentRunReadRepo,
		pendingAgentRunWriteRepo:        pendingAgentRunWriteRepo,
		gitClient:                       gitClient,
		agentCliClient:                  agentCliClient,
		linearClientRegistry:            linearClientRegistry,
		githubAppClientRegistry:         githubAppClientRegistry,
		agentGithubLoginClient:          agentGithubLoginClient,
		bridgeSettingsClient:            bridgeSettingsClient,
		worktreesPath:                   worktreesPath,
		agentRunTimeout:                 agentRunTimeout,
		contextHandoffTokensByAgentKind: contextHandoffTokensByAgentKind,
		queuedAgentRunsByIssueUuid:      map[string][]*queuedAgentRun{},
		activeAgentRunsByIssueUuid:      map[string]*queuedAgentRun{},
		latestAgentUsagesByAgentKind:    map[agentSessionModel.AgentKindEnum]infra.AgentUsage{},
		usageStopsByAgentKind:           map[agentSessionModel.AgentKindEnum]infra.AgentUsage{},
	}, nil
}

// StartAgentRun stores the run, and starts it in the background after the earlier runs of its issue.
func (agentRunService *AgentRunService) StartAgentRun(ctx context.Context, input *StartAgentRunInput) error {
	if err := agentRunService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidAgentRunInputErrCategory,
			sentinel_errors.InvalidAgentRunInputErrMessage,
			err,
		)
	}

	storeCtx, cancelStore := context.WithTimeout(context.WithoutCancel(agentRunService.runContext), databaseCallTimeout)
	defer cancelStore()

	pendingAgentRun := &pendingAgentRunModel.PendingAgentRun{
		Uuid:             uuid.NewString(),
		IssueUuid:        input.IssueUuid,
		AgentSessionUuid: input.AgentSessionUuid,
		Prompt:           input.Prompt,
		ResumeCliSession: input.ResumeCliSession,
	}

	if err := agentRunService.pendingAgentRunWriteRepo.CreatePendingAgentRun(storeCtx, pendingAgentRun); err != nil {
		return services.Internal(sentinel_errors.AgentRunStorageFailedErrCategory, fmt.Errorf("store the agent run: %w", err))
	}

	if agentRunService.runContext.Err() != nil {
		agentRunService.appLogger.Info().
			Str("agent_session_uuid", input.AgentSessionUuid).
			Msg("agent run stored for the next start of the bridge")

		return nil
	}

	agentRunService.agentRunQueueMutex.Lock()
	runIsQueued := agentRunService.queueAgentRun(&queuedAgentRun{
		input:               input,
		pendingAgentRunUuid: pendingAgentRun.Uuid,
	})
	agentRunService.agentRunQueueMutex.Unlock()

	if runIsQueued {
		agentRunService.appLogger.Info().
			Str("agent_session_uuid", input.AgentSessionUuid).
			Msg("agent run queued")

		agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
			Type: infra.ThoughtLinearAgentActivityTypeEnum,
			Body: agentRunQueuedMessage,
		})
	}

	return nil
}

func (agentRunService *AgentRunService) StoreBlockedAgentRun(ctx context.Context, input *StartAgentRunInput) error {
	if err := agentRunService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidAgentRunInputErrCategory,
			sentinel_errors.InvalidAgentRunInputErrMessage,
			err,
		)
	}

	storeCtx, cancelStore := context.WithTimeout(context.WithoutCancel(agentRunService.runContext), databaseCallTimeout)
	defer cancelStore()

	blockedPendingAgentRun := &pendingAgentRunModel.PendingAgentRun{
		Uuid:             uuid.NewString(),
		IssueUuid:        input.IssueUuid,
		AgentSessionUuid: input.AgentSessionUuid,
		Prompt:           input.Prompt,
		ResumeCliSession: input.ResumeCliSession,
		BlockedByIssues:  true,
	}

	if err := agentRunService.pendingAgentRunWriteRepo.CreatePendingAgentRun(storeCtx, blockedPendingAgentRun); err != nil {
		return services.Internal(sentinel_errors.AgentRunStorageFailedErrCategory, fmt.Errorf("store the blocked agent run: %w", err))
	}

	agentRunService.appLogger.Info().
		Str("agent_session_uuid", input.AgentSessionUuid).
		Msg("blocked agent run stored")

	return nil
}

func (agentRunService *AgentRunService) ListBlockedAgentRuns(ctx context.Context) ([]BlockedAgentRunOutput, error) {
	blockedPendingAgentRuns, err := agentRunService.pendingAgentRunReadRepo.ListBlockedPendingAgentRuns(ctx)
	if err != nil {
		return nil, services.Internal(sentinel_errors.AgentRunStorageFailedErrCategory, fmt.Errorf("read the blocked agent runs: %w", err))
	}

	blockedAgentRuns := make([]BlockedAgentRunOutput, 0, len(blockedPendingAgentRuns))

	for _, blockedPendingAgentRun := range blockedPendingAgentRuns {
		agentSession, err := agentRunService.agentSessionReadRepo.GetAgentSessionByUuid(ctx, blockedPendingAgentRun.AgentSessionUuid)
		if err != nil || agentSession == nil {
			return nil, services.Internal(
				sentinel_errors.AgentRunStorageFailedErrCategory,
				errors.Join(fmt.Errorf("read the agent session %s of a blocked agent run", blockedPendingAgentRun.AgentSessionUuid), err),
			)
		}

		issue, err := agentRunService.issueReadRepo.GetIssueByUuid(ctx, blockedPendingAgentRun.IssueUuid)
		if err != nil {
			return nil, services.Internal(sentinel_errors.AgentRunStorageFailedErrCategory, fmt.Errorf("read the issue of a blocked agent run: %w", err))
		}

		blockedAgentRuns = append(blockedAgentRuns, BlockedAgentRunOutput{
			PendingAgentRunUuid:    blockedPendingAgentRun.Uuid,
			AgentSessionUuid:       agentSession.Uuid,
			AgentKind:              agentSession.AgentKind,
			LinearAgentSessionUuid: agentSession.LinearAgentSessionUuid,
			IssueUuid:              issue.Uuid,
			LinearIssueUuid:        issue.LinearIssueUuid,
			IssueIdentifier:        issue.Identifier,
		})
	}

	return blockedAgentRuns, nil
}

func (agentRunService *AgentRunService) IssueHasAgentRun(ctx context.Context, input *IssueHasAgentRunInput) (bool, error) {
	if err := agentRunService.inputValidator.Struct(input); err != nil {
		return false, services.BadRequest(
			sentinel_errors.InvalidAgentRunInputErrCategory,
			sentinel_errors.InvalidAgentRunInputErrMessage,
			err,
		)
	}

	pendingAgentRuns, err := agentRunService.pendingAgentRunReadRepo.ListPendingAgentRuns(ctx)
	if err != nil {
		return false, services.Internal(sentinel_errors.AgentRunStorageFailedErrCategory, fmt.Errorf("read the stored agent runs: %w", err))
	}

	for _, pendingAgentRun := range pendingAgentRuns {
		if pendingAgentRun.IssueUuid != input.IssueUuid {
			continue
		}

		agentSession, err := agentRunService.agentSessionReadRepo.GetAgentSessionByUuid(ctx, pendingAgentRun.AgentSessionUuid)
		if err != nil {
			return false, services.Internal(
				sentinel_errors.AgentRunStorageFailedErrCategory,
				fmt.Errorf("read the agent session %s of a stored agent run: %w", pendingAgentRun.AgentSessionUuid, err),
			)
		}

		if agentSession != nil && agentSession.AgentKind == input.AgentKind {
			return true, nil
		}
	}

	return false, nil
}

func (agentRunService *AgentRunService) RetryUsageLimitedAgentRun(ctx context.Context, input *RetryUsageLimitedAgentRunInput) (bool, error) {
	if err := agentRunService.inputValidator.Struct(input); err != nil {
		return false, services.BadRequest(
			sentinel_errors.InvalidAgentRunInputErrCategory,
			sentinel_errors.InvalidAgentRunInputErrMessage,
			err,
		)
	}

	agentRunService.agentRunQueueMutex.Lock()
	defer agentRunService.agentRunQueueMutex.Unlock()

	activeAgentRun := agentRunService.activeAgentRunsByIssueUuid[input.IssueUuid]
	if activeAgentRun == nil || activeAgentRun.input.AgentKind != input.AgentKind || !time.Now().Before(activeAgentRun.notBefore) {
		return false, nil
	}

	activeAgentRun.retriesBeforeReset = true

	select {
	case activeAgentRun.waitInterrupted <- struct{}{}:
	default:
	}

	return true, nil
}

func (agentRunService *AgentRunService) StartBlockedAgentRun(ctx context.Context, input *StartBlockedAgentRunInput) error {
	if err := agentRunService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidAgentRunInputErrCategory,
			sentinel_errors.InvalidAgentRunInputErrMessage,
			err,
		)
	}

	blockedPendingAgentRun, err := agentRunService.pendingAgentRunReadRepo.GetPendingAgentRunByUuid(ctx, input.PendingAgentRunUuid)
	if err != nil {
		return services.Internal(sentinel_errors.AgentRunStorageFailedErrCategory, fmt.Errorf("read the blocked agent run: %w", err))
	}

	if blockedPendingAgentRun == nil || !blockedPendingAgentRun.BlockedByIssues {
		agentRunService.appLogger.Info().
			Str("pending_agent_run_uuid", input.PendingAgentRunUuid).
			Msg("the agent run is no longer blocked, so the bridge does not start it again")

		return nil
	}

	agentSession, err := agentRunService.agentSessionReadRepo.GetAgentSessionByUuid(ctx, blockedPendingAgentRun.AgentSessionUuid)
	if err != nil || agentSession == nil {
		return services.Internal(
			sentinel_errors.AgentRunStorageFailedErrCategory,
			errors.Join(fmt.Errorf("read the agent session %s of the blocked agent run", blockedPendingAgentRun.AgentSessionUuid), err),
		)
	}

	runIsUnblocked, err := agentRunService.pendingAgentRunWriteRepo.SetPendingAgentRunUnblocked(ctx, blockedPendingAgentRun.Uuid)
	if err != nil {
		return services.Internal(sentinel_errors.AgentRunStorageFailedErrCategory, fmt.Errorf("unblock the agent run: %w", err))
	}

	if !runIsUnblocked {
		return nil
	}

	if agentRunService.runContext.Err() != nil {
		agentRunService.appLogger.Info().
			Str("agent_session_uuid", agentSession.Uuid).
			Msg("unblocked agent run stored for the next start of the bridge")

		return nil
	}

	unblockedAgentRunInput := &StartAgentRunInput{
		AgentSessionUuid:       agentSession.Uuid,
		AgentKind:              agentSession.AgentKind,
		LinearAgentSessionUuid: agentSession.LinearAgentSessionUuid,
		IssueUuid:              blockedPendingAgentRun.IssueUuid,
		Prompt:                 blockedPendingAgentRun.Prompt,
		ResumeCliSession:       blockedPendingAgentRun.ResumeCliSession,
	}

	agentRunService.agentRunQueueMutex.Lock()
	runIsQueued := agentRunService.queueAgentRun(&queuedAgentRun{
		input:               unblockedAgentRunInput,
		pendingAgentRunUuid: blockedPendingAgentRun.Uuid,
	})
	agentRunService.agentRunQueueMutex.Unlock()

	agentRunService.appLogger.Info().
		Str("agent_session_uuid", agentSession.Uuid).
		Bool("queued", runIsQueued).
		Msg("blocked agent run started")

	if runIsQueued {
		agentRunService.postAgentActivityOrLogFailure(agentSession.AgentKind, agentSession.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
			Type: infra.ThoughtLinearAgentActivityTypeEnum,
			Body: agentRunQueuedMessage,
		})
	}

	return nil
}

// StopAgentRuns stops the active run and the waiting runs of the agent session, and of no other session.
func (agentRunService *AgentRunService) StopAgentRuns(ctx context.Context, input *StopAgentRunsInput) error {
	if err := agentRunService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidAgentRunInputErrCategory,
			sentinel_errors.InvalidAgentRunInputErrMessage,
			err,
		)
	}

	agentRunService.agentRunQueueMutex.Lock()

	activeAgentRun := agentRunService.activeAgentRunsByIssueUuid[input.IssueUuid]
	activeRunIsStopped := activeAgentRun != nil && activeAgentRun.input.AgentSessionUuid == input.AgentSessionUuid && activeAgentRun.cancelAgentRun != nil

	if activeRunIsStopped {
		activeAgentRun.stopReply = agentRunStoppedMessage
		activeAgentRun.cancelAgentRun()
	}

	keptAgentRuns := []*queuedAgentRun{}
	removedAgentRuns := []*queuedAgentRun{}

	for _, queuedRun := range agentRunService.queuedAgentRunsByIssueUuid[input.IssueUuid] {
		if queuedRun.input.AgentSessionUuid == input.AgentSessionUuid {
			removedAgentRuns = append(removedAgentRuns, queuedRun)
		} else {
			keptAgentRuns = append(keptAgentRuns, queuedRun)
		}
	}

	_, issueHasActiveRun := agentRunService.queuedAgentRunsByIssueUuid[input.IssueUuid]
	if issueHasActiveRun {
		agentRunService.queuedAgentRunsByIssueUuid[input.IssueUuid] = keptAgentRuns
	}

	agentRunService.agentRunQueueMutex.Unlock()

	storeCtx, cancelStore := context.WithTimeout(context.WithoutCancel(agentRunService.runContext), databaseCallTimeout)
	defer cancelStore()

	for _, removedAgentRun := range removedAgentRuns {
		if err := agentRunService.pendingAgentRunWriteRepo.DeletePendingAgentRun(storeCtx, removedAgentRun.pendingAgentRunUuid); err != nil {
			return services.Internal(sentinel_errors.AgentRunStorageFailedErrCategory, fmt.Errorf("delete a stopped agent run: %w", err))
		}
	}

	removedBlockedAgentRunCount, err := agentRunService.pendingAgentRunWriteRepo.DeleteBlockedPendingAgentRunsByAgentSessionUuid(storeCtx, input.AgentSessionUuid)
	if err != nil {
		return services.Internal(sentinel_errors.AgentRunStorageFailedErrCategory, fmt.Errorf("delete the blocked agent runs of the session: %w", err))
	}

	agentRunService.appLogger.Info().
		Str("agent_session_uuid", input.AgentSessionUuid).
		Bool("active_run_stopped", activeRunIsStopped).
		Int("waiting_runs_removed", len(removedAgentRuns)).
		Int64("blocked_runs_removed", removedBlockedAgentRunCount).
		Msg("agent runs stopped by the person")

	// runAgent posts the stop reply of a stopped active run.
	if activeRunIsStopped {
		return nil
	}

	stopReply := agentRunStoppedMessage

	if len(removedAgentRuns) == 0 && removedBlockedAgentRunCount == 0 {
		stopReply = noAgentRunToStopMessage
	}

	agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
		Type: infra.ResponseLinearAgentActivityTypeEnum,
		Body: stopReply,
	})

	return nil
}

func (agentRunService *AgentRunService) StopIssueAgentRuns(ctx context.Context, input *StopIssueAgentRunsInput) error {
	if err := agentRunService.inputValidator.Struct(input); err != nil {
		return services.BadRequest(
			sentinel_errors.InvalidAgentRunInputErrCategory,
			sentinel_errors.InvalidAgentRunInputErrMessage,
			err,
		)
	}

	removedAgentRunCount := agentRunService.stopIssueAgentRuns(input.IssueUuid, input.StopReply)

	stopCtx, cancelStop := context.WithTimeout(ctx, issueRunsStopTimeout)
	defer cancelStop()

	if err := agentRunService.waitUntilIssueRunsEnd(stopCtx, input.IssueUuid); err != nil {
		return services.Internal(sentinel_errors.AgentRunsStopTimedOutErrCategory, err)
	}

	agentRunService.appLogger.Info().
		Str("issue_uuid", input.IssueUuid).
		Int("removed_waiting_runs", removedAgentRunCount).
		Msg("agent runs of the issue stopped")

	return nil
}

func (agentRunService *AgentRunService) HandOverIssue(ctx context.Context, input *HandOverIssueInput) (string, error) {
	if err := agentRunService.inputValidator.Struct(input); err != nil {
		return "", services.BadRequest(
			sentinel_errors.InvalidAgentRunInputErrCategory,
			sentinel_errors.InvalidAgentRunInputErrMessage,
			err,
		)
	}

	removedAgentRunCount := agentRunService.stopIssueAgentRuns(input.IssueUuid, issueMovedAwayMessage)

	handoffCtx, cancelHandoff := context.WithTimeout(agentRunService.runContext, issueMoveHandoffTimeout)
	defer cancelHandoff()

	if err := agentRunService.waitUntilIssueRunsEnd(handoffCtx, input.IssueUuid); err != nil {
		return "", services.Internal(sentinel_errors.IssueHandoffFailedErrCategory, err)
	}

	issue, err := agentRunService.issueReadRepo.GetIssueByUuid(handoffCtx, input.IssueUuid)
	if err != nil {
		return "", services.Internal(sentinel_errors.AgentRunStorageFailedErrCategory, fmt.Errorf("read the issue: %w", err))
	}

	if issue.MainAgentSessionUuid == nil {
		return "", nil
	}

	mainAgentSession, err := agentRunService.agentSessionReadRepo.GetAgentSessionByUuid(handoffCtx, *issue.MainAgentSessionUuid)
	if err != nil {
		return "", services.Internal(sentinel_errors.AgentRunStorageFailedErrCategory, fmt.Errorf("read the main agent session: %w", err))
	}

	if mainAgentSession == nil || mainAgentSession.CliSessionId == nil {
		return "", nil
	}

	handoffResult, err := agentRunService.executeAgentRun(handoffCtx, &StartAgentRunInput{
		AgentSessionUuid:       mainAgentSession.Uuid,
		AgentKind:              mainAgentSession.AgentKind,
		LinearAgentSessionUuid: mainAgentSession.LinearAgentSessionUuid,
		IssueUuid:              issue.Uuid,
		Prompt:                 issueMoveHandoffPrompt,
		ResumeCliSession:       true,
	}, false, nil)
	if err != nil {
		return "", services.Internal(sentinel_errors.IssueHandoffFailedErrCategory, fmt.Errorf("write the handoff of the moving issue: %w", err))
	}

	agentRunService.appLogger.Info().
		Str("issue_identifier", issue.Identifier).
		Int("removed_waiting_runs", removedAgentRunCount).
		Msg("issue handed over to another computer")

	return handoffResult.FinalMessage, nil
}

// ContinuePendingAgentRuns starts the stored runs that are not blocked again in the order in which they came, once before the server starts.
func (agentRunService *AgentRunService) ContinuePendingAgentRuns(ctx context.Context) error {
	pendingAgentRuns, err := agentRunService.pendingAgentRunReadRepo.ListPendingAgentRuns(ctx)
	if err != nil {
		return services.Internal(sentinel_errors.AgentRunStorageFailedErrCategory, fmt.Errorf("read the stored agent runs: %w", err))
	}

	storedAgentRuns := []*queuedAgentRun{}

	for _, pendingAgentRun := range pendingAgentRuns {
		if pendingAgentRun.BlockedByIssues {
			continue
		}

		agentSession, err := agentRunService.agentSessionReadRepo.GetAgentSessionByUuid(ctx, pendingAgentRun.AgentSessionUuid)
		if err != nil {
			return services.Internal(sentinel_errors.AgentRunStorageFailedErrCategory, fmt.Errorf("read the agent session of a stored agent run: %w", err))
		}

		if agentSession == nil {
			return services.Internal(sentinel_errors.AgentRunStorageFailedErrCategory, fmt.Errorf("the agent session %s of a stored agent run does not exist", pendingAgentRun.AgentSessionUuid))
		}

		storedAgentRun := &queuedAgentRun{
			input: &StartAgentRunInput{
				AgentSessionUuid:       agentSession.Uuid,
				AgentKind:              agentSession.AgentKind,
				LinearAgentSessionUuid: agentSession.LinearAgentSessionUuid,
				IssueUuid:              pendingAgentRun.IssueUuid,
				Prompt:                 pendingAgentRun.Prompt,
				ResumeCliSession:       pendingAgentRun.ResumeCliSession,
			},
			pendingAgentRunUuid: pendingAgentRun.Uuid,
		}

		// A run that stopped after its CLI session started resumes that session with the interrupted prompt.
		if pendingAgentRun.StartedAt != nil && agentSession.CliSessionId != nil {
			storedAgentRun.input.Prompt = interruptedAgentRunPrompt
			storedAgentRun.input.ResumeCliSession = true
			storedAgentRun.continuesInterruptedRun = true
		}

		if pendingAgentRun.NotBefore != nil {
			storedAgentRun.notBefore = *pendingAgentRun.NotBefore
			storedAgentRun.continuesInterruptedRun = false

			if pendingAgentRun.StartedAt != nil && agentSession.CliSessionId != nil {
				storedAgentRun.input.Prompt = usageLimitContinuePrompt
			}
		}

		agentRunService.appLogger.Info().
			Str("agent_session_uuid", agentSession.Uuid).
			Bool("continues_interrupted_run", storedAgentRun.continuesInterruptedRun).
			Msg("stored agent run continued")

		storedAgentRuns = append(storedAgentRuns, storedAgentRun)
	}

	// No run starts before the queue of each issue is complete.
	agentRunService.agentRunQueueMutex.Lock()
	defer agentRunService.agentRunQueueMutex.Unlock()

	for _, storedAgentRun := range storedAgentRuns {
		agentRunService.queueAgentRun(storedAgentRun)
	}

	return nil
}

// WaitForAgentRuns waits until every run has stopped after runContext ended, or until ctx ends.
func (agentRunService *AgentRunService) WaitForAgentRuns(ctx context.Context) error {
	agentRunsStopped := make(chan struct{})

	go func() {
		agentRunService.runningIssueQueuesWaitGroup.Wait()
		close(agentRunsStopped)
	}()

	select {
	case <-agentRunsStopped:
		return nil
	case <-ctx.Done():
		return services.Internal(sentinel_errors.AgentRunsStopTimedOutErrCategory, fmt.Errorf("the agent runs did not stop in time: %w", ctx.Err()))
	}
}

func (agentRunService *AgentRunService) ListAgentRunStatuses(ctx context.Context) ([]AgentRunStatus, error) {
	type agentRunSnapshot struct {
		agentRunStatus AgentRunStatus
		issueUuid      string
	}

	agentRunSnapshots := []agentRunSnapshot{}

	agentRunService.agentRunQueueMutex.Lock()

	for issueUuid, activeAgentRun := range agentRunService.activeAgentRunsByIssueUuid {
		activeAgentRunStatus := AgentRunStatus{
			AgentKind: activeAgentRun.input.AgentKind,
			State:     WorkingAgentRunStateEnum,
		}

		if time.Now().Before(activeAgentRun.notBefore) {
			activeAgentRunStatus.State = WaitingForUsageLimitAgentRunStateEnum
			activeAgentRunStatus.UsageLimitWindow = activeAgentRun.usageLimitWindow
			activeAgentRunStatus.ContinuesAt = activeAgentRun.notBefore
		}

		agentRunSnapshots = append(agentRunSnapshots, agentRunSnapshot{
			agentRunStatus: activeAgentRunStatus,
			issueUuid:      issueUuid,
		})
	}

	for issueUuid, queuedAgentRuns := range agentRunService.queuedAgentRunsByIssueUuid {
		for _, waitingAgentRun := range queuedAgentRuns {
			agentRunSnapshots = append(agentRunSnapshots, agentRunSnapshot{
				agentRunStatus: AgentRunStatus{
					AgentKind: waitingAgentRun.input.AgentKind,
					State:     QueuedAgentRunStateEnum,
				},
				issueUuid: issueUuid,
			})
		}
	}

	agentRunService.agentRunQueueMutex.Unlock()

	agentRunStatuses := make([]AgentRunStatus, 0, len(agentRunSnapshots))

	for _, agentRunSnapshot := range agentRunSnapshots {
		issue, err := agentRunService.issueReadRepo.GetIssueByUuid(ctx, agentRunSnapshot.issueUuid)
		if err != nil {
			return nil, services.Internal(sentinel_errors.AgentRunStorageFailedErrCategory, err)
		}

		project, err := agentRunService.projectReadRepo.GetProjectByUuid(ctx, issue.ProjectUuid)
		if err != nil {
			return nil, services.Internal(sentinel_errors.AgentRunStorageFailedErrCategory, err)
		}

		agentRunSnapshot.agentRunStatus.IssueIdentifier = issue.Identifier
		agentRunSnapshot.agentRunStatus.ProjectName = project.Name
		agentRunStatuses = append(agentRunStatuses, agentRunSnapshot.agentRunStatus)
	}

	// The working run of an issue comes before its queued runs.
	slices.SortStableFunc(agentRunStatuses, func(firstAgentRunStatus AgentRunStatus, secondAgentRunStatus AgentRunStatus) int {
		return cmp.Or(
			cmp.Compare(firstAgentRunStatus.IssueIdentifier, secondAgentRunStatus.IssueIdentifier),
			cmp.Compare(agentRunStateOrder(firstAgentRunStatus.State), agentRunStateOrder(secondAgentRunStatus.State)),
		)
	})

	return agentRunStatuses, nil
}

func (agentRunService *AgentRunService) GetLatestAgentUsages(ctx context.Context) map[agentSessionModel.AgentKindEnum]infra.AgentUsage {
	agentRunService.latestAgentUsageMutex.Lock()
	defer agentRunService.latestAgentUsageMutex.Unlock()

	return maps.Clone(agentRunService.latestAgentUsagesByAgentKind)
}

func (agentRunService *AgentRunService) GetContextHandoffTokens(ctx context.Context) map[agentSessionModel.AgentKindEnum]int {
	agentRunService.contextHandoffTokensMutex.RLock()
	defer agentRunService.contextHandoffTokensMutex.RUnlock()

	return maps.Clone(agentRunService.contextHandoffTokensByAgentKind)
}

func (agentRunService *AgentRunService) SaveContextHandoffTokens(ctx context.Context, input *SaveContextHandoffTokensInput) (int, error) {
	if err := agentRunService.inputValidator.Struct(input); err != nil {
		return 0, services.BadRequest(
			sentinel_errors.InvalidContextHandoffTokensErrCategory,
			sentinel_errors.InvalidContextHandoffTokensErrMessage,
			err,
		)
	}

	contextHandoffTokensSettingName := contextHandoffTokensSettingNamesByAgentKind[input.AgentKind]
	contextHandoffTokensSetting := strconv.Itoa(input.ContextHandoffTokens)

	if err := agentRunService.bridgeSettingsClient.SaveBridgeSettings(map[string]string{contextHandoffTokensSettingName: contextHandoffTokensSetting}); err != nil {
		return 0, services.Internal(sentinel_errors.ContextHandoffTokensStorageFailedErrCategory, err)
	}

	if err := agentRunService.bridgeSettingsClient.SetProcessSetting(contextHandoffTokensSettingName, contextHandoffTokensSetting); err != nil {
		return 0, services.Internal(sentinel_errors.ContextHandoffTokensStorageFailedErrCategory, err)
	}

	agentRunService.contextHandoffTokensMutex.Lock()
	agentRunService.contextHandoffTokensByAgentKind[input.AgentKind] = input.ContextHandoffTokens
	agentRunService.contextHandoffTokensMutex.Unlock()

	agentRunService.appLogger.Info().
		Str("agent_kind", string(input.AgentKind)).
		Int("context_handoff_tokens", input.ContextHandoffTokens).
		Msg("context handoff limit saved")

	return input.ContextHandoffTokens, nil
}

// stopIssueAgentRuns stops the active run of the issue with stopReply, removes its waiting and blocked runs, and returns their count.
func (agentRunService *AgentRunService) stopIssueAgentRuns(issueUuid string, stopReply string) int {
	agentRunService.agentRunQueueMutex.Lock()

	activeAgentRun := agentRunService.activeAgentRunsByIssueUuid[issueUuid]
	if activeAgentRun != nil && activeAgentRun.cancelAgentRun != nil {
		activeAgentRun.stopReply = stopReply
		activeAgentRun.cancelAgentRun()
	}

	removedAgentRuns, issueHasActiveRun := agentRunService.queuedAgentRunsByIssueUuid[issueUuid]

	if issueHasActiveRun {
		agentRunService.queuedAgentRunsByIssueUuid[issueUuid] = nil
	}

	agentRunService.agentRunQueueMutex.Unlock()

	for _, removedAgentRun := range removedAgentRuns {
		agentRunService.deletePendingAgentRunOrLogFailure(removedAgentRun)
	}

	deleteStoreCtx, cancelDeleteStore := context.WithTimeout(context.WithoutCancel(agentRunService.runContext), databaseCallTimeout)
	defer cancelDeleteStore()

	removedBlockedAgentRunCount, err := agentRunService.pendingAgentRunWriteRepo.DeleteBlockedPendingAgentRunsByIssueUuid(deleteStoreCtx, issueUuid)
	if err != nil {
		agentRunService.appLogger.Error().
			Err(err).
			Str("issue_uuid", issueUuid).
			Msg("failed to delete the blocked agent runs of the issue")
	}

	return len(removedAgentRuns) + int(removedBlockedAgentRunCount)
}

// waitUntilIssueRunsEnd returns when the issue has no active run, or an error when ctx ends first.
func (agentRunService *AgentRunService) waitUntilIssueRunsEnd(ctx context.Context, issueUuid string) error {
	stopCheckTicker := time.NewTicker(issueRunsStopCheckInterval)
	defer stopCheckTicker.Stop()

	for {
		agentRunService.agentRunQueueMutex.Lock()
		_, issueHasActiveRun := agentRunService.queuedAgentRunsByIssueUuid[issueUuid]
		agentRunService.agentRunQueueMutex.Unlock()

		if !issueHasActiveRun {
			return nil
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("the runs of the issue did not stop: %w", ctx.Err())
		case <-stopCheckTicker.C:
		}
	}
}

// queueAgentRun starts the run or adds it to the queue of its issue, and returns true when the run waits. The caller holds agentRunQueueMutex.
func (agentRunService *AgentRunService) queueAgentRun(agentRun *queuedAgentRun) bool {
	queuedAgentRuns, issueHasActiveRun := agentRunService.queuedAgentRunsByIssueUuid[agentRun.input.IssueUuid]
	if issueHasActiveRun {
		agentRunService.queuedAgentRunsByIssueUuid[agentRun.input.IssueUuid] = append(queuedAgentRuns, agentRun)

		activeAgentRun := agentRunService.activeAgentRunsByIssueUuid[agentRun.input.IssueUuid]
		if activeAgentRun != nil {
			// A new message for the same agent also retries its waiting run.
			if activeAgentRun.input.AgentKind == agentRun.input.AgentKind {
				activeAgentRun.retriesBeforeReset = true
			}

			select {
			case activeAgentRun.waitInterrupted <- struct{}{}:
			default:
			}
		}

		return true
	}

	agentRunService.queuedAgentRunsByIssueUuid[agentRun.input.IssueUuid] = nil
	agentRunService.runningIssueQueuesWaitGroup.Add(1)

	go agentRunService.runIssueQueueInBackground(agentRun)

	return false
}

// runIssueQueueInBackground runs firstAgentRun and then each run that waits for the same issue, until runContext ends.
func (agentRunService *AgentRunService) runIssueQueueInBackground(firstAgentRun *queuedAgentRun) {
	defer agentRunService.runningIssueQueuesWaitGroup.Done()

	issueUuid := firstAgentRun.input.IssueUuid
	nextAgentRun := firstAgentRun

	for nextAgentRun != nil {
		runWaitsForUsageLimit := agentRunService.runAgent(nextAgentRun)

		if runWaitsForUsageLimit && agentRunService.runContext.Err() == nil {
			continue
		}

		agentRunService.agentRunQueueMutex.Lock()
		queuedAgentRuns := agentRunService.queuedAgentRunsByIssueUuid[issueUuid]
		nextAgentRun = nil

		if len(queuedAgentRuns) == 0 || agentRunService.runContext.Err() != nil {
			delete(agentRunService.queuedAgentRunsByIssueUuid, issueUuid)
		} else {
			nextAgentRun = queuedAgentRuns[0]
			agentRunService.queuedAgentRunsByIssueUuid[issueUuid] = queuedAgentRuns[1:]
		}

		agentRunService.agentRunQueueMutex.Unlock()
	}
}

// runAgent runs one agent and posts its answer or failure to Linear, and returns true when the run must run again after a usage limit reset.
func (agentRunService *AgentRunService) runAgent(agentRun *queuedAgentRun) bool {
	input := agentRun.input

	if agentRunService.runContext.Err() != nil {
		return false
	}

	stoppableAgentRunCtx, cancelAgentRun := context.WithCancel(agentRunService.runContext)
	defer cancelAgentRun()

	agentRunService.agentRunQueueMutex.Lock()
	agentRun.cancelAgentRun = cancelAgentRun
	agentRun.waitInterrupted = make(chan struct{}, 1)
	agentRun.retriesBeforeReset = false
	agentRunService.activeAgentRunsByIssueUuid[input.IssueUuid] = agentRun
	agentRunNotBefore := agentRun.notBefore
	agentRunService.agentRunQueueMutex.Unlock()

	agentRunService.latestAgentUsageMutex.Lock()
	usageStop, agentIsAtUsageStop := agentRunService.usageStopsByAgentKind[input.AgentKind]
	agentRunService.latestAgentUsageMutex.Unlock()

	if agentIsAtUsageStop && time.Now().Before(usageStop.ResetsAt) && !time.Now().Before(agentRunNotBefore) {
		agentRunNotBefore = agentRunService.setAgentRunNotBefore(agentRun, usageStop.ResetsAt.Add(usageLimitResetMargin), usageStop.UsageWindow)

		usageLimitName := "usage limit"
		if usageStop.UsageWindow != "" {
			usageLimitName = string(usageStop.UsageWindow) + " usage limit"
		}

		agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
			Type: infra.ResponseLinearAgentActivityTypeEnum,
			Body: fmt.Sprintf(
				usageStopBeforeStartMessageFormat,
				usageStop.UsedPercent,
				usageLimitName,
				agentRunNotBefore.Local().Format(usageLimitResetTimeLayout),
			),
		})
	}

	if !agentRunNotBefore.IsZero() && !agentRunService.waitForUsageLimitResetTime(stoppableAgentRunCtx, agentRun, agentRunNotBefore) {
		return false
	}

	startStoreCtx, cancelStartStore := context.WithTimeout(agentRunService.runContext, databaseCallTimeout)
	err := agentRunService.pendingAgentRunWriteRepo.SetPendingAgentRunStarted(startStoreCtx, agentRun.pendingAgentRunUuid, time.Now())
	cancelStartStore()
	if err != nil {
		agentRunService.appLogger.Error().
			Err(err).
			Str("agent_session_uuid", input.AgentSessionUuid).
			Msg("failed to mark the stored agent run as started")
	}

	if agentRun.continuesInterruptedRun {
		agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
			Type: infra.ThoughtLinearAgentActivityTypeEnum,
			Body: agentRunContinuedMessage,
		})
	}

	agentRunCtx, cancelAgentRunTimeout := context.WithTimeout(stoppableAgentRunCtx, agentRunService.agentRunTimeout)
	defer cancelAgentRunTimeout()

	var reachedUsageStop *infra.AgentUsage

	agentRunResult, err := agentRunService.executeAgentRun(agentRunCtx, input, true, func(windowUsages []infra.AgentUsage) {
		reportedUsageStop := agentRunService.storeReportedUsage(input.AgentKind, windowUsages)
		if reportedUsageStop != nil {
			reachedUsageStop = reportedUsageStop
			cancelAgentRun()
		}
	})

	// At 100%, the CLI refuses the request for a handoff.
	agentWritesHandoff := err != nil &&
		agentRunService.runContext.Err() == nil &&
		reachedUsageStop != nil &&
		reachedUsageStop.UsedPercent < 100 &&
		!reachedUsageStop.ResetsAt.Equal(agentRun.handoffUsageResetsAt)

	if agentWritesHandoff {
		stoppableHandoffCtx, cancelHandoff := context.WithCancel(agentRunService.runContext)
		defer cancelHandoff()

		agentRunService.agentRunQueueMutex.Lock()
		personStoppedRun := agentRun.stopReply != ""
		agentRun.cancelAgentRun = cancelHandoff
		agentRunService.agentRunQueueMutex.Unlock()

		if !personStoppedRun {
			agentRun.handoffUsageResetsAt = reachedUsageStop.ResetsAt
			agentRunService.writeUsageHandoff(stoppableHandoffCtx, input, reachedUsageStop)
		}
	}

	stopReply := agentRunService.endActiveAgentRun(agentRun)
	if err != nil && agentRunService.runContext.Err() != nil && stopReply == "" {
		agentRunService.appLogger.Info().
			Str("agent_session_uuid", input.AgentSessionUuid).
			Msg("agent run stopped by the shutdown of the bridge")

		agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
			Type: infra.ThoughtLinearAgentActivityTypeEnum,
			Body: agentRunInterruptedMessage,
		})

		return false
	}

	var usageLimitError *infra.AgentUsageLimitError
	if err != nil && stopReply == "" && errors.As(err, &usageLimitError) {
		agentRunService.waitForUsageLimitReset(agentRun, infra.AgentUsage{
			UsageWindow: usageLimitError.UsageWindow,
			UsedPercent: 100,
			ResetsAt:    usageLimitError.ResetsAt,
		}, usageLimitError.LimitMessage)

		return true
	}

	if err != nil && stopReply == "" && reachedUsageStop != nil {
		agentRunService.waitForUsageLimitReset(agentRun, *reachedUsageStop, "")

		return true
	}

	agentRunService.deletePendingAgentRunOrLogFailure(agentRun)

	if err != nil && stopReply != "" {
		agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
			Type: infra.ResponseLinearAgentActivityTypeEnum,
			Body: stopReply,
		})

		return false
	}

	if err != nil {
		agentRunService.appLogger.Error().
			Err(err).
			Str("agent_session_uuid", input.AgentSessionUuid).
			Msg("agent run failed")

		agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
			Type: infra.ErrorLinearAgentActivityTypeEnum,
			Body: "The agent run failed: " + err.Error(),
		})

		return false
	}

	agentRunService.finishAgentRun(input, agentRunResult, reachedUsageStop)

	return false
}

// waitForUsageLimitResetTime waits until the usage limit resets, the run must retry or the other agent takes over the issue, and returns false when the run must not start.
func (agentRunService *AgentRunService) waitForUsageLimitResetTime(stoppableAgentRunCtx context.Context, agentRun *queuedAgentRun, agentRunNotBefore time.Time) bool {
	input := agentRun.input
	runStartMessage := usageLimitResetMessage

	for stoppableAgentRunCtx.Err() == nil {
		otherMainAgentSession := agentRunService.findOtherMainAgentSession(input)

		if otherMainAgentSession != nil {
			agentRunService.agentRunQueueMutex.Lock()
			otherAgentRunIsQueued := slices.ContainsFunc(agentRunService.queuedAgentRunsByIssueUuid[input.IssueUuid], func(waitingAgentRun *queuedAgentRun) bool {
				return waitingAgentRun.input.AgentSessionUuid == otherMainAgentSession.Uuid
			})
			agentRunService.agentRunQueueMutex.Unlock()

			if otherAgentRunIsQueued {
				break
			}
		}

		agentRunService.agentRunQueueMutex.Lock()
		retriesBeforeReset := agentRun.retriesBeforeReset
		agentRunService.agentRunQueueMutex.Unlock()

		if retriesBeforeReset && otherMainAgentSession == nil {
			runStartMessage = usageLimitRetryMessage
			break
		}

		usageLimitResetWait := min(time.Until(agentRunNotBefore), usageLimitResetCheckInterval)
		if usageLimitResetWait <= 0 {
			break
		}

		usageLimitResetCheckTimer := time.NewTimer(usageLimitResetWait)

		select {
		case <-usageLimitResetCheckTimer.C:
		case <-agentRun.waitInterrupted:
		case <-stoppableAgentRunCtx.Done():
		}

		usageLimitResetCheckTimer.Stop()
	}

	if stoppableAgentRunCtx.Err() != nil {
		stopReply := agentRunService.endActiveAgentRun(agentRun)

		if stopReply != "" {
			agentRunService.deletePendingAgentRunOrLogFailure(agentRun)
			agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
				Type: infra.ResponseLinearAgentActivityTypeEnum,
				Body: stopReply,
			})
		}

		return false
	}

	otherMainAgentSession := agentRunService.findOtherMainAgentSession(input)

	if otherMainAgentSession != nil {
		agentRunService.endActiveAgentRun(agentRun)

		endedAgentRuns := []*queuedAgentRun{agentRun}
		keptAgentRuns := []*queuedAgentRun{}

		agentRunService.agentRunQueueMutex.Lock()

		for _, waitingAgentRun := range agentRunService.queuedAgentRunsByIssueUuid[input.IssueUuid] {
			if waitingAgentRun.input.AgentKind == input.AgentKind {
				endedAgentRuns = append(endedAgentRuns, waitingAgentRun)
			} else {
				keptAgentRuns = append(keptAgentRuns, waitingAgentRun)
			}
		}

		agentRunService.queuedAgentRunsByIssueUuid[input.IssueUuid] = keptAgentRuns
		agentRunService.agentRunQueueMutex.Unlock()

		if err := agentRunService.passUnfinishedWork(endedAgentRuns, otherMainAgentSession); err != nil {
			agentRunService.appLogger.Error().
				Err(err).
				Str("agent_session_uuid", input.AgentSessionUuid).
				Msg("failed to pass the unfinished work to the other agent")
		}

		answeredLinearAgentSessionUuids := map[string]struct{}{}

		for _, endedAgentRun := range endedAgentRuns {
			agentRunService.deletePendingAgentRunOrLogFailure(endedAgentRun)

			linearAgentSessionUuid := endedAgentRun.input.LinearAgentSessionUuid
			if _, sessionIsAnswered := answeredLinearAgentSessionUuids[linearAgentSessionUuid]; sessionIsAnswered {
				continue
			}

			answeredLinearAgentSessionUuids[linearAgentSessionUuid] = struct{}{}

			agentRunService.postAgentActivityOrLogFailure(input.AgentKind, linearAgentSessionUuid, &infra.LinearAgentActivityContent{
				Type: infra.ResponseLinearAgentActivityTypeEnum,
				Body: issueDelegatedMessage,
			})
		}

		agentRunService.appLogger.Info().
			Str("agent_session_uuid", input.AgentSessionUuid).
			Str("main_agent_session_uuid", otherMainAgentSession.Uuid).
			Int("ended_runs", len(endedAgentRuns)).
			Msg("the other agent took over the issue from the waiting agent")

		return false
	}

	if runStartMessage == usageLimitRetryMessage {
		agentRunService.setAgentRunNotBefore(agentRun, time.Now(), agentRun.usageLimitWindow)

		// The next usage report decides again whether the agent must stop.
		agentRunService.latestAgentUsageMutex.Lock()
		delete(agentRunService.usageStopsByAgentKind, input.AgentKind)
		agentRunService.latestAgentUsageMutex.Unlock()

		agentRunService.appLogger.Info().
			Str("agent_session_uuid", input.AgentSessionUuid).
			Msg("agent run tries again before the reset of its usage limit")
	}

	agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
		Type: infra.ThoughtLinearAgentActivityTypeEnum,
		Body: runStartMessage,
	})

	return true
}

// finishAgentRun posts the final message of the agent, and starts the handoff that the usage or the context needs. reachedUsageStop is nil when the agent can still work.
func (agentRunService *AgentRunService) finishAgentRun(input *StartAgentRunInput, agentRunResult *infra.AgentRunResult, reachedUsageStop *infra.AgentUsage) {
	agentRunService.appLogger.Info().
		Str("agent_session_uuid", input.AgentSessionUuid).
		Str("cli_session_id", agentRunResult.CliSessionId).
		Int("context_tokens", agentRunResult.ContextTokens).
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

	agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, finalActivityContent)

	// The last usage is only for the handoff of the work, so a full context waits for the next run.
	if reachedUsageStop != nil {
		if reachedUsageStop.UsedPercent < 100 {
			agentRunService.writeUsageHandoff(agentRunService.runContext, input, reachedUsageStop)
		}

		return
	}

	agentRunService.contextHandoffTokensMutex.RLock()
	contextHandoffTokens := agentRunService.contextHandoffTokensByAgentKind[input.AgentKind]
	agentRunService.contextHandoffTokensMutex.RUnlock()

	if agentRunResult.ContextTokens >= contextHandoffTokens {
		agentRunService.handOffToFreshCliSession(input, agentRunResult)
	}
}

// storeReportedUsage keeps the last usage of the agent, and returns the window at which the agent must stop, or nil when it can work.
func (agentRunService *AgentRunService) storeReportedUsage(agentKind agentSessionModel.AgentKindEnum, windowUsages []infra.AgentUsage) *infra.AgentUsage {
	if len(windowUsages) == 0 {
		return nil
	}

	var usageStop *infra.AgentUsage

	for _, windowUsage := range windowUsages {
		usageStopPercent, windowHasStop := usageStopPercentsByWindow[windowUsage.UsageWindow]
		if !windowHasStop || windowUsage.UsedPercent < usageStopPercent {
			continue
		}

		// The agent can work again only after the last reset.
		if usageStop == nil || windowUsage.ResetsAt.After(usageStop.ResetsAt) {
			usageStop = &windowUsage
		}
	}

	agentRunService.latestAgentUsageMutex.Lock()
	defer agentRunService.latestAgentUsageMutex.Unlock()

	if usageStop != nil {
		agentRunService.latestAgentUsagesByAgentKind[agentKind] = *usageStop
		agentRunService.usageStopsByAgentKind[agentKind] = *usageStop

		return usageStop
	}

	delete(agentRunService.usageStopsByAgentKind, agentKind)

	fullestUsage := infra.FindFullestAgentUsage(windowUsages)
	if fullestUsage != nil {
		agentRunService.latestAgentUsagesByAgentKind[agentKind] = *fullestUsage
	}

	return nil
}

// setAgentRunNotBefore stores the time before which the run must not start, and returns it.
func (agentRunService *AgentRunService) setAgentRunNotBefore(agentRun *queuedAgentRun, notBefore time.Time, usageLimitWindow infra.AgentUsageWindowEnum) time.Time {
	// Round(0) drops the monotonic clock reading, so each comparison uses the clock time.
	notBefore = notBefore.Round(0)

	agentRunService.agentRunQueueMutex.Lock()
	agentRun.notBefore = notBefore
	agentRun.usageLimitWindow = usageLimitWindow
	agentRunService.agentRunQueueMutex.Unlock()

	storeCtx, cancelStore := context.WithTimeout(context.WithoutCancel(agentRunService.runContext), databaseCallTimeout)
	defer cancelStore()

	if err := agentRunService.pendingAgentRunWriteRepo.SetPendingAgentRunNotBefore(storeCtx, agentRun.pendingAgentRunUuid, notBefore); err != nil {
		agentRunService.appLogger.Error().
			Err(err).
			Str("agent_session_uuid", agentRun.input.AgentSessionUuid).
			Msg("failed to store the start time of the waiting agent run")
	}

	return notBefore
}

// endActiveAgentRun removes the run from the active runs, and returns its stop reply, or "" when nothing stopped it.
func (agentRunService *AgentRunService) endActiveAgentRun(agentRun *queuedAgentRun) string {
	agentRunService.agentRunQueueMutex.Lock()
	defer agentRunService.agentRunQueueMutex.Unlock()

	delete(agentRunService.activeAgentRunsByIssueUuid, agentRun.input.IssueUuid)

	return agentRun.stopReply
}

func (agentRunService *AgentRunService) deletePendingAgentRunOrLogFailure(agentRun *queuedAgentRun) {
	deleteStoreCtx, cancelDeleteStore := context.WithTimeout(context.WithoutCancel(agentRunService.runContext), databaseCallTimeout)
	defer cancelDeleteStore()

	if err := agentRunService.pendingAgentRunWriteRepo.DeletePendingAgentRun(deleteStoreCtx, agentRun.pendingAgentRunUuid); err != nil {
		agentRunService.appLogger.Error().
			Err(err).
			Str("agent_session_uuid", agentRun.input.AgentSessionUuid).
			Msg("failed to delete the stored agent run")
	}
}

// waitForUsageLimitReset stores the reset time on the run, and tells the person when the agent continues.
func (agentRunService *AgentRunService) waitForUsageLimitReset(agentRun *queuedAgentRun, reachedUsage infra.AgentUsage, limitMessage string) {
	if reachedUsage.ResetsAt.Before(time.Now()) {
		reachedUsage.ResetsAt = time.Now().Add(usageLimitWaitWithoutResetTime)
	}

	continuesAt := agentRunService.setAgentRunNotBefore(agentRun, reachedUsage.ResetsAt.Add(usageLimitResetMargin), reachedUsage.UsageWindow)

	agentRunService.latestAgentUsageMutex.Lock()
	agentRunService.latestAgentUsagesByAgentKind[agentRun.input.AgentKind] = reachedUsage
	agentRunService.usageStopsByAgentKind[agentRun.input.AgentKind] = reachedUsage
	agentRunService.latestAgentUsageMutex.Unlock()

	agentRun.continuesInterruptedRun = false

	readCtx, cancelRead := context.WithTimeout(context.WithoutCancel(agentRunService.runContext), databaseCallTimeout)
	defer cancelRead()

	agentSession, err := agentRunService.agentSessionReadRepo.GetAgentSessionByUuid(readCtx, agentRun.input.AgentSessionUuid)
	if err == nil && agentSession != nil && agentSession.CliSessionId != nil {
		continueInput := *agentRun.input
		continueInput.Prompt = usageLimitContinuePrompt
		continueInput.ResumeCliSession = true
		agentRun.input = &continueInput
	}

	agentRunService.appLogger.Warn().
		Str("agent_session_uuid", agentRun.input.AgentSessionUuid).
		Str("agent_kind", string(agentRun.input.AgentKind)).
		Str("usage_window", string(reachedUsage.UsageWindow)).
		Float64("used_percent", reachedUsage.UsedPercent).
		Time("continues_at", continuesAt).
		Str("limit_message", limitMessage).
		Msg("agent reached its usage limit")

	continuesAtText := continuesAt.Local().Format(usageLimitResetTimeLayout)
	usageStopMessage := fmt.Sprintf(usageLimitReachedMessageFormat, continuesAtText)

	if reachedUsage.UsedPercent < 100 {
		usageStopMessage = fmt.Sprintf(
			usageStopMessageFormat,
			reachedUsage.UsedPercent,
			reachedUsage.UsageWindow,
			continuesAtText,
		)
	}

	agentRunService.postAgentActivityOrLogFailure(agentRun.input.AgentKind, agentRun.input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
		Type: infra.ResponseLinearAgentActivityTypeEnum,
		Body: usageStopMessage,
	})
}

// passUnfinishedWork adds the messages of the ended runs and the handoff of their agent to the stored run of the session that took over the issue, and does nothing when it has no run.
func (agentRunService *AgentRunService) passUnfinishedWork(endedAgentRuns []*queuedAgentRun, newAgentSession *agentSessionModel.AgentSession) error {
	databaseCtx, cancelDatabaseCalls := context.WithTimeout(context.WithoutCancel(agentRunService.runContext), databaseCallTimeout)
	defer cancelDatabaseCalls()

	pendingAgentRuns, err := agentRunService.pendingAgentRunReadRepo.ListPendingAgentRuns(databaseCtx)
	if err != nil {
		return fmt.Errorf("read the stored agent runs: %w", err)
	}

	unfinishedMessages := []string{}

	var newPendingAgentRun *pendingAgentRunModel.PendingAgentRun

	for _, pendingAgentRun := range pendingAgentRuns {
		runIsEnded := slices.ContainsFunc(endedAgentRuns, func(endedAgentRun *queuedAgentRun) bool {
			return endedAgentRun.pendingAgentRunUuid == pendingAgentRun.Uuid
		})

		// The stored prompt is the message of the person, also when the run continued with another prompt.
		if runIsEnded {
			unfinishedMessages = append(unfinishedMessages, pendingAgentRun.Prompt)
		}

		if newPendingAgentRun == nil && pendingAgentRun.AgentSessionUuid == newAgentSession.Uuid {
			newPendingAgentRun = &pendingAgentRun
		}
	}

	if newPendingAgentRun == nil || len(unfinishedMessages) == 0 {
		return nil
	}

	unfinishedWorkPrompt := fmt.Sprintf(
		unfinishedMessagesPromptFormat,
		endedAgentRuns[0].input.AgentKind,
		strings.Join(unfinishedMessages, "\n\n"),
	)

	issue, err := agentRunService.issueReadRepo.GetIssueByUuid(databaseCtx, newAgentSession.IssueUuid)
	if err != nil {
		return fmt.Errorf("read the issue: %w", err)
	}

	// A handoff from before the new session is in its prompt already.
	passesHandoff := issue.HandoffDocument != nil &&
		issue.HandoffAgentKind != nil &&
		*issue.HandoffAgentKind == endedAgentRuns[0].input.AgentKind &&
		!strings.Contains(newPendingAgentRun.Prompt, *issue.HandoffDocument)

	if passesHandoff {
		unfinishedWorkPrompt += fmt.Sprintf(unfinishedWorkHandoffPromptFormat, *issue.HandoffDocument)
	}

	err = agentRunService.pendingAgentRunWriteRepo.SetPendingAgentRunPrompt(databaseCtx, newPendingAgentRun.Uuid, newPendingAgentRun.Prompt+unfinishedWorkPrompt)
	if err != nil {
		return fmt.Errorf("store the unfinished work: %w", err)
	}

	agentRunService.agentRunQueueMutex.Lock()

	for _, waitingAgentRun := range agentRunService.queuedAgentRunsByIssueUuid[newAgentSession.IssueUuid] {
		if waitingAgentRun.pendingAgentRunUuid == newPendingAgentRun.Uuid {
			inputWithUnfinishedWork := *waitingAgentRun.input
			inputWithUnfinishedWork.Prompt += unfinishedWorkPrompt
			waitingAgentRun.input = &inputWithUnfinishedWork
		}
	}

	agentRunService.agentRunQueueMutex.Unlock()

	// The handoff is used once.
	if passesHandoff {
		if err := agentRunService.issueWriteRepo.ClearIssueHandoff(databaseCtx, issue.Uuid); err != nil {
			return fmt.Errorf("clear the used handoff: %w", err)
		}
	}

	return nil
}

// findOtherMainAgentSession returns the main session of the issue when it is a session of the other agent, and else nil.
func (agentRunService *AgentRunService) findOtherMainAgentSession(input *StartAgentRunInput) *agentSessionModel.AgentSession {
	readCtx, cancelRead := context.WithTimeout(agentRunService.runContext, databaseCallTimeout)
	defer cancelRead()

	issue, err := agentRunService.issueReadRepo.GetIssueByUuid(readCtx, input.IssueUuid)
	if err != nil || issue == nil || issue.MainAgentSessionUuid == nil {
		return nil
	}

	mainAgentSession, err := agentRunService.agentSessionReadRepo.GetAgentSessionByUuid(readCtx, *issue.MainAgentSessionUuid)
	if err != nil || mainAgentSession == nil || mainAgentSession.AgentKind == input.AgentKind {
		return nil
	}

	return mainAgentSession
}

// writeUsageHandoff asks the agent for a handoff, and stores it on the issue for the other agent.
func (agentRunService *AgentRunService) writeUsageHandoff(ctx context.Context, input *StartAgentRunInput, agentUsage *infra.AgentUsage) {
	agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
		Type: infra.ThoughtLinearAgentActivityTypeEnum,
		Body: fmt.Sprintf(usageHandoffStartedMessageFormat, agentUsage.UsedPercent),
	})

	handoffCtx, cancelHandoff := context.WithTimeout(ctx, agentRunService.agentRunTimeout)
	defer cancelHandoff()

	handoffInput := *input
	handoffInput.Prompt = usageHandoffPrompt
	handoffInput.ResumeCliSession = true

	handoffResult, err := agentRunService.executeAgentRun(handoffCtx, &handoffInput, false, nil)
	if err == nil {
		err = agentRunService.issueWriteRepo.SetIssueHandoff(
			handoffCtx,
			input.IssueUuid,
			input.AgentKind,
			handoffResult.FinalMessage,
		)
	}

	if err != nil {
		agentRunService.appLogger.Error().
			Err(err).
			Str("agent_session_uuid", input.AgentSessionUuid).
			Msg("usage handoff failed")

		agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
			Type: infra.ResponseLinearAgentActivityTypeEnum,
			Body: usageHandoffFailedMessage,
		})

		return
	}

	agentRunService.appLogger.Info().
		Str("agent_session_uuid", input.AgentSessionUuid).
		Float64("used_percent", agentUsage.UsedPercent).
		Msg("usage handoff written")

	agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
		Type: infra.ResponseLinearAgentActivityTypeEnum,
		Body: fmt.Sprintf(usageHandoffFinishedMessageFormat, handoffResult.FinalMessage),
	})
}

// handOffToFreshCliSession asks the full CLI session for a handoff, and starts a fresh CLI session with it.
func (agentRunService *AgentRunService) handOffToFreshCliSession(input *StartAgentRunInput, fullAgentRunResult *infra.AgentRunResult) {
	agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
		Type: infra.ThoughtLinearAgentActivityTypeEnum,
		Body: fmt.Sprintf(contextHandoffStartedMessageFormat, fullAgentRunResult.ContextTokens),
	})

	handoffCtx, cancelHandoff := context.WithTimeout(agentRunService.runContext, agentRunService.agentRunTimeout)
	defer cancelHandoff()

	handoffInput := *input
	handoffInput.Prompt = contextHandoffPrompt
	handoffInput.ResumeCliSession = true

	handoffResult, err := agentRunService.executeAgentRun(handoffCtx, &handoffInput, false, nil)
	if err != nil {
		agentRunService.failContextHandoff(input, fullAgentRunResult.CliSessionId, fmt.Errorf("write the handoff: %w", err))
		return
	}

	freshCliSessionInput := *input
	freshCliSessionInput.Prompt = fmt.Sprintf(freshCliSessionPromptFormat, handoffResult.FinalMessage)
	freshCliSessionInput.ResumeCliSession = false

	freshCliSessionResult, err := agentRunService.executeAgentRun(handoffCtx, &freshCliSessionInput, false, nil)
	if err != nil {
		agentRunService.failContextHandoff(input, fullAgentRunResult.CliSessionId, fmt.Errorf("start the fresh session: %w", err))
		return
	}

	if err := agentRunService.agentSessionWriteRepo.ReplaceCliSessionId(handoffCtx, fullAgentRunResult.CliSessionId, freshCliSessionResult.CliSessionId); err != nil {
		agentRunService.failContextHandoff(input, fullAgentRunResult.CliSessionId, fmt.Errorf("store the fresh session: %w", err))
		return
	}

	agentRunService.appLogger.Info().
		Str("agent_session_uuid", input.AgentSessionUuid).
		Str("full_cli_session_id", fullAgentRunResult.CliSessionId).
		Str("fresh_cli_session_id", freshCliSessionResult.CliSessionId).
		Int("context_tokens", fullAgentRunResult.ContextTokens).
		Msg("context handed off to a fresh CLI session")

	agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
		Type: infra.ResponseLinearAgentActivityTypeEnum,
		Body: contextHandoffFinishedMessage,
	})
}

// failContextHandoff puts the full CLI session back on the agent session.
func (agentRunService *AgentRunService) failContextHandoff(input *StartAgentRunInput, fullCliSessionId string, handoffErr error) {
	agentRunService.appLogger.Error().
		Err(handoffErr).
		Str("agent_session_uuid", input.AgentSessionUuid).
		Msg("context handoff failed")

	storeCtx, cancelStore := context.WithTimeout(context.WithoutCancel(agentRunService.runContext), databaseCallTimeout)
	defer cancelStore()

	if err := agentRunService.agentSessionWriteRepo.SetCliSessionId(storeCtx, input.AgentSessionUuid, fullCliSessionId); err != nil {
		agentRunService.appLogger.Error().
			Err(err).
			Str("agent_session_uuid", input.AgentSessionUuid).
			Msg("failed to restore the CLI session after a failed handoff")
	}

	agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, &infra.LinearAgentActivityContent{
		Type: infra.ResponseLinearAgentActivityTypeEnum,
		Body: contextHandoffFailedMessage,
	})
}

// executeAgentRun prepares the worktree of the issue and runs the agent in it. usageReported may be nil.
func (agentRunService *AgentRunService) executeAgentRun(agentRunCtx context.Context, input *StartAgentRunInput, agentStepsArePosted bool, usageReported func(windowUsages []infra.AgentUsage)) (*infra.AgentRunResult, error) {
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

	if !agentRunService.gitClient.PathExists(worktreePath) {
		if _, err := agentRunService.gitClient.RunGitCommand(
			agentRunCtx,
			project.LocalRepositoryPath,
			"fetch",
			"origin",
		); err != nil {
			return nil, err
		}

		if _, err := agentRunService.gitClient.RunGitCommand(
			agentRunCtx,
			project.LocalRepositoryPath,
			"remote",
			"set-head",
			"origin",
			"--auto",
		); err != nil {
			return nil, err
		}

		if _, err := agentRunService.gitClient.RunGitCommand(
			agentRunCtx,
			project.LocalRepositoryPath,
			"worktree",
			"prune",
		); err != nil {
			return nil, err
		}

		_, branchLookupErr := agentRunService.gitClient.RunGitCommand(
			agentRunCtx,
			project.LocalRepositoryPath,
			"rev-parse", "--verify", "--quiet", "refs/heads/"+branchName,
		)

		_, pushedBranchLookupErr := agentRunService.gitClient.RunGitCommand(
			agentRunCtx,
			project.LocalRepositoryPath,
			"rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+branchName,
		)

		// The new branch starts from the pushed branch of the issue, when another computer pushed one, and else from the default branch.
		worktreeStartPoint := "origin/HEAD"

		if pushedBranchLookupErr == nil {
			worktreeStartPoint = "origin/" + branchName
		}

		worktreeAddArgs := []string{"worktree", "add", "--no-track", "-b", branchName, worktreePath, worktreeStartPoint}

		if branchLookupErr == nil {
			branchWorktreePath, err := agentRunService.gitClient.FindBranchWorktreePath(agentRunCtx, project.LocalRepositoryPath, branchName)
			if err != nil {
				return nil, err
			}

			if branchWorktreePath != "" {
				return nil, fmt.Errorf(branchInOtherWorktreeMessageFormat, branchName, branchWorktreePath)
			}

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

	if err := agentRunService.issueWriteRepo.SetIssueWorktree(
		agentRunCtx,
		issue.Uuid,
		worktreePath,
		branchName,
	); err != nil {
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

	githubLogin, err := newAgentGithubLogin(
		agentRunCtx,
		agentRunService.agentGithubLoginClient,
		githubAppClient,
		project.GithubRepository,
	)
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
		agentRunService.agentGithubLoginClient.RemoveAgentGithubLoginFolder(githubLogin.loginFolder)
	}()

	waitingAgentSteps := make(chan *infra.AgentStep, maxWaitingAgentSteps)
	agentStepsPosted := make(chan struct{})

	go func() {
		defer close(agentStepsPosted)

		agentRunService.postAgentSteps(input, waitingAgentSteps)
	}()

	// The steps are posted before the final message.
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

	return agentRunService.agentCliClient.RunAgent(agentRunCtx, &infra.AgentRunRequest{
		AgentKind:          input.AgentKind,
		ResumeCliSessionId: resumeCliSessionId,
		WorkingDirectory:   worktreePath,
		Prompt:             input.Prompt,
		BridgeInstructions: fmt.Sprintf(
			bridgeInstructionsFormat,
			issue.Identifier,
			branchName,
			githubLogin.botIdentity.Login,
		),
		AgentEnvironment: githubLogin.agentEnvironment(),
		UsageReported:    usageReported,
		AgentStepTaken: func(agentStep *infra.AgentStep) {
			if !agentStepsArePosted {
				return
			}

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

		agentRunService.postAgentActivityOrLogFailure(input.AgentKind, input.LinearAgentSessionUuid, stepActivityContent)
	}
}

// postAgentActivityOrLogFailure posts with its own timeout.
func (agentRunService *AgentRunService) postAgentActivityOrLogFailure(agentKind agentSessionModel.AgentKindEnum, linearAgentSessionUuid string, activityContent *infra.LinearAgentActivityContent) {
	replyCtx, cancelReply := context.WithTimeout(context.WithoutCancel(agentRunService.runContext), linearReplyTimeout)
	defer cancelReply()

	err := agentRunService.linearClientRegistry.CreateAgentActivity(
		replyCtx,
		agentKind,
		linearAgentSessionUuid,
		activityContent,
	)
	if err != nil {
		agentRunService.appLogger.Error().
			Err(err).
			Str("linear_agent_session_uuid", linearAgentSessionUuid).
			Msg("failed to post the agent activity to Linear")
	}
}

func agentRunStateOrder(agentRunState AgentRunStateEnum) int {
	if agentRunState == QueuedAgentRunStateEnum {
		return 1
	}

	return 0
}

// parseContextHandoffTokens reads a token count such as "250000" or "250,000", and checks that it is in the allowed range.
func parseContextHandoffTokens(contextHandoffTokensText string) (int, error) {
	digitSeparatorRemover := strings.NewReplacer(",", "", "_", "", " ", "")
	digitsText := digitSeparatorRemover.Replace(strings.TrimSpace(contextHandoffTokensText))

	contextHandoffTokens, err := strconv.Atoi(digitsText)
	if err != nil {
		return 0, fmt.Errorf("token count %q is not a number", contextHandoffTokensText)
	}

	if contextHandoffTokens < MinContextHandoffTokens || contextHandoffTokens > MaxContextHandoffTokens {
		return 0, fmt.Errorf("token count %d is outside the allowed range", contextHandoffTokens)
	}

	return contextHandoffTokens, nil
}
