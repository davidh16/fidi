package tests

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/davidh16/fidi/infra"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunAgent_Success_WhenClaudeReportsResult(t *testing.T) {
	agentRunResult, startedCliSessionIds, err := runFakeAgent(t, context.Background(), agentSessionModel.ClaudeAgentKindEnum, `
echo '{"type":"system","subtype":"init"}'
echo 'not json'
echo '{"type":"result","subtype":"success","is_error":false,"result":"Opened the pull request."}'`)

	require.NoError(t, err)
	require.Len(t, startedCliSessionIds, 1)
	assert.Equal(t, startedCliSessionIds[0], agentRunResult.CliSessionId)
	assert.Equal(t, "Opened the pull request.", agentRunResult.FinalMessage)
}

func TestRunAgent_Failure_WhenClaudeResultIsError(t *testing.T) {
	_, _, err := runFakeAgent(t, context.Background(), agentSessionModel.ClaudeAgentKindEnum, `
echo '{"type":"result","subtype":"error_max_turns","is_error":true,"result":"Too many turns."}'`)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "Too many turns.")
}

func TestRunAgent_Success_WhenCodexReportsAgentMessage(t *testing.T) {
	agentRunResult, startedCliSessionIds, err := runFakeAgent(t, context.Background(), agentSessionModel.CodexAgentKindEnum, `
echo '{"type":"thread.started","thread_id":"codex-thread-1"}'
echo '{"type":"error","message":"Reconnecting... 1/5"}'
echo '{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"First note."}}'
echo '{"type":"item.completed","item":{"id":"item_1","type":"agent_message","text":"Opened the pull request."}}'
echo '{"type":"turn.completed","usage":{"input_tokens":10}}'`)

	require.NoError(t, err)
	assert.Equal(t, []string{"codex-thread-1"}, startedCliSessionIds)
	assert.Equal(t, "codex-thread-1", agentRunResult.CliSessionId)
	assert.Equal(t, "Opened the pull request.", agentRunResult.FinalMessage)
}

func TestRunAgent_Failure_WhenCodexTurnFails(t *testing.T) {
	_, _, err := runFakeAgent(t, context.Background(), agentSessionModel.CodexAgentKindEnum, `
echo '{"type":"thread.started","thread_id":"codex-thread-1"}'
echo '{"type":"turn.failed","error":{"message":"Usage limit reached."}}'
echo 'stack trace' >&2
exit 1`)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "Usage limit reached.")
	assert.Contains(t, err.Error(), "stack trace")
}

func TestRunAgent_Success_WhenBridgeSettingsAreHiddenFromAgent(t *testing.T) {
	t.Setenv("LINEAR_CLAUDE_CLIENT_SECRET", "bridge-secret")
	t.Setenv("GH_TOKEN", "personal-token")
	t.Setenv("GH_CONFIG_DIR", "/personal-login")
	t.Setenv("AGENT_VISIBLE_SETTING", "visible")

	agentRunResult, _, err := runFakeAgent(t, context.Background(), agentSessionModel.ClaudeAgentKindEnum, `
echo "{\"type\":\"result\",\"is_error\":false,\"result\":\"secret=$LINEAR_CLAUDE_CLIENT_SECRET token=$GH_TOKEN login=$GH_CONFIG_DIR visible=$AGENT_VISIBLE_SETTING\"}"`)

	require.NoError(t, err)
	assert.Equal(t, "secret= token= login=/run-login visible=visible", agentRunResult.FinalMessage)
}

func TestRunAgent_Failure_WhenRunIsCancelled(t *testing.T) {
	agentRunCtx, cancelAgentRun := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancelAgentRun()

	startedAt := time.Now()

	_, _, err := runFakeAgent(t, agentRunCtx, agentSessionModel.ClaudeAgentKindEnum, `sleep 30`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "stopped")
	assert.Less(t, time.Since(startedAt), 5*time.Second)
}

// The fake CLI of the resume tests reports its arguments and its prompt as the final message.
func TestRunAgent_Success_WhenClaudeResumesSession(t *testing.T) {
	fakeCliPath := writeFakeCli(t, `echo "{\"type\":\"result\",\"is_error\":false,\"result\":\"$*\"}"`)
	agentCliClient := infra.NewAgentCliClient(fakeCliPath, fakeCliPath)

	startedCliSessionIds := []string{}

	agentRunResult, err := agentCliClient.RunAgent(context.Background(), &infra.AgentRunRequest{
		AgentKind:          agentSessionModel.ClaudeAgentKindEnum,
		ResumeCliSessionId: "claude-session-1",
		WorkingDirectory:   t.TempDir(),
		Prompt:             "Also add a test.",
		BridgeInstructions: "Work only here.",
		CliSessionStarted: func(cliSessionId string) {
			startedCliSessionIds = append(startedCliSessionIds, cliSessionId)
		},
	})
	require.NoError(t, err)
	assert.Contains(t, agentRunResult.FinalMessage, "--resume claude-session-1")
	assert.NotContains(t, agentRunResult.FinalMessage, "--session-id")
	assert.Equal(t, "claude-session-1", agentRunResult.CliSessionId)
	assert.Equal(t, []string{"claude-session-1"}, startedCliSessionIds)
}

func TestRunAgent_Success_WhenCodexResumesSession(t *testing.T) {
	fakeCliPath := filepath.Join(t.TempDir(), "fake-cli")
	require.NoError(t, os.WriteFile(fakeCliPath, []byte(`#!/bin/sh
codexPrompt=$(cat)
echo "{\"type\":\"thread.started\",\"thread_id\":\"codex-thread-1\"}"
echo "{\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"text\":\"args=$* prompt=$codexPrompt\"}}"
`), 0o700))
	agentCliClient := infra.NewAgentCliClient(fakeCliPath, fakeCliPath)

	startedCliSessionIds := []string{}

	agentRunResult, err := agentCliClient.RunAgent(context.Background(), &infra.AgentRunRequest{
		AgentKind:          agentSessionModel.CodexAgentKindEnum,
		ResumeCliSessionId: "codex-thread-1",
		WorkingDirectory:   t.TempDir(),
		Prompt:             "Also add a test.",
		BridgeInstructions: "Work only here.",
		CliSessionStarted: func(cliSessionId string) {
			startedCliSessionIds = append(startedCliSessionIds, cliSessionId)
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "args=exec resume --json --dangerously-bypass-approvals-and-sandbox codex-thread-1 - prompt=Also add a test.", agentRunResult.FinalMessage)
	assert.Empty(t, startedCliSessionIds)
}

func TestRunAgent_Success_WhenClaudeReportsSteps(t *testing.T) {
	agentRunResult, agentSteps := runFakeAgentForSteps(t, agentSessionModel.ClaudeAgentKindEnum, `{"type":"system","subtype":"init"}
{"type":"assistant","message":{"content":[{"type":"text","text":"I will read the README."},{"type":"tool_use","name":"Read","input":{"file_path":"/w/README.md"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","content":"ok"}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"cat <<EOF > notes.txt\nhello\nEOF"}}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"/w/README.md"}},{"type":"tool_use","name":"TodoWrite","input":{}}]}}
{"type":"assistant","message":{"content":[{"type":"text","text":"Done."}]}}
{"type":"result","is_error":false,"result":"Done."}
`)

	assert.Equal(t, "Done.", agentRunResult.FinalMessage)
	assert.Equal(t, []infra.AgentStep{
		{
			Message: "I will read the README.",
		},
		{
			Action:    "Read",
			Parameter: "/w/README.md",
		},
		{
			Action:    "Ran",
			Parameter: "cat <<EOF > notes.txt …",
		},
		{
			Action:    "Edited",
			Parameter: "/w/README.md",
		},
		{
			Action:    "Used",
			Parameter: "TodoWrite",
		},
	}, agentSteps)
}

func TestRunAgent_Success_WhenCodexReportsSteps(t *testing.T) {
	agentRunResult, agentSteps := runFakeAgentForSteps(t, agentSessionModel.CodexAgentKindEnum, `{"type":"thread.started","thread_id":"codex-thread-1"}
{"type":"item.completed","item":{"type":"agent_message","text":"I will start.","phase":"commentary"}}
{"type":"item.started","item":{"type":"command_execution","command":"/bin/zsh -lc 'ls -la'"}}
{"type":"item.completed","item":{"type":"command_execution","command":"/bin/zsh -lc 'ls -la'","exit_code":0}}
{"type":"item.completed","item":{"type":"file_change","changes":[{"path":"README.md","kind":"update"}]}}
{"type":"item.completed","item":{"type":"agent_message","text":"Done.","phase":"final_answer"}}
`)

	assert.Equal(t, "Done.", agentRunResult.FinalMessage)
	assert.Equal(t, []infra.AgentStep{
		{
			Message: "I will start.",
		},
		{
			Action:    "Ran",
			Parameter: "ls -la",
		},
		{
			Action:    "Edited",
			Parameter: "README.md",
		},
	}, agentSteps)
}

func TestRunAgent_Success_WhenClaudeReportsContextSize(t *testing.T) {
	agentRunResult, _ := runFakeAgentForSteps(t, agentSessionModel.ClaudeAgentKindEnum, `{"type":"assistant","parent_tool_use_id":null,"message":{"usage":{"input_tokens":2,"cache_creation_input_tokens":1000,"cache_read_input_tokens":20000,"output_tokens":30},"content":[]}}
{"type":"assistant","parent_tool_use_id":"tool-1","message":{"usage":{"input_tokens":5,"cache_creation_input_tokens":0,"cache_read_input_tokens":90000,"output_tokens":5},"content":[]}}
{"type":"result","is_error":false,"result":"Done."}
`)

	assert.Equal(t, 21032, agentRunResult.ContextTokens)
}

func TestRunAgent_Success_WhenCodexLogHoldsContextSize(t *testing.T) {
	writeTestCodexLog(t, "codex-thread-1", `{"type":"event_msg","payload":{"type":"token_count","info":null}}
{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":30000,"cached_input_tokens":25000,"output_tokens":100}}}}
{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":41000,"cached_input_tokens":40000,"output_tokens":200}}}}
`)

	agentRunResult, _ := runFakeAgentForSteps(t, agentSessionModel.CodexAgentKindEnum, `{"type":"thread.started","thread_id":"codex-thread-1"}
{"type":"item.completed","item":{"type":"agent_message","text":"Done.","phase":"final_answer"}}
`)

	assert.Equal(t, 41200, agentRunResult.ContextTokens)
}

func TestRunAgent_Success_WhenClaudeReportsUsage(t *testing.T) {
	agentUsage := runFakeAgentForUsage(t, agentSessionModel.ClaudeAgentKindEnum, `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1797078600,"unifiedWindows":{"five_hour":{"utilization":0.69,"resetsAt":1797078600,"status":"allowed"},"seven_day":{"utilization":0.43,"resetsAt":1797231600,"status":"allowed"}}}}
{"type":"result","is_error":false,"result":"Done."}
`)

	require.NotNil(t, agentUsage)
	assert.Equal(t, infra.FiveHourAgentUsageWindowEnum, agentUsage.UsageWindow)
	assert.InDelta(t, 69, agentUsage.UsedPercent, 0.001)
	assert.Equal(t, time.Unix(1797078600, 0), agentUsage.ResetsAt)
}

func TestRunAgent_Success_WhenClaudeReportsOtherFullestWindow(t *testing.T) {
	testCases := map[string]struct {
		windowName          string
		expectedUsageWindow infra.AgentUsageWindowEnum
	}{
		"weekly window of all models": {
			windowName:          "seven_day",
			expectedUsageWindow: infra.WeeklyAgentUsageWindowEnum,
		},
		"weekly window of one model": {
			windowName:          "seven_day_opus",
			expectedUsageWindow: infra.WeeklyAgentUsageWindowEnum,
		},
		"unknown window": {
			windowName:          "one_month",
			expectedUsageWindow: "",
		},
	}

	for testCaseName, testCase := range testCases {
		t.Run(testCaseName, func(t *testing.T) {
			agentUsage := runFakeAgentForUsage(t, agentSessionModel.ClaudeAgentKindEnum, `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","unifiedWindows":{"five_hour":{"utilization":0.2,"resetsAt":1797078600,"status":"allowed"},"`+testCase.windowName+`":{"utilization":0.82,"resetsAt":1797231600,"status":"allowed"}}}}
{"type":"result","is_error":false,"result":"Done."}
`)

			require.NotNil(t, agentUsage)
			assert.Equal(t, testCase.expectedUsageWindow, agentUsage.UsageWindow)
			assert.InDelta(t, 82, agentUsage.UsedPercent, 0.001)
			assert.Equal(t, time.Unix(1797231600, 0), agentUsage.ResetsAt)
		})
	}
}

func TestRunAgent_Success_WhenWeeklyWindowOfCodexIsFullest(t *testing.T) {
	writeTestCodexLog(t, "codex-thread-1", `{"type":"event_msg","payload":{"type":"token_count","info":null,"rate_limits":{"limit_id":"codex","primary":{"used_percent":10.0,"window_minutes":300,"resets_at":1796684258},"secondary":{"used_percent":62.0,"window_minutes":10080,"resets_at":1796901522}}}}
`)

	agentUsage := runFakeAgentForUsage(t, agentSessionModel.CodexAgentKindEnum, `{"type":"thread.started","thread_id":"codex-thread-1"}
{"type":"item.completed","item":{"type":"agent_message","text":"Done.","phase":"final_answer"}}
`)

	assert.Equal(t, &infra.AgentUsage{
		UsageWindow: infra.WeeklyAgentUsageWindowEnum,
		UsedPercent: 62,
		ResetsAt:    time.Unix(1796901522, 0),
	}, agentUsage)
}

func TestRunAgent_Failure_WhenCodexIsStoppedAtUsageReport(t *testing.T) {
	writeTestCodexLog(t, "codex-thread-1", "")

	codexLogPaths, err := filepath.Glob(filepath.Join(os.Getenv("CODEX_HOME"), "sessions", "*", "*", "*", "*.jsonl"))
	require.NoError(t, err)
	require.Len(t, codexLogPaths, 1)

	fakeCliPath := writeFakeCli(t, `echo '{"type":"thread.started","thread_id":"codex-thread-1"}'
echo '{"type":"event_msg","payload":{"type":"token_count","info":null,"rate_limits":{"limit_id":"codex","primary":{"used_percent":96.0,"window_minutes":300,"resets_at":1796684258},"secondary":{"used_percent":62.0,"window_minutes":10080,"resets_at":1796901522}}}}' >> '`+codexLogPaths[0]+`'
echo '{"type":"item.started","item":{"type":"command_execution","command":"go test ./..."}}'
sleep 30`)

	runCtx, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()

	reportedWindowUsages := [][]infra.AgentUsage{}
	startedAt := time.Now()

	_, err = infra.NewAgentCliClient(fakeCliPath, fakeCliPath).RunAgent(runCtx, &infra.AgentRunRequest{
		AgentKind:         agentSessionModel.CodexAgentKindEnum,
		WorkingDirectory:  t.TempDir(),
		Prompt:            "Fix the bug.",
		CliSessionStarted: func(cliSessionId string) {},
		UsageReported: func(windowUsages []infra.AgentUsage) {
			reportedWindowUsages = append(reportedWindowUsages, windowUsages)
			cancelRun()
		},
	})

	require.ErrorIs(t, err, context.Canceled)
	assert.Less(t, time.Since(startedAt), 15*time.Second)
	assert.Equal(t, [][]infra.AgentUsage{
		{
			{
				UsageWindow: infra.FiveHourAgentUsageWindowEnum,
				UsedPercent: 96,
				ResetsAt:    time.Unix(1796684258, 0),
			},
			{
				UsageWindow: infra.WeeklyAgentUsageWindowEnum,
				UsedPercent: 62,
				ResetsAt:    time.Unix(1796901522, 0),
			},
		},
	}, reportedWindowUsages)
}

func TestRunAgent_Success_WhenContinuedCodexLogHoldsOldUsage(t *testing.T) {
	writeTestCodexLog(t, "codex-thread-1", `{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":41000,"output_tokens":200}},"rate_limits":{"limit_id":"codex","primary":{"used_percent":96.0,"window_minutes":300,"resets_at":1796684258},"secondary":null}}}
`)

	fakeCliPath := writeFakeCli(t, `echo '{"type":"thread.started","thread_id":"codex-thread-1"}'
echo '{"type":"item.completed","item":{"type":"agent_message","text":"Done.","phase":"final_answer"}}'`)

	agentRunResult, err := infra.NewAgentCliClient(fakeCliPath, fakeCliPath).RunAgent(context.Background(), &infra.AgentRunRequest{
		AgentKind:          agentSessionModel.CodexAgentKindEnum,
		ResumeCliSessionId: "codex-thread-1",
		WorkingDirectory:   t.TempDir(),
		Prompt:             "Continue.",
		CliSessionStarted:  func(cliSessionId string) {},
		UsageReported: func(windowUsages []infra.AgentUsage) {
			assert.Fail(t, "the old usage was reported")
		},
	})

	require.NoError(t, err)
	assert.Equal(t, 41200, agentRunResult.ContextTokens)
}

func TestRunAgent_Failure_WhenClaudeReachesUsageLimit(t *testing.T) {
	_, _, err := runFakeAgentFromOutput(t, agentSessionModel.ClaudeAgentKindEnum, `{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1797078600,"unifiedWindows":{"five_hour":{"utilization":1,"resetsAt":1797078600,"status":"rejected"}}}}
{"type":"result","is_error":true,"result":"You've hit your limit."}
`, "exit 1")

	var usageLimitError *infra.AgentUsageLimitError
	require.ErrorAs(t, err, &usageLimitError)
	assert.Equal(t, infra.FiveHourAgentUsageWindowEnum, usageLimitError.UsageWindow)
	assert.Equal(t, time.Unix(1797078600, 0), usageLimitError.ResetsAt)
}

func TestRunAgent_Failure_WhenCodexReachesUsageLimit(t *testing.T) {
	writeTestCodexLog(t, "codex-thread-1", `{"type":"event_msg","payload":{"type":"token_count","info":null,"rate_limits":{"limit_id":"codex","primary":{"used_percent":100.0,"window_minutes":300,"resets_at":1796684258},"secondary":{"used_percent":62.0,"window_minutes":10080,"resets_at":1796901522}}}}
{"type":"event_msg","payload":{"type":"token_count","info":null,"rate_limits":{"limit_id":"premium","primary":null,"secondary":null}}}
`)

	_, _, err := runFakeAgentFromOutput(t, agentSessionModel.CodexAgentKindEnum, `{"type":"thread.started","thread_id":"codex-thread-1"}
{"type":"error","message":"You’ve hit your usage limit. Upgrade to Pro, or try again at 11:57 PM."}
{"type":"turn.failed","error":{"message":"You’ve hit your usage limit. Upgrade to Pro, or try again at 11:57 PM."}}
`, "exit 1")

	var usageLimitError *infra.AgentUsageLimitError
	require.ErrorAs(t, err, &usageLimitError)
	assert.Equal(t, infra.FiveHourAgentUsageWindowEnum, usageLimitError.UsageWindow)
	assert.Equal(t, time.Unix(1796684258, 0), usageLimitError.ResetsAt)
}

func TestRunAgent_Failure_WhenOtherErrorIsNoUsageLimit(t *testing.T) {
	_, _, err := runFakeAgentFromOutput(t, agentSessionModel.ClaudeAgentKindEnum, `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","unifiedWindows":{"five_hour":{"utilization":0.5,"resetsAt":1797078600,"status":"allowed"}}}}
{"type":"result","is_error":true,"result":"The API is overloaded."}
`, "exit 1")

	var usageLimitError *infra.AgentUsageLimitError
	require.Error(t, err)
	assert.False(t, errors.As(err, &usageLimitError))
}

// writeFakeCli writes a shell script that stands in for the claude or codex CLI.
func writeFakeCli(t *testing.T, scriptBody string) string {
	t.Helper()

	fakeCliPath := filepath.Join(t.TempDir(), "fake-cli")
	require.NoError(t, os.WriteFile(fakeCliPath, []byte("#!/bin/sh\ncat > /dev/null\n"+scriptBody+"\n"), 0o700))

	return fakeCliPath
}

func runFakeAgent(t *testing.T, ctx context.Context, agentKind agentSessionModel.AgentKindEnum, scriptBody string) (*infra.AgentRunResult, []string, error) {
	t.Helper()

	fakeCliPath := writeFakeCli(t, scriptBody)
	agentCliClient := infra.NewAgentCliClient(fakeCliPath, fakeCliPath)

	startedCliSessionIds := []string{}

	agentRunResult, err := agentCliClient.RunAgent(ctx, &infra.AgentRunRequest{
		AgentKind:          agentKind,
		WorkingDirectory:   t.TempDir(),
		Prompt:             "Fix the bug.",
		BridgeInstructions: "Work only here.",
		AgentEnvironment:   []string{"GH_CONFIG_DIR=/run-login"},
		CliSessionStarted: func(cliSessionId string) {
			startedCliSessionIds = append(startedCliSessionIds, cliSessionId)
		},
	})

	return agentRunResult, startedCliSessionIds, err
}

func runFakeAgentForSteps(t *testing.T, agentKind agentSessionModel.AgentKindEnum, agentOutputLines string) (*infra.AgentRunResult, []infra.AgentStep) {
	t.Helper()

	agentRunResult, agentSteps, err := runFakeAgentFromOutput(t, agentKind, agentOutputLines, "exit 0")
	require.NoError(t, err)

	return agentRunResult, agentSteps
}

// runFakeAgentForUsage returns the fullest usage of the last report of the run.
func runFakeAgentForUsage(t *testing.T, agentKind agentSessionModel.AgentKindEnum, agentOutputLines string) *infra.AgentUsage {
	t.Helper()

	agentOutputPath := filepath.Join(t.TempDir(), "agent-output.jsonl")
	require.NoError(t, os.WriteFile(agentOutputPath, []byte(agentOutputLines), 0o600))

	fakeCliPath := writeFakeCli(t, "cat '"+agentOutputPath+"'")

	var fullestUsage *infra.AgentUsage

	_, err := infra.NewAgentCliClient(fakeCliPath, fakeCliPath).RunAgent(context.Background(), &infra.AgentRunRequest{
		AgentKind:         agentKind,
		WorkingDirectory:  t.TempDir(),
		Prompt:            "Fix the bug.",
		CliSessionStarted: func(cliSessionId string) {},
		UsageReported: func(windowUsages []infra.AgentUsage) {
			fullestUsage = infra.FindFullestAgentUsage(windowUsages)
		},
	})
	require.NoError(t, err)

	return fullestUsage
}

// runFakeAgentFromOutput prints agentOutputLines as the CLI output, and then runs exitCommand.
func runFakeAgentFromOutput(t *testing.T, agentKind agentSessionModel.AgentKindEnum, agentOutputLines string, exitCommand string) (*infra.AgentRunResult, []infra.AgentStep, error) {
	t.Helper()

	agentOutputPath := filepath.Join(t.TempDir(), "agent-output.jsonl")
	require.NoError(t, os.WriteFile(agentOutputPath, []byte(agentOutputLines), 0o600))

	fakeCliPath := writeFakeCli(t, "cat '"+agentOutputPath+"'\n"+exitCommand)
	agentCliClient := infra.NewAgentCliClient(fakeCliPath, fakeCliPath)

	agentSteps := []infra.AgentStep{}

	agentRunResult, err := agentCliClient.RunAgent(context.Background(), &infra.AgentRunRequest{
		AgentKind:          agentKind,
		WorkingDirectory:   t.TempDir(),
		Prompt:             "Fix the bug.",
		BridgeInstructions: "Work only here.",
		CliSessionStarted:  func(cliSessionId string) {},
		AgentStepTaken: func(agentStep *infra.AgentStep) {
			agentSteps = append(agentSteps, *agentStep)
		},
	})

	return agentRunResult, agentSteps, err
}

func writeTestCodexLog(t *testing.T, codexThreadId string, codexLogLines string) {
	t.Helper()

	codexHomePath := t.TempDir()
	t.Setenv("CODEX_HOME", codexHomePath)

	codexLogFolderPath := filepath.Join(codexHomePath, "sessions", "2026", "12", "12")
	require.NoError(t, os.MkdirAll(codexLogFolderPath, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(codexLogFolderPath, "rollout-2026-12-12T11-05-56-"+codexThreadId+".jsonl"), []byte(codexLogLines), 0o600))
}
