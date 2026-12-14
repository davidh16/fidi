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

// FakeLinearClient answers from its maps, with an empty project UUID or LinearProjectErr for a missing key.
type FakeLinearClient struct {
	ProjectUuidsByIssueUuid map[string]string
	ProjectsByReference     map[string]*infra.LinearProject
	LinearProjectErr        error
	postedActivitiesMutex   sync.Mutex
	postedActivities        []PostedLinearActivity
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

func (fakeLinearClient *FakeLinearClient) PostedActivities() []PostedLinearActivity {
	fakeLinearClient.postedActivitiesMutex.Lock()
	defer fakeLinearClient.postedActivitiesMutex.Unlock()

	return append([]PostedLinearActivity{}, fakeLinearClient.postedActivities...)
}
