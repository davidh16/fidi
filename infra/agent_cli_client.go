package infra

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"

	"github.com/google/uuid"
)

const agentOutputLineMaxBytes = 64 << 20

// The agent gets this long to stop after SIGTERM, before it is killed.
const agentStopGracePeriod = 10 * time.Second

const agentErrorOutputTailBytes = 2000

// The agent must not see the settings of the bridge, because they hold its secrets.
// The GitHub and git login entries go too, because the agent must use only the login of its run.
var agentHiddenEnvironmentPrefixes = []string{
	"LINEAR_",
	"GITHUB_",
	"GH_",
	"GIT_CONFIG",
	"GIT_AUTHOR_",
	"GIT_COMMITTER_",
	"DATABASE_PATH",
	"WORKTREES_PATH",
	"AGENT_RUN_TIMEOUT",
}

type AgentCLIClientInterface interface {
	RunAgent(ctx context.Context, agentRunRequest *AgentRunRequest) (*AgentRunResult, error)
}

type AgentRunRequest struct {
	AgentKind agentSessionModel.AgentKindEnum
	// ResumeCliSessionId continues that CLI session. Empty starts a new session.
	ResumeCliSessionId string
	WorkingDirectory   string
	Prompt             string
	BridgeInstructions string
	// AgentEnvironment is added to the environment of the agent, after the hidden entries are removed.
	AgentEnvironment []string
	// CliSessionStarted receives the session ID of the CLI as soon as the bridge knows it.
	CliSessionStarted func(cliSessionId string)
}

type AgentRunResult struct {
	CliSessionId string
	FinalMessage string
}

// agentOutputLine holds the fields that the bridge reads from the JSON lines of both CLIs.
type agentOutputLine struct {
	Type     string `json:"type"`
	IsError  bool   `json:"is_error"`
	Result   string `json:"result"`
	ThreadId string `json:"thread_id"`
	Message  string `json:"message"`
	Item     *struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"item"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type AgentCLIClient struct {
	claudeExecutable string
	codexExecutable  string
}

func NewAgentCLIClient(claudeExecutable string, codexExecutable string) *AgentCLIClient {
	return &AgentCLIClient{
		claudeExecutable: claudeExecutable,
		codexExecutable:  codexExecutable,
	}
}

// RunAgent runs one new agent session with no person present, and waits until it ends.
func (agentCLIClient *AgentCLIClient) RunAgent(ctx context.Context, agentRunRequest *AgentRunRequest) (*AgentRunResult, error) {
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

		agentCommand = exec.CommandContext(ctx, agentCLIClient.claudeExecutable, claudeArgs...)
		agentCommand.Stdin = strings.NewReader(agentRunRequest.Prompt)
	case agentSessionModel.CodexAgentKindEnum:
		codexArgs := []string{"exec", "--json", "--dangerously-bypass-approvals-and-sandbox", "-"}
		codexPrompt := agentRunRequest.BridgeInstructions + "\n\n" + agentRunRequest.Prompt

		// A resumed Codex session already holds the bridge instructions from its first prompt.
		if cliSessionId != "" {
			codexArgs = []string{"exec", "resume", "--json", "--dangerously-bypass-approvals-and-sandbox", cliSessionId, "-"}
			codexPrompt = agentRunRequest.Prompt
		}

		agentCommand = exec.CommandContext(ctx, agentCLIClient.codexExecutable, codexArgs...)
		agentCommand.Stdin = strings.NewReader(codexPrompt)
	default:
		return nil, fmt.Errorf("unknown agent kind %q", agentRunRequest.AgentKind)
	}

	agentEnvironment := []string{}

	for _, environmentEntry := range os.Environ() {
		isHiddenFromAgent := false

		for _, agentHiddenEnvironmentPrefix := range agentHiddenEnvironmentPrefixes {
			if strings.HasPrefix(environmentEntry, agentHiddenEnvironmentPrefix) {
				isHiddenFromAgent = true
			}
		}

		if !isHiddenFromAgent {
			agentEnvironment = append(agentEnvironment, environmentEntry)
		}
	}

	agentEnvironment = append(agentEnvironment, agentRunRequest.AgentEnvironment...)

	agentCommand.Dir = agentRunRequest.WorkingDirectory
	agentCommand.Env = agentEnvironment
	agentCommand.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	agentCommand.Cancel = func() error {
		return syscall.Kill(-agentCommand.Process.Pid, syscall.SIGTERM)
	}
	agentCommand.WaitDelay = agentStopGracePeriod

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

	finalMessage := ""
	resultIsError := false
	turnFailureMessage := ""
	lastErrorMessage := ""

	agentOutputScanner := bufio.NewScanner(agentStdout)
	agentOutputScanner.Buffer(make([]byte, 0, 64*1024), agentOutputLineMaxBytes)

	for agentOutputScanner.Scan() {
		var outputLine agentOutputLine
		if err := json.Unmarshal(agentOutputScanner.Bytes(), &outputLine); err != nil {
			continue
		}

		switch outputLine.Type {
		case "result":
			finalMessage = outputLine.Result
			resultIsError = outputLine.IsError
		case "thread.started":
			if outputLine.ThreadId != cliSessionId {
				cliSessionId = outputLine.ThreadId
				agentRunRequest.CliSessionStarted(cliSessionId)
			}
		case "item.completed":
			if outputLine.Item != nil && outputLine.Item.Type == "agent_message" {
				finalMessage = outputLine.Item.Text
			}
		case "turn.failed":
			if outputLine.Error != nil {
				turnFailureMessage = outputLine.Error.Message
			}
		case "error":
			lastErrorMessage = outputLine.Message
		}
	}

	agentOutputReadErr := agentOutputScanner.Err()
	agentWaitErr := agentCommand.Wait()

	if ctx.Err() != nil {
		return nil, fmt.Errorf("the agent run stopped: %w", ctx.Err())
	}

	if agentWaitErr != nil {
		agentErrorOutput := agentStderr.String()
		if len(agentErrorOutput) > agentErrorOutputTailBytes {
			agentErrorOutput = agentErrorOutput[len(agentErrorOutput)-agentErrorOutputTailBytes:]
		}

		return nil, fmt.Errorf(
			"the %s CLI failed: %w: %s",
			agentRunRequest.AgentKind,
			agentWaitErr,
			strings.TrimSpace(strings.Join([]string{turnFailureMessage, lastErrorMessage, agentErrorOutput}, " ")),
		)
	}

	if agentOutputReadErr != nil {
		return nil, fmt.Errorf("read the agent output: %w", agentOutputReadErr)
	}

	if resultIsError {
		return nil, fmt.Errorf("the %s CLI reported an error: %s", agentRunRequest.AgentKind, finalMessage)
	}

	if turnFailureMessage != "" {
		return nil, fmt.Errorf("the %s CLI reported an error: %s", agentRunRequest.AgentKind, turnFailureMessage)
	}

	if finalMessage == "" {
		return nil, errors.New("the agent ended with no final message")
	}

	return &AgentRunResult{
		CliSessionId: cliSessionId,
		FinalMessage: finalMessage,
	}, nil
}
