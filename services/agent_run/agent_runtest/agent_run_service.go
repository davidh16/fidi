package agent_runtest

import (
	"context"
	"sync"

	"github.com/davidh16/fidi/infra"
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
	agentRunServicePackage "github.com/davidh16/fidi/services/agent_run"
)

// FakeAgentRunService records each started, blocked and stopped run, runs nothing, and lists no blocked run.
type FakeAgentRunService struct {
	// IssueAgentRunsStopping is called at each stop of the runs of an issue, when it is set.
	IssueAgentRunsStopping func(input *agentRunServicePackage.StopIssueAgentRunsInput)
	// AgentKindsWithIssueRun holds the agents that have a run on every issue.
	AgentKindsWithIssueRun map[agentSessionModel.AgentKindEnum]bool
	// UsageLimitedRunIsRetried is the answer to each retry of a run that waits for its usage limit.
	UsageLimitedRunIsRetried bool
	// IssueHasAgentRunErr fails each question about the runs of an issue.
	IssueHasAgentRunErr error
	recordedRunsMutex   sync.Mutex
	startedRuns         []agentRunServicePackage.StartAgentRunInput
	stoppedRuns         []agentRunServicePackage.StopAgentRunsInput
	stoppedIssueRuns    []agentRunServicePackage.StopIssueAgentRunsInput
	storedBlockedRuns   []agentRunServicePackage.StartAgentRunInput
	startedBlockedRuns  []agentRunServicePackage.StartBlockedAgentRunInput
}

func (fakeAgentRunService *FakeAgentRunService) StartAgentRun(ctx context.Context, input *agentRunServicePackage.StartAgentRunInput) error {
	fakeAgentRunService.recordedRunsMutex.Lock()
	defer fakeAgentRunService.recordedRunsMutex.Unlock()

	fakeAgentRunService.startedRuns = append(fakeAgentRunService.startedRuns, *input)

	return nil
}

func (fakeAgentRunService *FakeAgentRunService) StoreBlockedAgentRun(ctx context.Context, input *agentRunServicePackage.StartAgentRunInput) error {
	fakeAgentRunService.recordedRunsMutex.Lock()
	defer fakeAgentRunService.recordedRunsMutex.Unlock()

	fakeAgentRunService.storedBlockedRuns = append(fakeAgentRunService.storedBlockedRuns, *input)

	return nil
}

func (fakeAgentRunService *FakeAgentRunService) ListBlockedAgentRuns(ctx context.Context) ([]agentRunServicePackage.BlockedAgentRunOutput, error) {
	return []agentRunServicePackage.BlockedAgentRunOutput{}, nil
}

func (fakeAgentRunService *FakeAgentRunService) IssueHasAgentRun(ctx context.Context, input *agentRunServicePackage.IssueHasAgentRunInput) (bool, error) {
	if fakeAgentRunService.IssueHasAgentRunErr != nil {
		return false, fakeAgentRunService.IssueHasAgentRunErr
	}

	return fakeAgentRunService.AgentKindsWithIssueRun[input.AgentKind], nil
}

func (fakeAgentRunService *FakeAgentRunService) RetryUsageLimitedAgentRun(ctx context.Context, input *agentRunServicePackage.RetryUsageLimitedAgentRunInput) (bool, error) {
	return fakeAgentRunService.UsageLimitedRunIsRetried, nil
}

func (fakeAgentRunService *FakeAgentRunService) StartBlockedAgentRun(ctx context.Context, input *agentRunServicePackage.StartBlockedAgentRunInput) error {
	fakeAgentRunService.recordedRunsMutex.Lock()
	defer fakeAgentRunService.recordedRunsMutex.Unlock()

	fakeAgentRunService.startedBlockedRuns = append(fakeAgentRunService.startedBlockedRuns, *input)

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

func (fakeAgentRunService *FakeAgentRunService) StoredBlockedRuns() []agentRunServicePackage.StartAgentRunInput {
	fakeAgentRunService.recordedRunsMutex.Lock()
	defer fakeAgentRunService.recordedRunsMutex.Unlock()

	return append([]agentRunServicePackage.StartAgentRunInput{}, fakeAgentRunService.storedBlockedRuns...)
}

func (fakeAgentRunService *FakeAgentRunService) StartedBlockedRuns() []agentRunServicePackage.StartBlockedAgentRunInput {
	fakeAgentRunService.recordedRunsMutex.Lock()
	defer fakeAgentRunService.recordedRunsMutex.Unlock()

	return append([]agentRunServicePackage.StartBlockedAgentRunInput{}, fakeAgentRunService.startedBlockedRuns...)
}
