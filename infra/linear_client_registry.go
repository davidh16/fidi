package infra

import (
	"context"
	"fmt"
	"os"
	"strings"

	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
)

// The agents whose Linear apps the registry reads from the settings, in the order that picks the read client.
var linearAppAgentKinds = []agentSessionModel.AgentKindEnum{
	agentSessionModel.ClaudeAgentKindEnum,
	agentSessionModel.CodexAgentKindEnum,
}

type LinearClientRegistryInterface interface {
	CreateAgentActivity(ctx context.Context, agentKind agentSessionModel.AgentKindEnum, linearAgentSessionUuid string, activityContent *LinearAgentActivityContent) error
	MoveIssueToCompletedState(ctx context.Context, agentKind agentSessionModel.AgentKindEnum, linearIssueUuid string) error
	MoveIssueToNamedState(ctx context.Context, agentKind agentSessionModel.AgentKindEnum, linearIssueUuid string, stateName string) error
	ListBlockingIssues(ctx context.Context, agentKind agentSessionModel.AgentKindEnum, linearIssueUuid string) ([]LinearBlockingIssue, error)
	IssueHasAssigneeOrDelegate(ctx context.Context, agentKind agentSessionModel.AgentKindEnum, linearIssueUuid string) (bool, error)
	DelegateIssueToApp(ctx context.Context, agentKind agentSessionModel.AgentKindEnum, linearIssueUuid string) error
}

type LinearClientRegistry struct {
	linearClientsByAgentKind map[agentSessionModel.AgentKindEnum]LinearClientInterface
}

func NewLinearClientRegistry(linearClientsByAgentKind map[agentSessionModel.AgentKindEnum]LinearClientInterface) *LinearClientRegistry {
	return &LinearClientRegistry{
		linearClientsByAgentKind: linearClientsByAgentKind,
	}
}

// NewLinearClientRegistryFromSettings reads LINEAR_<AGENT>_CLIENT_ID and LINEAR_<AGENT>_CLIENT_SECRET of each agent.
func NewLinearClientRegistryFromSettings() *LinearClientRegistry {
	linearClientsByAgentKind := map[agentSessionModel.AgentKindEnum]LinearClientInterface{}

	for _, agentKind := range linearAppAgentKinds {
		linearAppSettingPrefix := "LINEAR_" + strings.ToUpper(string(agentKind)) + "_"
		clientId := os.Getenv(linearAppSettingPrefix + "CLIENT_ID")
		clientSecret := os.Getenv(linearAppSettingPrefix + "CLIENT_SECRET")

		if clientId != "" && clientSecret != "" {
			linearClientsByAgentKind[agentKind] = NewLinearClient(LinearApiBaseUrl, clientId, clientSecret)
		}
	}

	return NewLinearClientRegistry(linearClientsByAgentKind)
}

// LinearReadClient returns the client of the first agent with a Linear app.
func (linearClientRegistry *LinearClientRegistry) LinearReadClient() LinearClientInterface {
	for _, agentKind := range linearAppAgentKinds {
		if agentLinearClient, found := linearClientRegistry.linearClientsByAgentKind[agentKind]; found {
			return agentLinearClient
		}
	}

	return missingLinearClient{}
}

// CreateAgentActivity posts one message into a Linear agent session, as the app of agentKind.
func (linearClientRegistry *LinearClientRegistry) CreateAgentActivity(
	ctx context.Context,
	agentKind agentSessionModel.AgentKindEnum,
	linearAgentSessionUuid string,
	activityContent *LinearAgentActivityContent,
) error {
	agentLinearClient, found := linearClientRegistry.linearClientsByAgentKind[agentKind]
	if !found {
		return fmt.Errorf("the Linear app of agent %q has no client ID and secret", agentKind)
	}

	return agentLinearClient.CreateAgentActivity(ctx, linearAgentSessionUuid, activityContent)
}

// MoveIssueToCompletedState moves the issue to the completed state of its team, as the app of agentKind.
func (linearClientRegistry *LinearClientRegistry) MoveIssueToCompletedState(ctx context.Context, agentKind agentSessionModel.AgentKindEnum, linearIssueUuid string) error {
	agentLinearClient, found := linearClientRegistry.linearClientsByAgentKind[agentKind]
	if !found {
		return fmt.Errorf("the Linear app of agent %q has no client ID and secret", agentKind)
	}

	return agentLinearClient.MoveIssueToCompletedState(ctx, linearIssueUuid)
}

// MoveIssueToNamedState moves the issue to the state of its team with stateName in any case, as the app of agentKind.
func (linearClientRegistry *LinearClientRegistry) MoveIssueToNamedState(ctx context.Context, agentKind agentSessionModel.AgentKindEnum, linearIssueUuid string, stateName string) error {
	agentLinearClient, found := linearClientRegistry.linearClientsByAgentKind[agentKind]
	if !found {
		return fmt.Errorf("the Linear app of agent %q has no client ID and secret", agentKind)
	}

	return agentLinearClient.MoveIssueToNamedState(ctx, linearIssueUuid, stateName)
}

// ListBlockingIssues returns the issues that block the issue, as the app of agentKind.
func (linearClientRegistry *LinearClientRegistry) ListBlockingIssues(ctx context.Context, agentKind agentSessionModel.AgentKindEnum, linearIssueUuid string) ([]LinearBlockingIssue, error) {
	agentLinearClient, found := linearClientRegistry.linearClientsByAgentKind[agentKind]
	if !found {
		return nil, fmt.Errorf("the Linear app of agent %q has no client ID and secret", agentKind)
	}

	return agentLinearClient.ListBlockingIssues(ctx, linearIssueUuid)
}

// IssueHasAssigneeOrDelegate reads the assignee and the delegate of the issue, as the app of agentKind.
func (linearClientRegistry *LinearClientRegistry) IssueHasAssigneeOrDelegate(ctx context.Context, agentKind agentSessionModel.AgentKindEnum, linearIssueUuid string) (bool, error) {
	agentLinearClient, found := linearClientRegistry.linearClientsByAgentKind[agentKind]
	if !found {
		return false, fmt.Errorf("the Linear app of agent %q has no client ID and secret", agentKind)
	}

	return agentLinearClient.IssueHasAssigneeOrDelegate(ctx, linearIssueUuid)
}

// DelegateIssueToApp makes the app of agentKind the delegate of the issue.
func (linearClientRegistry *LinearClientRegistry) DelegateIssueToApp(ctx context.Context, agentKind agentSessionModel.AgentKindEnum, linearIssueUuid string) error {
	agentLinearClient, found := linearClientRegistry.linearClientsByAgentKind[agentKind]
	if !found {
		return fmt.Errorf("the Linear app of agent %q has no client ID and secret", agentKind)
	}

	return agentLinearClient.DelegateIssueToApp(ctx, linearIssueUuid)
}
