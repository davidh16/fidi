package infratest

import (
	"context"
	"sync"

	"github.com/davidh16/fidi/infra"
)

type PostedLinearActivity struct {
	LinearAgentSessionUuid string
	ActivityContent        infra.LinearAgentActivityContent
}

type NamedStateMove struct {
	LinearIssueUuid string
	StateName       string
}

// FakeLinearClient answers from its maps, with an empty project UUID or LinearProjectErr for a missing key.
type FakeLinearClient struct {
	ProjectUuidsByIssueUuid map[string]string
	ProjectsByReference     map[string]*infra.LinearProject
	LinearProjectErr        error
	// CompletedStateErr fails each move of an issue to the completed state.
	CompletedStateErr error
	// NamedStateErr fails each move of an issue to a named state.
	NamedStateErr                  error
	postedActivitiesMutex          sync.Mutex
	postedActivities               []PostedLinearActivity
	completedLinearIssueUuidsMutex sync.Mutex
	completedLinearIssueUuids      []string
	namedStateMovesMutex           sync.Mutex
	namedStateMoves                []NamedStateMove
}

func (fakeLinearClient *FakeLinearClient) GetIssueProjectUuid(ctx context.Context, linearIssueUuid string) (string, error) {
	return fakeLinearClient.ProjectUuidsByIssueUuid[linearIssueUuid], nil
}

func (fakeLinearClient *FakeLinearClient) GetProject(ctx context.Context, linearProjectReference string) (*infra.LinearProject, error) {
	linearProject, found := fakeLinearClient.ProjectsByReference[linearProjectReference]
	if !found {
		return nil, fakeLinearClient.LinearProjectErr
	}

	return linearProject, nil
}

func (fakeLinearClient *FakeLinearClient) CreateAgentActivity(ctx context.Context, linearAgentSessionUuid string, activityContent *infra.LinearAgentActivityContent) error {
	fakeLinearClient.postedActivitiesMutex.Lock()
	defer fakeLinearClient.postedActivitiesMutex.Unlock()

	fakeLinearClient.postedActivities = append(fakeLinearClient.postedActivities, PostedLinearActivity{
		LinearAgentSessionUuid: linearAgentSessionUuid,
		ActivityContent:        *activityContent,
	})

	return nil
}

func (fakeLinearClient *FakeLinearClient) MoveIssueToCompletedState(ctx context.Context, linearIssueUuid string) error {
	if fakeLinearClient.CompletedStateErr != nil {
		return fakeLinearClient.CompletedStateErr
	}

	fakeLinearClient.completedLinearIssueUuidsMutex.Lock()
	defer fakeLinearClient.completedLinearIssueUuidsMutex.Unlock()

	fakeLinearClient.completedLinearIssueUuids = append(fakeLinearClient.completedLinearIssueUuids, linearIssueUuid)

	return nil
}

func (fakeLinearClient *FakeLinearClient) MoveIssueToNamedState(ctx context.Context, linearIssueUuid string, stateName string) error {
	if fakeLinearClient.NamedStateErr != nil {
		return fakeLinearClient.NamedStateErr
	}

	fakeLinearClient.namedStateMovesMutex.Lock()
	defer fakeLinearClient.namedStateMovesMutex.Unlock()

	fakeLinearClient.namedStateMoves = append(fakeLinearClient.namedStateMoves, NamedStateMove{
		LinearIssueUuid: linearIssueUuid,
		StateName:       stateName,
	})

	return nil
}

func (fakeLinearClient *FakeLinearClient) PostedActivities() []PostedLinearActivity {
	fakeLinearClient.postedActivitiesMutex.Lock()
	defer fakeLinearClient.postedActivitiesMutex.Unlock()

	return append([]PostedLinearActivity{}, fakeLinearClient.postedActivities...)
}

func (fakeLinearClient *FakeLinearClient) CompletedLinearIssueUuids() []string {
	fakeLinearClient.completedLinearIssueUuidsMutex.Lock()
	defer fakeLinearClient.completedLinearIssueUuidsMutex.Unlock()

	return append([]string{}, fakeLinearClient.completedLinearIssueUuids...)
}

func (fakeLinearClient *FakeLinearClient) NamedStateMoves() []NamedStateMove {
	fakeLinearClient.namedStateMovesMutex.Lock()
	defer fakeLinearClient.namedStateMovesMutex.Unlock()

	return append([]NamedStateMove{}, fakeLinearClient.namedStateMoves...)
}
