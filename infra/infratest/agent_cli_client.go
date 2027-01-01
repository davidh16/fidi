package infratest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/davidh16/fidi/infra"
)

// FakeAgentCliClient records each request, and waits for ReleaseRun when it is set, or until ctx ends.
type FakeAgentCliClient struct {
	AgentRunRequests chan infra.AgentRunRequest
	GhHostsFiles     chan string
	ReleaseRun       chan struct{}
	AgentRunErr      error
	// Empty means "Opened pull request 7."
	FinalMessage  string
	AgentSteps    []*infra.AgentStep
	ContextTokens int
	// UsageReportsByRun holds the usage that each run reports at its start, in the order of the runs.
	UsageReportsByRun [][]infra.AgentUsage
	// FinishesAfterUsageStop lets a run finish that the bridge stops at its usage report.
	FinishesAfterUsageStop bool
	// FirstRunErr fails only the first run.
	FirstRunErr     error
	runCount        atomic.Int32
	startedRunCount atomic.Int32
	// newCliSessionCount numbers the new CLI sessions: cli-session-1, cli-session-2, and so on.
	newCliSessionCount atomic.Int32
}

func (fakeAgentCli *FakeAgentCliClient) RunAgent(ctx context.Context, agentRunRequest *infra.AgentRunRequest) (*infra.AgentRunResult, error) {
	cliSessionId := agentRunRequest.ResumeCliSessionId
	if cliSessionId == "" {
		cliSessionId = fmt.Sprintf("cli-session-%d", fakeAgentCli.newCliSessionCount.Add(1))
	}

	startedRunIndex := int(fakeAgentCli.startedRunCount.Add(1)) - 1

	agentRunRequest.CliSessionStarted(cliSessionId)
	fakeAgentCli.AgentRunRequests <- *agentRunRequest

	if startedRunIndex < len(fakeAgentCli.UsageReportsByRun) && agentRunRequest.UsageReported != nil {
		agentRunRequest.UsageReported(fakeAgentCli.UsageReportsByRun[startedRunIndex])

		if ctx.Err() != nil && !fakeAgentCli.FinishesAfterUsageStop {
			return nil, ctx.Err()
		}
	}

	for _, agentStep := range fakeAgentCli.AgentSteps {
		agentRunRequest.AgentStepTaken(agentStep)
	}

	if fakeAgentCli.GhHostsFiles != nil {
		fakeAgentCli.GhHostsFiles <- ReadGhHostsFile(agentRunRequest)
	}

	if fakeAgentCli.ReleaseRun != nil {
		select {
		case <-fakeAgentCli.ReleaseRun:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	if fakeAgentCli.AgentRunErr != nil {
		return nil, fakeAgentCli.AgentRunErr
	}

	if fakeAgentCli.runCount.Add(1) == 1 && fakeAgentCli.FirstRunErr != nil {
		return nil, fakeAgentCli.FirstRunErr
	}

	finalMessage := fakeAgentCli.FinalMessage
	if finalMessage == "" {
		finalMessage = "Opened pull request 7."
	}

	return &infra.AgentRunResult{
		CliSessionId:  cliSessionId,
		FinalMessage:  finalMessage,
		ContextTokens: fakeAgentCli.ContextTokens,
	}, nil
}

// ReadGhHostsFile returns the hosts.yml of the gh folder of the run, or "" when the run has no gh folder or file.
func ReadGhHostsFile(agentRunRequest *infra.AgentRunRequest) string {
	for _, environmentEntry := range agentRunRequest.AgentEnvironment {
		ghConfigFolderPath, found := strings.CutPrefix(environmentEntry, "GH_CONFIG_DIR=")
		if !found {
			continue
		}

		ghHostsFile, err := os.ReadFile(filepath.Join(ghConfigFolderPath, "hosts.yml"))
		if err != nil {
			return ""
		}

		return string(ghHostsFile)
	}

	return ""
}
