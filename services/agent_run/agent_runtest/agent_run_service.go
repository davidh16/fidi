package agent_runtest

import (
	"context"
	"sync"

	"github.com/davidh16/fidi/infra"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	agentRunServicePackage "github.com/davidh16/fidi/services/agent_run"
)

// FakeAgentRunService records each started and stopped run and runs nothing.
type FakeAgentRunService struct {
	// IssueAgentRunsStopping is called at each stop of the runs of an issue, when it is set.
	IssueAgentRunsStopping func(input *agentRunServicePackage.StopIssueAgentRunsInput)
	recordedRunsMutex      sync.Mutex
	startedRuns            []agentRunServicePackage.StartAgentRunInput
	stoppedRuns            []agentRunServicePackage.StopAgentRunsInput
	stoppedIssueRuns       []agentRunServicePackage.StopIssueAgentRunsInput
}

func (fakeAgentRunService *FakeAgentRunService) StartAgentRun(ctx context.Context, input *agentRunServicePackage.StartAgentRunInput) error {
	fakeAgentRunService.recordedRunsMutex.Lock()
	defer fakeAgentRunService.recordedRunsMutex.Unlock()

	fakeAgentRunService.startedRuns = append(fakeAgentRunService.startedRuns, *input)

	return nil
}

func (fakeAgentRunService *FakeAgentRunService) StopAgentRuns(ctx context.Context, input *agentRunServicePackage.StopAgentRunsInput) error {
	fakeAgentRunService.recordedRunsMutex.Lock()
	defer fakeAgentRunService.recordedRunsMutex.Unlock()

	fakeAgentRunService.stoppedRuns = append(fakeAgentRunService.stoppedRuns, *input)

	return nil
}

func (fakeAgentRunService *FakeAgentRunService) StopIssueAgentRuns(ctx context.Context, input *agentRunServicePackage.StopIssueAgentRunsInput) error {
	if fakeAgentRunService.IssueAgentRunsStopping != nil {
		fakeAgentRunService.IssueAgentRunsStopping(input)
	}

	fakeAgentRunService.recordedRunsMutex.Lock()
	defer fakeAgentRunService.recordedRunsMutex.Unlock()

	fakeAgentRunService.stoppedIssueRuns = append(fakeAgentRunService.stoppedIssueRuns, *input)

	return nil
}

func (fakeAgentRunService *FakeAgentRunService) HandOverIssue(ctx context.Context, input *agentRunServicePackage.HandOverIssueInput) (string, error) {
	return "", nil
}

func (fakeAgentRunService *FakeAgentRunService) ContinuePendingAgentRuns(ctx context.Context) error {
	return nil
}

func (fakeAgentRunService *FakeAgentRunService) WaitForAgentRuns(ctx context.Context) error {
	return nil
}

func (fakeAgentRunService *FakeAgentRunService) ListAgentRunStatuses(ctx context.Context) ([]agentRunServicePackage.AgentRunStatus, error) {
	return nil, nil
}

func (fakeAgentRunService *FakeAgentRunService) GetLatestAgentUsages(ctx context.Context) map[agentSessionModel.AgentKindEnum]infra.AgentUsage {
	return nil
}

func (fakeAgentRunService *FakeAgentRunService) GetContextHandoffTokens(ctx context.Context) map[agentSessionModel.AgentKindEnum]int {
	return nil
}

func (fakeAgentRunService *FakeAgentRunService) SaveContextHandoffTokens(ctx context.Context, input *agentRunServicePackage.SaveContextHandoffTokensInput) (int, error) {
	return 0, nil
}

func (fakeAgentRunService *FakeAgentRunService) StartedRuns() []agentRunServicePackage.StartAgentRunInput {
	fakeAgentRunService.recordedRunsMutex.Lock()
	defer fakeAgentRunService.recordedRunsMutex.Unlock()

	return append([]agentRunServicePackage.StartAgentRunInput{}, fakeAgentRunService.startedRuns...)
}

func (fakeAgentRunService *FakeAgentRunService) StoppedRuns() []agentRunServicePackage.StopAgentRunsInput {
	fakeAgentRunService.recordedRunsMutex.Lock()
	defer fakeAgentRunService.recordedRunsMutex.Unlock()

	return append([]agentRunServicePackage.StopAgentRunsInput{}, fakeAgentRunService.stoppedRuns...)
}

func (fakeAgentRunService *FakeAgentRunService) StoppedIssueRuns() []agentRunServicePackage.StopIssueAgentRunsInput {
	fakeAgentRunService.recordedRunsMutex.Lock()
	defer fakeAgentRunService.recordedRunsMutex.Unlock()

	return append([]agentRunServicePackage.StopIssueAgentRunsInput{}, fakeAgentRunService.stoppedIssueRuns...)
}
