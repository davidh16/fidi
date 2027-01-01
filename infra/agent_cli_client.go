package infra

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	agentSessionModel "github.com/davidh16/fidi/models/agent_session"

	"github.com/google/uuid"
)

const agentOutputLineMaxBytes = 64 << 20

// The agent gets this long to stop after SIGTERM, before it is killed.
const agentStopGracePeriod = 10 * time.Second

const agentErrorOutputTailBytes = 2000

const agentStepParameterMaxRunes = 200

// Claude sets this status on a usage window at its limit.
const claudeRejectedStatus = "rejected"

const claudeFiveHourWindowName = "five_hour"

// Claude has a weekly window for all models, and others for one model, such as "seven_day_opus".
const claudeWeeklyWindowNamePrefix = "seven_day"

const codexFiveHourWindowMinutes = 5 * 60

const codexWeeklyWindowMinutes = 7 * 24 * 60

// Codex reports the usage of the subscription under this limit ID.
const codexUsageLimitId = "codex"

// The error text of Codex at its limit, such as "You've hit your usage limit. ... try again at 11:57 PM.", in lowercase.
const codexUsageLimitText = "hit your usage limit"

// Codex marks a message between its actions with this phase, and its final message with "final_answer".
const codexCommentaryPhase = "commentary"

// Codex runs each command as "<shell> -lc '<command>'".
var codexShellWrapperPattern = regexp.MustCompile(`(?s)^\S+ -l?c '(.*)'$`)

// The agent does not see the settings with these prefixes.
var agentHiddenEnvironmentPrefixes = []string{
	"LINEAR_",
	"GITHUB_",
	"CLOUDFLARE_",
	"GH_",
	"GIT_CONFIG",
	"GIT_AUTHOR_",
	"GIT_COMMITTER_",
	"DATABASE_PATH",
	"WORKTREES_PATH",
	"AGENT_RUN_TIMEOUT",
	"CONTEXT_HANDOFF_",
}

type AgentCliClientInterface interface {
	RunAgent(ctx context.Context, agentRunRequest *AgentRunRequest) (*AgentRunResult, error)
}

type AgentRunRequest struct {
	AgentKind agentSessionModel.AgentKindEnum
	// ResumeCliSessionId continues that CLI session, and empty starts a new session.
	ResumeCliSessionId string
	WorkingDirectory   string
	Prompt             string
	BridgeInstructions string
	// AgentEnvironment is added to the environment of the agent, after the hidden entries are removed.
	AgentEnvironment []string
	// CliSessionStarted receives the session ID of the CLI as soon as the bridge knows it.
	CliSessionStarted func(cliSessionId string)
	// AgentStepTaken receives each step while the agent works, must return fast, and may be nil.
	AgentStepTaken func(agentStep *AgentStep)
	// UsageReported receives the usage of each window when the CLI reports it during the run, and may be nil.
	UsageReported func(windowUsages []AgentUsage)
}

// AgentStep is an action of the agent, such as a command, or a message of the agent between its actions.
type AgentStep struct {
	// Action is a verb such as "Ran", and empty for a message.
	Action    string
	Parameter string
	Message   string
}

type AgentRunResult struct {
	CliSessionId string
	FinalMessage string
	// ContextTokens is the context size of the CLI session at the end of the run, and zero when unknown.
	ContextTokens int
}

// AgentUsageWindowEnum is the period of a usage limit, and empty when the CLI reported no known period.
type AgentUsageWindowEnum string

const (
	FiveHourAgentUsageWindowEnum AgentUsageWindowEnum = "5-hour"
	WeeklyAgentUsageWindowEnum   AgentUsageWindowEnum = "weekly"
)

// AgentUsage is the usage of the subscription of the agent in one window.
type AgentUsage struct {
	UsageWindow AgentUsageWindowEnum
	UsedPercent float64
	ResetsAt    time.Time
}

// AgentUsageLimitError means that the agent stopped at the usage limit of its subscription.
type AgentUsageLimitError struct {
	AgentKind   agentSessionModel.AgentKindEnum
	UsageWindow AgentUsageWindowEnum
	// ResetsAt is zero when the CLI did not report it.
	ResetsAt     time.Time
	LimitMessage string
}

func (usageLimitError *AgentUsageLimitError) Error() string {
	return fmt.Sprintf("the %s CLI reached its usage limit: %s", usageLimitError.AgentKind, usageLimitError.LimitMessage)
}

// agentOutputSummary is what the bridge reads from the output lines of one run.
type agentOutputSummary struct {
	cliSessionId            string
	finalMessage            string
	resultIsError           bool
	turnFailureMessage      string
	lastErrorMessage        string
	contextTokens           int
	windowUsages            []AgentUsage
	claudeUsageLimitReached bool
	outputReadErr           error
}

// agentOutputLine holds the fields that the bridge reads from the JSON lines of both CLIs.
type agentOutputLine struct {
	Type string `json:"type"`
	// ParentToolUseId is set on the lines of a Claude subagent, which has its own context.
	ParentToolUseId *string              `json:"parent_tool_use_id"`
	RateLimitInfo   *claudeRateLimitInfo `json:"rate_limit_info"`
	IsError         bool                 `json:"is_error"`
	Result          string               `json:"result"`
	ThreadId        string               `json:"thread_id"`
	// Message is a string in a Codex "error" line, and an object in a Claude "assistant" line.
	Message json.RawMessage `json:"message"`
	Item    *struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Phase   string `json:"phase"`
		Command string `json:"command"`
		Changes []struct {
			Path string `json:"path"`
		} `json:"changes"`
	} `json:"item"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type claudeAssistantMessage struct {
	Usage   *claudeMessageUsage `json:"usage"`
	Content []struct {
		Type  string `json:"type"`
		Text  string `json:"text"`
		Name  string `json:"name"`
		Input struct {
			Command  string `json:"command"`
			FilePath string `json:"file_path"`
			Pattern  string `json:"pattern"`
		} `json:"input"`
	} `json:"content"`
}

// claudeRateLimitInfo is the "rate_limit_info" of a Claude "rate_limit_event" line.
type claudeRateLimitInfo struct {
	Status         string                       `json:"status"`
	ResetsAt       int64                        `json:"resetsAt"`
	UnifiedWindows map[string]claudeUsageWindow `json:"unifiedWindows"`
}

type claudeUsageWindow struct {
	// Utilization is between 0 and 1.
	Utilization float64 `json:"utilization"`
	ResetsAt    int64   `json:"resetsAt"`
	Status      string  `json:"status"`
}

type claudeMessageUsage struct {
	InputTokens              int `json:"input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	OutputTokens             int `json:"output_tokens"`
}

// codexTokenCountLine is a "token_count" line of the Codex session log.
type codexTokenCountLine struct {
	Payload struct {
		Type string `json:"type"`
		Info *struct {
			LastTokenUsage struct {
				// InputTokens includes the cached input tokens.
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			} `json:"last_token_usage"`
		} `json:"info"`
		RateLimits *struct {
			LimitId   string            `json:"limit_id"`
			Primary   *codexUsageWindow `json:"primary"`
			Secondary *codexUsageWindow `json:"secondary"`
		} `json:"rate_limits"`
	} `json:"payload"`
}

type codexUsageWindow struct {
	UsedPercent   float64 `json:"used_percent"`
	WindowMinutes int     `json:"window_minutes"`
	ResetsAt      int64   `json:"resets_at"`
}

type AgentCliClient struct {
	claudeExecutable string
	codexExecutable  string
}

func NewAgentCliClient(claudeExecutable string, codexExecutable string) *AgentCliClient {
	return &AgentCliClient{
		claudeExecutable: claudeExecutable,
		codexExecutable:  codexExecutable,
	}
}

// RunAgent runs one agent turn, in a new or a resumed CLI session, with no person present, and waits until it ends.
func (agentCliClient *AgentCliClient) RunAgent(ctx context.Context, agentRunRequest *AgentRunRequest) (*AgentRunResult, error) {
	agentCommand, cliSessionId, err := agentCliClient.newAgentCommand(ctx, agentRunRequest)
	if err != nil {
		return nil, err
	}

	sessionLog := &codexSessionLog{}

	// The usage that the log of a continued session already holds can be older than the last reset.
	if agentRunRequest.AgentKind == agentSessionModel.CodexAgentKindEnum && agentRunRequest.ResumeCliSessionId != "" {
		sessionLog.readNewLines(agentRunRequest.ResumeCliSessionId)
	}

	var agentStderr bytes.Buffer
	agentCommand.Stderr = &agentStderr

	agentStdout, err := agentCommand.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("connect to the agent output: %w", err)
	}

	if err := agentCommand.Start(); err != nil {
		return nil, fmt.Errorf("start the %s CLI: %w", agentRunRequest.AgentKind, err)
	}

	if agentRunRequest.AgentKind == agentSessionModel.ClaudeAgentKindEnum {
		agentRunRequest.CliSessionStarted(cliSessionId)
	}

	agentOutput := readAgentOutput(agentStdout, agentRunRequest, cliSessionId, sessionLog)
	agentWaitErr := agentCommand.Wait()

	if ctx.Err() != nil {
		return nil, fmt.Errorf("the agent run stopped: %w", ctx.Err())
	}

	contextTokens := agentOutput.contextTokens
	agentUsage := FindFullestAgentUsage(agentOutput.windowUsages)

	if agentRunRequest.AgentKind == agentSessionModel.CodexAgentKindEnum {
		if sessionLog.readNewLines(agentOutput.cliSessionId) && agentRunRequest.UsageReported != nil {
			agentRunRequest.UsageReported(sessionLog.windowUsages)
		}

		contextTokens = sessionLog.contextTokens
		agentUsage = FindFullestAgentUsage(sessionLog.windowUsages)
	}

	agentErrorOutput := agentStderr.String()
	if len(agentErrorOutput) > agentErrorOutputTailBytes {
		agentErrorOutput = agentErrorOutput[len(agentErrorOutput)-agentErrorOutputTailBytes:]
	}

	agentFailureMessage := strings.TrimSpace(strings.Join([]string{agentOutput.turnFailureMessage, agentOutput.lastErrorMessage, agentErrorOutput}, " "))

	if agentOutput.resultIsError {
		agentFailureMessage = agentOutput.finalMessage
	}

	agentRunFailed := agentWaitErr != nil || agentOutput.resultIsError || agentOutput.turnFailureMessage != ""

	// The error text of Codex also counts as the usage limit.
	usageLimitReached := agentOutput.claudeUsageLimitReached ||
		(agentUsage != nil && agentUsage.UsedPercent >= 100) ||
		strings.Contains(strings.ToLower(agentFailureMessage), codexUsageLimitText)

	if agentRunFailed && usageLimitReached {
		usageLimitError := &AgentUsageLimitError{
			AgentKind:    agentRunRequest.AgentKind,
			LimitMessage: agentFailureMessage,
		}

		if agentUsage != nil {
			usageLimitError.UsageWindow = agentUsage.UsageWindow
			usageLimitError.ResetsAt = agentUsage.ResetsAt
		}

		return nil, usageLimitError
	}

	if agentWaitErr != nil {
		return nil, fmt.Errorf(
			"the %s CLI failed: %w: %s",
			agentRunRequest.AgentKind,
			agentWaitErr,
			agentFailureMessage,
		)
	}

	if agentOutput.outputReadErr != nil {
		return nil, fmt.Errorf("read the agent output: %w", agentOutput.outputReadErr)
	}

	if agentOutput.resultIsError {
		return nil, fmt.Errorf("the %s CLI reported an error: %s", agentRunRequest.AgentKind, agentOutput.finalMessage)
	}

	if agentOutput.turnFailureMessage != "" {
		return nil, fmt.Errorf("the %s CLI reported an error: %s", agentRunRequest.AgentKind, agentOutput.turnFailureMessage)
	}

	if agentOutput.finalMessage == "" {
		return nil, errors.New("the agent ended with no final message")
	}

	return &AgentRunResult{
		CliSessionId:  agentOutput.cliSessionId,
		FinalMessage:  agentOutput.finalMessage,
		ContextTokens: contextTokens,
	}, nil
}

// newAgentCommand builds the CLI command of the agent, and returns the CLI session ID that Claude starts with.
func (agentCliClient *AgentCliClient) newAgentCommand(ctx context.Context, agentRunRequest *AgentRunRequest) (*exec.Cmd, string, error) {
	var agentCommand *exec.Cmd

	cliSessionId := agentRunRequest.ResumeCliSessionId

	switch agentRunRequest.AgentKind {
	case agentSessionModel.ClaudeAgentKindEnum:
		claudeArgs := []string{
			"-p",
			"--output-format", "stream-json",
			"--verbose",
			"--dangerously-skip-permissions",
			"--append-system-prompt", agentRunRequest.BridgeInstructions,
		}

		if cliSessionId == "" {
			cliSessionId = uuid.NewString()
			claudeArgs = append(claudeArgs, "--session-id", cliSessionId)
		} else {
			claudeArgs = append(claudeArgs, "--resume", cliSessionId)
		}

		agentCommand = exec.CommandContext(ctx, agentCliClient.claudeExecutable, claudeArgs...)
		agentCommand.Stdin = strings.NewReader(agentRunRequest.Prompt)
	case agentSessionModel.CodexAgentKindEnum:
		codexArgs := []string{"exec", "--json", "--dangerously-bypass-approvals-and-sandbox", "-"}
		codexPrompt := agentRunRequest.BridgeInstructions + "\n\n" + agentRunRequest.Prompt

		// A resumed Codex session gets only the prompt.
		if cliSessionId != "" {
			codexArgs = []string{"exec", "resume", "--json", "--dangerously-bypass-approvals-and-sandbox", cliSessionId, "-"}
			codexPrompt = agentRunRequest.Prompt
		}

		agentCommand = exec.CommandContext(ctx, agentCliClient.codexExecutable, codexArgs...)
		agentCommand.Stdin = strings.NewReader(codexPrompt)
	default:
		return nil, "", fmt.Errorf("unknown agent kind %q", agentRunRequest.AgentKind)
	}

	agentEnvironment := environmentWithoutPrefixes(os.Environ(), agentHiddenEnvironmentPrefixes)
	agentEnvironment = append(agentEnvironment, agentRunRequest.AgentEnvironment...)

	agentCommand.Dir = agentRunRequest.WorkingDirectory
	agentCommand.Env = agentEnvironment
	agentCommand.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}

	agentCommand.Cancel = func() error {
		return syscall.Kill(-agentCommand.Process.Pid, syscall.SIGTERM)
	}

	agentCommand.WaitDelay = agentStopGracePeriod

	return agentCommand, cliSessionId, nil
}

// readAgentOutput reads the JSON output lines of the agent, and passes each step to AgentStepTaken and each new usage to UsageReported.
func readAgentOutput(agentStdout io.Reader, agentRunRequest *AgentRunRequest, cliSessionId string, sessionLog *codexSessionLog) *agentOutputSummary {
	agentOutput := &agentOutputSummary{
		cliSessionId: cliSessionId,
	}

	agentStepTaken := agentRunRequest.AgentStepTaken
	if agentStepTaken == nil {
		agentStepTaken = func(agentStep *AgentStep) {}
	}

	usageReported := agentRunRequest.UsageReported
	if usageReported == nil {
		usageReported = func(windowUsages []AgentUsage) {}
	}

	// A Claude text becomes a step only when another step follows it.
	pendingClaudeMessage := ""

	agentOutputScanner := bufio.NewScanner(agentStdout)
	agentOutputScanner.Buffer(make([]byte, 0, 64*1024), agentOutputLineMaxBytes)

	for agentOutputScanner.Scan() {
		var outputLine agentOutputLine
		if err := json.Unmarshal(agentOutputScanner.Bytes(), &outputLine); err != nil {
			continue
		}

		switch outputLine.Type {
		case "assistant":
			var assistantMessage claudeAssistantMessage
			if err := json.Unmarshal(outputLine.Message, &assistantMessage); err != nil {
				continue
			}

			if assistantMessage.Usage != nil && outputLine.ParentToolUseId == nil {
				agentOutput.contextTokens = assistantMessage.Usage.InputTokens +
					assistantMessage.Usage.CacheCreationInputTokens +
					assistantMessage.Usage.CacheReadInputTokens +
					assistantMessage.Usage.OutputTokens
			}

			for _, contentBlock := range assistantMessage.Content {
				if contentBlock.Type != "text" && contentBlock.Type != "tool_use" {
					continue
				}

				if pendingClaudeMessage != "" {
					agentStepTaken(&AgentStep{
						Message: pendingClaudeMessage,
					})

					pendingClaudeMessage = ""
				}

				if contentBlock.Type == "text" {
					pendingClaudeMessage = strings.TrimSpace(contentBlock.Text)
					continue
				}

				agentStepTaken(claudeToolStep(
					contentBlock.Name,
					contentBlock.Input.Command,
					contentBlock.Input.FilePath,
					contentBlock.Input.Pattern,
				))
			}
		case "rate_limit_event":
			if outputLine.RateLimitInfo != nil {
				agentOutput.windowUsages, agentOutput.claudeUsageLimitReached = readClaudeUsage(outputLine.RateLimitInfo)
				usageReported(agentOutput.windowUsages)
			}
		case "result":
			agentOutput.finalMessage = outputLine.Result
			agentOutput.resultIsError = outputLine.IsError
		case "thread.started":
			if outputLine.ThreadId != agentOutput.cliSessionId {
				agentOutput.cliSessionId = outputLine.ThreadId
				agentRunRequest.CliSessionStarted(agentOutput.cliSessionId)
			}
		case "item.started":
			if outputLine.Item != nil && outputLine.Item.Type == "command_execution" {
				agentStepTaken(&AgentStep{
					Action:    "Ran",
					Parameter: shortenStepParameter(unwrapCodexShellCommand(outputLine.Item.Command)),
				})
			}
		case "item.completed":
			if outputLine.Item == nil {
				continue
			}

			switch outputLine.Item.Type {
			case "agent_message":
				agentOutput.finalMessage = outputLine.Item.Text

				if outputLine.Item.Phase == codexCommentaryPhase {
					agentStepTaken(&AgentStep{
						Message: strings.TrimSpace(outputLine.Item.Text),
					})
				}
			case "file_change":
				for _, fileChange := range outputLine.Item.Changes {
					agentStepTaken(&AgentStep{
						Action:    "Edited",
						Parameter: shortenStepParameter(fileChange.Path),
					})
				}
			}
		case "turn.failed":
			if outputLine.Error != nil {
				agentOutput.turnFailureMessage = outputLine.Error.Message
			}
		case "error":
			// A message that is not a JSON string keeps the last error message, as other unreadable lines do.
			if err := json.Unmarshal(outputLine.Message, &agentOutput.lastErrorMessage); err != nil {
				continue
			}
		}

		if agentRunRequest.AgentKind == agentSessionModel.CodexAgentKindEnum && sessionLog.readNewLines(agentOutput.cliSessionId) {
			usageReported(sessionLog.windowUsages)
		}
	}

	agentOutput.outputReadErr = agentOutputScanner.Err()

	return agentOutput
}

// FindFullestAgentUsage returns nil when there is no usage.
func FindFullestAgentUsage(windowUsages []AgentUsage) *AgentUsage {
	var fullestUsage *AgentUsage

	for _, windowUsage := range windowUsages {
		if fullestUsage == nil || windowUsage.UsedPercent > fullestUsage.UsedPercent {
			fullestUsage = &windowUsage
		}
	}

	return fullestUsage
}

// readClaudeUsage returns the usage of each window, and whether a window is at its limit.
func readClaudeUsage(rateLimitInfo *claudeRateLimitInfo) ([]AgentUsage, bool) {
	usageLimitReached := rateLimitInfo.Status == claudeRejectedStatus
	windowUsages := []AgentUsage{}

	for usageWindowName, usageWindow := range rateLimitInfo.UnifiedWindows {
		windowUsage := AgentUsage{
			UsedPercent: usageWindow.Utilization * 100,
			ResetsAt:    time.Unix(usageWindow.ResetsAt, 0),
		}

		switch {
		case usageWindowName == claudeFiveHourWindowName:
			windowUsage.UsageWindow = FiveHourAgentUsageWindowEnum
		case strings.HasPrefix(usageWindowName, claudeWeeklyWindowNamePrefix):
			windowUsage.UsageWindow = WeeklyAgentUsageWindowEnum
		}

		if usageWindow.Status == claudeRejectedStatus {
			usageLimitReached = true
			windowUsage.UsedPercent = 100
		}

		windowUsages = append(windowUsages, windowUsage)
	}

	if len(windowUsages) == 0 && rateLimitInfo.ResetsAt != 0 && usageLimitReached {
		windowUsages = append(windowUsages, AgentUsage{
			UsedPercent: 100,
			ResetsAt:    time.Unix(rateLimitInfo.ResetsAt, 0),
		})
	}

	return windowUsages, usageLimitReached
}

// codexSessionLog holds the last context size and the last usage that Codex wrote to the log of a session.
type codexSessionLog struct {
	path          string
	readByteCount int64
	contextTokens int
	windowUsages  []AgentUsage
}

// readNewLines reads the lines that Codex added since the last call, and returns true when they report a usage.
func (sessionLog *codexSessionLog) readNewLines(codexThreadId string) bool {
	if codexThreadId == "" {
		return false
	}

	codexHomePath := os.Getenv("CODEX_HOME")

	if codexHomePath == "" {
		userHomePath, err := os.UserHomeDir()
		if err != nil {
			return false
		}

		codexHomePath = filepath.Join(userHomePath, ".codex")
	}

	codexLogPaths, err := filepath.Glob(filepath.Join(
		codexHomePath,
		"sessions",
		"*",
		"*",
		"*",
		"rollout-*-"+codexThreadId+".jsonl",
	))
	if err != nil || len(codexLogPaths) == 0 {
		return false
	}

	newestLogPath := codexLogPaths[len(codexLogPaths)-1]
	if newestLogPath != sessionLog.path {
		sessionLog.path = newestLogPath
		sessionLog.readByteCount = 0
	}

	codexLogFile, err := os.Open(sessionLog.path)
	if err != nil {
		return false
	}
	defer codexLogFile.Close()

	newLogBytes, err := io.ReadAll(io.NewSectionReader(codexLogFile, sessionLog.readByteCount, math.MaxInt64-sessionLog.readByteCount))
	if err != nil {
		return false
	}

	// Codex can be in the middle of a line, so the next call reads the rest.
	completeLinesByteCount := bytes.LastIndexByte(newLogBytes, '\n') + 1
	sessionLog.readByteCount += int64(completeLinesByteCount)
	usageIsReported := false

	for _, codexLogLine := range bytes.Split(newLogBytes[:completeLinesByteCount], []byte("\n")) {
		if !bytes.Contains(codexLogLine, []byte(`"token_count"`)) {
			continue
		}

		var tokenCountLine codexTokenCountLine
		if err := json.Unmarshal(codexLogLine, &tokenCountLine); err != nil || tokenCountLine.Payload.Type != "token_count" {
			continue
		}

		if tokenCountLine.Payload.Info != nil {
			sessionLog.contextTokens = tokenCountLine.Payload.Info.LastTokenUsage.InputTokens + tokenCountLine.Payload.Info.LastTokenUsage.OutputTokens
		}

		// Codex also reports other limits, such as "premium", with no windows.
		if tokenCountLine.Payload.RateLimits == nil || tokenCountLine.Payload.RateLimits.LimitId != codexUsageLimitId {
			continue
		}

		sessionLog.windowUsages = []AgentUsage{}
		usageIsReported = true

		for _, usageWindow := range []*codexUsageWindow{tokenCountLine.Payload.RateLimits.Primary, tokenCountLine.Payload.RateLimits.Secondary} {
			if usageWindow == nil {
				continue
			}

			windowUsage := AgentUsage{
				UsedPercent: usageWindow.UsedPercent,
				ResetsAt:    time.Unix(usageWindow.ResetsAt, 0),
			}

			switch usageWindow.WindowMinutes {
			case codexFiveHourWindowMinutes:
				windowUsage.UsageWindow = FiveHourAgentUsageWindowEnum
			case codexWeeklyWindowMinutes:
				windowUsage.UsageWindow = WeeklyAgentUsageWindowEnum
			}

			sessionLog.windowUsages = append(sessionLog.windowUsages, windowUsage)
		}
	}

	return usageIsReported
}

// claudeToolStep names a Claude tool call with a verb and its main input.
func claudeToolStep(toolName string, toolCommand string, toolFilePath string, toolPattern string) *AgentStep {
	switch toolName {
	case "Bash":
		return &AgentStep{
			Action:    "Ran",
			Parameter: shortenStepParameter(toolCommand),
		}
	case "Edit", "MultiEdit", "Write", "NotebookEdit":
		return &AgentStep{
			Action:    "Edited",
			Parameter: shortenStepParameter(toolFilePath),
		}
	case "Read":
		return &AgentStep{
			Action:    "Read",
			Parameter: shortenStepParameter(toolFilePath),
		}
	case "Grep", "Glob":
		return &AgentStep{
			Action:    "Searched",
			Parameter: shortenStepParameter(toolPattern),
		}
	default:
		return &AgentStep{
			Action:    "Used",
			Parameter: toolName,
		}
	}
}

// unwrapCodexShellCommand returns the command inside "/bin/zsh -lc '...'", or the whole command when it has no wrapper.
func unwrapCodexShellCommand(codexCommand string) string {
	shellCommandMatch := codexShellWrapperPattern.FindStringSubmatch(codexCommand)
	if shellCommandMatch == nil {
		return codexCommand
	}

	return shellCommandMatch[1]
}

// shortenStepParameter keeps the first line, and at most agentStepParameterMaxRunes characters.
func shortenStepParameter(stepParameter string) string {
	firstLine, _, hasMoreLines := strings.Cut(strings.TrimSpace(stepParameter), "\n")
	parameterRunes := []rune(firstLine)

	if len(parameterRunes) > agentStepParameterMaxRunes {
		return string(parameterRunes[:agentStepParameterMaxRunes]) + "…"
	}

	if hasMoreLines {
		return firstLine + " …"
	}

	return firstLine
}

// environmentWithoutPrefixes returns the entries of processEnvironment whose names start with none of hiddenPrefixes.
func environmentWithoutPrefixes(processEnvironment []string, hiddenPrefixes []string) []string {
	keptEnvironment := []string{}

	for _, environmentEntry := range processEnvironment {
		isHidden := false

		for _, hiddenPrefix := range hiddenPrefixes {
			if strings.HasPrefix(environmentEntry, hiddenPrefix) {
				isHidden = true
			}
		}

		if !isHidden {
			keptEnvironment = append(keptEnvironment, environmentEntry)
		}
	}

	return keptEnvironment
}
