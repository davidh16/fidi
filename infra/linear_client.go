package infra

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const LinearAPIBaseURL = "https://api.linear.app"

const linearRequestTimeout = 3 * time.Second

// The bridge asks for a new token this long before the old one expires.
const linearAccessTokenRenewalMargin = time.Hour

const linearClientCredentialsScope = "read,write,app:assignable,app:mentionable"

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
}

// LinearAgentActivityContent is the content of one message in a Linear agent session.
// An "action" uses Action and Parameter. All other types use Body.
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

type linearAccessTokenResponse struct {
	AccessToken      string `json:"access_token"`
	ExpiresInSeconds int64  `json:"expires_in"`
}

type linearGraphQLRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

type linearGraphQLResponse struct {
	Data   json.RawMessage      `json:"data"`
	Errors []linearGraphQLError `json:"errors"`
}

type linearGraphQLError struct {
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

type LinearClient struct {
	httpClient           *http.Client
	apiBaseURL           string
	clientID             string
	clientSecret         string
	accessTokenMutex     sync.Mutex
	accessToken          string
	accessTokenExpiresAt time.Time
}

// NewLinearClient authenticates as one Linear agent app with the client_credentials grant.
func NewLinearClient(apiBaseURL string, clientID string, clientSecret string) *LinearClient {
	return &LinearClient{
		httpClient: &http.Client{
			Timeout: linearRequestTimeout,
		},
		apiBaseURL:   strings.TrimRight(apiBaseURL, "/"),
		clientID:     clientID,
		clientSecret: clientSecret,
	}
}

// GetIssueProjectUuid returns an empty UUID when the issue is in no project.
func (linearClient *LinearClient) GetIssueProjectUuid(ctx context.Context, linearIssueUuid string) (string, error) {
	var issueProjectData linearIssueProjectData

	err := linearClient.queryGraphQL(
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

	err := linearClient.queryGraphQL(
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

	err := linearClient.queryGraphQL(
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

// queryGraphQL sends one GraphQL query with a valid access token and decodes its data into responseData.
func (linearClient *LinearClient) queryGraphQL(ctx context.Context, query string, variables map[string]any, responseData any) error {
	accessToken, err := linearClient.getAccessToken(ctx)
	if err != nil {
		return err
	}

	requestBody, err := json.Marshal(linearGraphQLRequest{
		Query:     query,
		Variables: variables,
	})
	if err != nil {
		return fmt.Errorf("encode the Linear GraphQL request: %w", err)
	}

	graphQLRequest, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		linearClient.apiBaseURL+"/graphql",
		bytes.NewReader(requestBody),
	)
	if err != nil {
		return fmt.Errorf("create the Linear GraphQL request: %w", err)
	}

	graphQLRequest.Header.Set("Content-Type", "application/json")
	graphQLRequest.Header.Set("Authorization", "Bearer "+accessToken)

	graphQLHTTPResponse, err := linearClient.httpClient.Do(graphQLRequest)
	if err != nil {
		return fmt.Errorf("send the Linear GraphQL request: %w", err)
	}
	defer graphQLHTTPResponse.Body.Close()

	graphQLResponseBody, err := io.ReadAll(graphQLHTTPResponse.Body)
	if err != nil {
		return fmt.Errorf("read the Linear GraphQL response: %w", err)
	}

	if graphQLHTTPResponse.StatusCode == http.StatusUnauthorized {
		linearClient.accessTokenMutex.Lock()
		linearClient.accessTokenExpiresAt = time.Time{}
		linearClient.accessTokenMutex.Unlock()
	}

	var graphQLResponse linearGraphQLResponse
	if err := json.Unmarshal(graphQLResponseBody, &graphQLResponse); err != nil {
		return fmt.Errorf("decode the Linear GraphQL response with status %d: %w", graphQLHTTPResponse.StatusCode, err)
	}

	if len(graphQLResponse.Errors) > 0 {
		return fmt.Errorf("Linear GraphQL error with status %d: %s", graphQLHTTPResponse.StatusCode, graphQLResponse.Errors[0].Message)
	}

	if graphQLHTTPResponse.StatusCode != http.StatusOK {
		return fmt.Errorf("Linear GraphQL request failed with status %d", graphQLHTTPResponse.StatusCode)
	}

	return json.Unmarshal(graphQLResponse.Data, responseData)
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
		"client_id":     {linearClient.clientID},
		"client_secret": {linearClient.clientSecret},
	}

	tokenRequest, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		linearClient.apiBaseURL+"/oauth/token",
		strings.NewReader(tokenForm.Encode()),
	)
	if err != nil {
		return "", fmt.Errorf("create the Linear token request: %w", err)
	}

	tokenRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	tokenResponse, err := linearClient.httpClient.Do(tokenRequest)
	if err != nil {
		return "", fmt.Errorf("send the Linear token request: %w", err)
	}
	defer tokenResponse.Body.Close()

	tokenResponseBody, err := io.ReadAll(tokenResponse.Body)
	if err != nil {
		return "", fmt.Errorf("read the Linear token response: %w", err)
	}

	if tokenResponse.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Linear refused the token request with status %d: %s", tokenResponse.StatusCode, tokenResponseBody)
	}

	var accessTokenResponse linearAccessTokenResponse
	if err := json.Unmarshal(tokenResponseBody, &accessTokenResponse); err != nil {
		return "", fmt.Errorf("decode the Linear token response: %w", err)
	}

	linearClient.accessToken = accessTokenResponse.AccessToken
	linearClient.accessTokenExpiresAt = time.Now().Add(time.Duration(accessTokenResponse.ExpiresInSeconds) * time.Second)

	return linearClient.accessToken, nil
}

// ErrLinearAppNotSetUp is the error of every Linear call while no Linear app is set up.
var ErrLinearAppNotSetUp = errors.New("no Linear app is set up: set up the Linear app of Claude or Codex first")

// missingLinearClient stands in for the Linear read client while no Linear app is set up, so the bridge can start and show the setup.
type missingLinearClient struct{}

func (missingClient missingLinearClient) GetIssueProjectUuid(ctx context.Context, linearIssueUuid string) (string, error) {
	return "", ErrLinearAppNotSetUp
}

func (missingClient missingLinearClient) GetProject(ctx context.Context, linearProjectReference string) (*LinearProject, error) {
	return nil, ErrLinearAppNotSetUp
}

func (missingClient missingLinearClient) CreateAgentActivity(ctx context.Context, linearAgentSessionUuid string, activityContent *LinearAgentActivityContent) error {
	return ErrLinearAppNotSetUp
}

// LinearAppCredentialsCheckerInterface checks the client ID and secret of a Linear app before the bridge saves them.
type LinearAppCredentialsCheckerInterface interface {
	CheckLinearAppCredentials(ctx context.Context, clientID string, clientSecret string) error
}

type LinearAppCredentialsChecker struct {
	apiBaseURL string
}

func NewLinearAppCredentialsChecker(apiBaseURL string) *LinearAppCredentialsChecker {
	return &LinearAppCredentialsChecker{
		apiBaseURL: apiBaseURL,
	}
}

// CheckLinearAppCredentials requests an access token. The request also installs the app in the workspace.
func (linearAppCredentialsChecker *LinearAppCredentialsChecker) CheckLinearAppCredentials(ctx context.Context, clientID string, clientSecret string) error {
	_, err := NewLinearClient(linearAppCredentialsChecker.apiBaseURL, clientID, clientSecret).getAccessToken(ctx)

	return err
}
