package infra

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const LinearApiBaseUrl = "https://api.linear.app"

const linearRequestTimeout = 3 * time.Second

// The bridge asks for a new token this long before the old one expires.
const linearAccessTokenRenewalMargin = time.Hour

const linearClientCredentialsScope = "read,write,app:assignable,app:mentionable"

// ErrLinearAppNotSetUp is the error of every Linear call while no Linear app is set up.
var ErrLinearAppNotSetUp = errors.New("no Linear app is set up: set up the Linear app of Claude or Codex first")

var ErrLinearWorkflowStateNotFound = errors.New("the team of the Linear issue has no matching workflow state")

type LinearAgentActivityTypeEnum string

const (
	ThoughtLinearAgentActivityTypeEnum  LinearAgentActivityTypeEnum = "thought"
	ResponseLinearAgentActivityTypeEnum LinearAgentActivityTypeEnum = "response"
	ErrorLinearAgentActivityTypeEnum    LinearAgentActivityTypeEnum = "error"
	ActionLinearAgentActivityTypeEnum   LinearAgentActivityTypeEnum = "action"
	// ElicitationLinearAgentActivityTypeEnum asks the person a question, and Linear shows that the session waits for an answer.
	ElicitationLinearAgentActivityTypeEnum LinearAgentActivityTypeEnum = "elicitation"
)

type LinearClientInterface interface {
	GetIssueProjectUuid(ctx context.Context, linearIssueUuid string) (string, error)
	GetProject(ctx context.Context, linearProjectReference string) (*LinearProject, error)
	CreateAgentActivity(ctx context.Context, linearAgentSessionUuid string, activityContent *LinearAgentActivityContent) error
	MoveIssueToCompletedState(ctx context.Context, linearIssueUuid string) error
	MoveIssueToNamedState(ctx context.Context, linearIssueUuid string, stateName string) error
	ListBlockingIssues(ctx context.Context, linearIssueUuid string) ([]LinearBlockingIssue, error)
	IssueHasAssigneeOrDelegate(ctx context.Context, linearIssueUuid string) (bool, error)
	DelegateIssueToApp(ctx context.Context, linearIssueUuid string) error
}

// LinearAgentActivityContent is one message in a Linear agent session, with Action and Parameter for an "action" and Body for the other types.
type LinearAgentActivityContent struct {
	Type      LinearAgentActivityTypeEnum `json:"type"`
	Body      string                      `json:"body,omitempty"`
	Action    string                      `json:"action,omitempty"`
	Parameter string                      `json:"parameter,omitempty"`
}

type LinearProject struct {
	Uuid string
	Name string
}

// LinearBlockingIssue is an issue that blocks another issue, with the type of its workflow state, such as "started" or "completed".
type LinearBlockingIssue struct {
	Identifier string
	StateType  string
}

type linearAccessTokenResponse struct {
	AccessToken      string `json:"access_token"`
	ExpiresInSeconds int64  `json:"expires_in"`
}

type linearGraphqlRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

type linearGraphqlResponse struct {
	Data   json.RawMessage      `json:"data"`
	Errors []linearGraphqlError `json:"errors"`
}

type linearGraphqlError struct {
	Message string `json:"message"`
}

type linearIssueProjectData struct {
	Issue struct {
		Project *struct {
			Id string `json:"id"`
		} `json:"project"`
	} `json:"issue"`
}

type linearProjectData struct {
	Project struct {
		Id   string `json:"id"`
		Name string `json:"name"`
	} `json:"project"`
}

type linearAgentActivityCreateData struct {
	AgentActivityCreate struct {
		Success bool `json:"success"`
	} `json:"agentActivityCreate"`
}

type linearIssueTeamStatesData struct {
	Issue struct {
		Team struct {
			States struct {
				Nodes []linearWorkflowState `json:"nodes"`
			} `json:"states"`
		} `json:"team"`
	} `json:"issue"`
}

type linearWorkflowState struct {
	Id       string  `json:"id"`
	Name     string  `json:"name"`
	Type     string  `json:"type"`
	Position float64 `json:"position"`
}

type linearIssueUpdateData struct {
	IssueUpdate struct {
		Success bool `json:"success"`
	} `json:"issueUpdate"`
}

type linearIssueInverseRelationsData struct {
	Issue struct {
		InverseRelations struct {
			Nodes []linearIssueRelation `json:"nodes"`
		} `json:"inverseRelations"`
	} `json:"issue"`
}

// linearIssueRelation has the source issue in Issue, which blocks the target issue when Type is "blocks".
type linearIssueRelation struct {
	Type  string `json:"type"`
	Issue struct {
		Identifier string `json:"identifier"`
		State      struct {
			Type string `json:"type"`
		} `json:"state"`
	} `json:"issue"`
}

type linearIssueAssigneeAndDelegateData struct {
	Issue struct {
		Assignee *linearUser `json:"assignee"`
		Delegate *linearUser `json:"delegate"`
	} `json:"issue"`
}

type linearViewerData struct {
	Viewer linearUser `json:"viewer"`
}

// linearUser is a person or an app of the Linear workspace.
type linearUser struct {
	Id string `json:"id"`
}

type LinearClient struct {
	httpClient           *http.Client
	apiBaseUrl           string
	clientId             string
	clientSecret         string
	accessTokenMutex     sync.Mutex
	accessToken          string
	accessTokenExpiresAt time.Time
}

// NewLinearClient authenticates as one Linear agent app with the client_credentials grant.
func NewLinearClient(apiBaseUrl string, clientId string, clientSecret string) *LinearClient {
	return &LinearClient{
		httpClient: &http.Client{
			Timeout: linearRequestTimeout,
		},
		apiBaseUrl:   strings.TrimRight(apiBaseUrl, "/"),
		clientId:     clientId,
		clientSecret: clientSecret,
	}
}

// GetIssueProjectUuid returns an empty UUID when the issue is in no project.
func (linearClient *LinearClient) GetIssueProjectUuid(ctx context.Context, linearIssueUuid string) (string, error) {
	var issueProjectData linearIssueProjectData

	err := linearClient.queryGraphql(
		ctx,
		`query IssueProject($issueId: String!) { issue(id: $issueId) { project { id } } }`,
		map[string]any{"issueId": linearIssueUuid},
		&issueProjectData,
	)
	if err != nil {
		return "", fmt.Errorf("get the project of Linear issue %s: %w", linearIssueUuid, err)
	}

	if issueProjectData.Issue.Project == nil {
		return "", nil
	}

	return issueProjectData.Issue.Project.Id, nil
}

// GetProject finds a project by its UUID or URL slug.
func (linearClient *LinearClient) GetProject(ctx context.Context, linearProjectReference string) (*LinearProject, error) {
	var projectData linearProjectData

	err := linearClient.queryGraphql(
		ctx,
		`query Project($projectId: String!) { project(id: $projectId) { id name } }`,
		map[string]any{"projectId": linearProjectReference},
		&projectData,
	)
	if err != nil {
		return nil, fmt.Errorf("get Linear project %s: %w", linearProjectReference, err)
	}

	return &LinearProject{
		Uuid: projectData.Project.Id,
		Name: projectData.Project.Name,
	}, nil
}

// CreateAgentActivity posts one message into a Linear agent session, as the app of this client.
func (linearClient *LinearClient) CreateAgentActivity(ctx context.Context, linearAgentSessionUuid string, activityContent *LinearAgentActivityContent) error {
	var agentActivityCreateData linearAgentActivityCreateData

	err := linearClient.queryGraphql(
		ctx,
		`mutation AgentActivityCreate($input: AgentActivityCreateInput!) { agentActivityCreate(input: $input) { success } }`,
		map[string]any{
			"input": map[string]any{
				"agentSessionId": linearAgentSessionUuid,
				"content":        activityContent,
			},
		},
		&agentActivityCreateData,
	)
	if err != nil {
		return fmt.Errorf("create an activity in Linear agent session %s: %w", linearAgentSessionUuid, err)
	}

	if !agentActivityCreateData.AgentActivityCreate.Success {
		return fmt.Errorf("Linear did not create the activity in agent session %s", linearAgentSessionUuid)
	}

	return nil
}

// MoveIssueToCompletedState moves the issue to the first workflow state of type "completed" of its team, by position.
func (linearClient *LinearClient) MoveIssueToCompletedState(ctx context.Context, linearIssueUuid string) error {
	err := linearClient.moveIssueToFirstMatchingTeamState(ctx, linearIssueUuid, func(teamState linearWorkflowState) bool {
		return teamState.Type == "completed"
	})
	if err != nil {
		return fmt.Errorf("move Linear issue %s to the completed state: %w", linearIssueUuid, err)
	}

	return nil
}

// MoveIssueToNamedState moves the issue to the workflow state of its team with stateName in any case, and to the first one by position when several match.
func (linearClient *LinearClient) MoveIssueToNamedState(ctx context.Context, linearIssueUuid string, stateName string) error {
	err := linearClient.moveIssueToFirstMatchingTeamState(ctx, linearIssueUuid, func(teamState linearWorkflowState) bool {
		return strings.EqualFold(teamState.Name, stateName)
	})
	if err != nil {
		return fmt.Errorf("move Linear issue %s to the state %q: %w", linearIssueUuid, stateName, err)
	}

	return nil
}

// ListBlockingIssues returns the issues that block the issue: the source issues of its inverse relations of type "blocks".
func (linearClient *LinearClient) ListBlockingIssues(ctx context.Context, linearIssueUuid string) ([]LinearBlockingIssue, error) {
	var issueInverseRelationsData linearIssueInverseRelationsData

	err := linearClient.queryGraphql(
		ctx,
		`query IssueInverseRelations($issueId: String!) { issue(id: $issueId) { inverseRelations(first: 250) { nodes { type issue { identifier state { type } } } } } }`,
		map[string]any{"issueId": linearIssueUuid},
		&issueInverseRelationsData,
	)
	if err != nil {
		return nil, fmt.Errorf("get the blocking issues of Linear issue %s: %w", linearIssueUuid, err)
	}

	blockingIssues := []LinearBlockingIssue{}

	for _, inverseRelation := range issueInverseRelationsData.Issue.InverseRelations.Nodes {
		if inverseRelation.Type != "blocks" {
			continue
		}

		blockingIssues = append(blockingIssues, LinearBlockingIssue{
			Identifier: inverseRelation.Issue.Identifier,
			StateType:  inverseRelation.Issue.State.Type,
		})
	}

	return blockingIssues, nil
}

// IssueHasAssigneeOrDelegate returns true when a person is the assignee of the issue, or an agent app is its delegate.
func (linearClient *LinearClient) IssueHasAssigneeOrDelegate(ctx context.Context, linearIssueUuid string) (bool, error) {
	var issueAssigneeAndDelegateData linearIssueAssigneeAndDelegateData

	err := linearClient.queryGraphql(
		ctx,
		`query IssueAssigneeAndDelegate($issueId: String!) { issue(id: $issueId) { assignee { id } delegate { id } } }`,
		map[string]any{"issueId": linearIssueUuid},
		&issueAssigneeAndDelegateData,
	)
	if err != nil {
		return false, fmt.Errorf("get the assignee and the delegate of Linear issue %s: %w", linearIssueUuid, err)
	}

	return issueAssigneeAndDelegateData.Issue.Assignee != nil || issueAssigneeAndDelegateData.Issue.Delegate != nil, nil
}

// DelegateIssueToApp makes the app of this client the delegate of the issue.
func (linearClient *LinearClient) DelegateIssueToApp(ctx context.Context, linearIssueUuid string) error {
	var viewerData linearViewerData

	err := linearClient.queryGraphql(ctx, `query Viewer { viewer { id } }`, map[string]any{}, &viewerData)
	if err != nil {
		return fmt.Errorf("get the Linear user of the app: %w", err)
	}

	err = linearClient.updateIssue(ctx, linearIssueUuid, map[string]any{
		"delegateId": viewerData.Viewer.Id,
	})
	if err != nil {
		return fmt.Errorf("delegate Linear issue %s to the app: %w", linearIssueUuid, err)
	}

	return nil
}

// moveIssueToFirstMatchingTeamState moves the issue to the first team state by position that stateMatches accepts.
func (linearClient *LinearClient) moveIssueToFirstMatchingTeamState(ctx context.Context, linearIssueUuid string, stateMatches func(teamState linearWorkflowState) bool) error {
	var issueTeamStatesData linearIssueTeamStatesData

	err := linearClient.queryGraphql(
		ctx,
		`query IssueTeamStates($issueId: String!) { issue(id: $issueId) { team { states(first: 250) { nodes { id name type position } } } } }`,
		map[string]any{"issueId": linearIssueUuid},
		&issueTeamStatesData,
	)
	if err != nil {
		return fmt.Errorf("get the workflow states of the team: %w", err)
	}

	matchingStates := slices.DeleteFunc(issueTeamStatesData.Issue.Team.States.Nodes, func(teamState linearWorkflowState) bool {
		return !stateMatches(teamState)
	})

	if len(matchingStates) == 0 {
		return ErrLinearWorkflowStateNotFound
	}

	firstMatchingState := slices.MinFunc(matchingStates, func(firstState linearWorkflowState, secondState linearWorkflowState) int {
		return cmp.Compare(firstState.Position, secondState.Position)
	})

	err = linearClient.updateIssue(ctx, linearIssueUuid, map[string]any{
		"stateId": firstMatchingState.Id,
	})
	if err != nil {
		return fmt.Errorf("update the issue to state %s: %w", firstMatchingState.Id, err)
	}

	return nil
}

// updateIssue changes the fields of the issue that issueUpdateInput holds, by their names in Linear's IssueUpdateInput.
func (linearClient *LinearClient) updateIssue(ctx context.Context, linearIssueUuid string, issueUpdateInput map[string]any) error {
	var issueUpdateData linearIssueUpdateData

	err := linearClient.queryGraphql(
		ctx,
		`mutation IssueUpdate($issueId: String!, $input: IssueUpdateInput!) { issueUpdate(id: $issueId, input: $input) { success } }`,
		map[string]any{
			"issueId": linearIssueUuid,
			"input":   issueUpdateInput,
		},
		&issueUpdateData,
	)
	if err != nil {
		return err
	}

	if !issueUpdateData.IssueUpdate.Success {
		return errors.New("Linear did not update the issue")
	}

	return nil
}

// queryGraphql sends one GraphQL query with a valid access token and decodes its data into responseData.
func (linearClient *LinearClient) queryGraphql(ctx context.Context, query string, variables map[string]any, responseData any) error {
	accessToken, err := linearClient.getAccessToken(ctx)
	if err != nil {
		return err
	}

	requestBody, err := json.Marshal(linearGraphqlRequest{
		Query:     query,
		Variables: variables,
	})
	if err != nil {
		return fmt.Errorf("encode the Linear GraphQL request: %w", err)
	}

	graphqlHttpResponse, err := sendApiRequest(ctx, linearClient.httpClient, apiRequest{
		method:     http.MethodPost,
		requestUrl: linearClient.apiBaseUrl + "/graphql",
		headers: map[string]string{
			"Content-Type":  "application/json",
			"Authorization": "Bearer " + accessToken,
		},
		requestBody: bytes.NewReader(requestBody),
	})
	if err != nil {
		return fmt.Errorf("send the Linear GraphQL request: %w", err)
	}

	if graphqlHttpResponse.statusCode == http.StatusUnauthorized {
		linearClient.accessTokenMutex.Lock()
		linearClient.accessTokenExpiresAt = time.Time{}
		linearClient.accessTokenMutex.Unlock()
	}

	var graphqlResponse linearGraphqlResponse
	if err := json.Unmarshal(graphqlHttpResponse.body, &graphqlResponse); err != nil {
		return fmt.Errorf("decode the Linear GraphQL response with status %d: %w", graphqlHttpResponse.statusCode, err)
	}

	if len(graphqlResponse.Errors) > 0 {
		return fmt.Errorf("Linear GraphQL error with status %d: %s", graphqlHttpResponse.statusCode, graphqlResponse.Errors[0].Message)
	}

	if graphqlHttpResponse.statusCode != http.StatusOK {
		return fmt.Errorf("Linear GraphQL request failed with status %d", graphqlHttpResponse.statusCode)
	}

	return json.Unmarshal(graphqlResponse.Data, responseData)
}

// getAccessToken returns the stored token, or requests a new one with the client_credentials grant when it expires soon.
func (linearClient *LinearClient) getAccessToken(ctx context.Context) (string, error) {
	linearClient.accessTokenMutex.Lock()
	defer linearClient.accessTokenMutex.Unlock()

	if time.Now().Before(linearClient.accessTokenExpiresAt.Add(-linearAccessTokenRenewalMargin)) {
		return linearClient.accessToken, nil
	}

	tokenForm := url.Values{
		"grant_type":    {"client_credentials"},
		"scope":         {linearClientCredentialsScope},
		"client_id":     {linearClient.clientId},
		"client_secret": {linearClient.clientSecret},
	}

	tokenResponse, err := sendApiRequest(ctx, linearClient.httpClient, apiRequest{
		method:     http.MethodPost,
		requestUrl: linearClient.apiBaseUrl + "/oauth/token",
		headers: map[string]string{
			"Content-Type": "application/x-www-form-urlencoded",
		},
		requestBody: strings.NewReader(tokenForm.Encode()),
	})
	if err != nil {
		return "", fmt.Errorf("send the Linear token request: %w", err)
	}

	if tokenResponse.statusCode != http.StatusOK {
		return "", fmt.Errorf("Linear refused the token request with status %d: %s", tokenResponse.statusCode, tokenResponse.body)
	}

	var accessTokenResponse linearAccessTokenResponse
	if err := json.Unmarshal(tokenResponse.body, &accessTokenResponse); err != nil {
		return "", fmt.Errorf("decode the Linear token response: %w", err)
	}

	linearClient.accessToken = accessTokenResponse.AccessToken
	linearClient.accessTokenExpiresAt = time.Now().Add(time.Duration(accessTokenResponse.ExpiresInSeconds) * time.Second)

	return linearClient.accessToken, nil
}

// missingLinearClient stands in for the Linear read client while no Linear app is set up.
type missingLinearClient struct{}

func (missingLinearClient missingLinearClient) GetIssueProjectUuid(ctx context.Context, linearIssueUuid string) (string, error) {
	return "", ErrLinearAppNotSetUp
}

func (missingLinearClient missingLinearClient) GetProject(ctx context.Context, linearProjectReference string) (*LinearProject, error) {
	return nil, ErrLinearAppNotSetUp
}

func (missingLinearClient missingLinearClient) CreateAgentActivity(ctx context.Context, linearAgentSessionUuid string, activityContent *LinearAgentActivityContent) error {
	return ErrLinearAppNotSetUp
}

func (missingLinearClient missingLinearClient) MoveIssueToCompletedState(ctx context.Context, linearIssueUuid string) error {
	return ErrLinearAppNotSetUp
}

func (missingLinearClient missingLinearClient) MoveIssueToNamedState(ctx context.Context, linearIssueUuid string, stateName string) error {
	return ErrLinearAppNotSetUp
}

func (missingLinearClient missingLinearClient) ListBlockingIssues(ctx context.Context, linearIssueUuid string) ([]LinearBlockingIssue, error) {
	return nil, ErrLinearAppNotSetUp
}

func (missingLinearClient missingLinearClient) IssueHasAssigneeOrDelegate(ctx context.Context, linearIssueUuid string) (bool, error) {
	return false, ErrLinearAppNotSetUp
}

func (missingLinearClient missingLinearClient) DelegateIssueToApp(ctx context.Context, linearIssueUuid string) error {
	return ErrLinearAppNotSetUp
}
