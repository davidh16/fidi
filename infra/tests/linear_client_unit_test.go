package tests

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/davidh16/fidi/infra"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeLinearApi struct {
	tokenRequestCount atomic.Int32
	graphqlStatus     int
	graphqlBody       string
	// queuedGraphqlBodies answer the next GraphQL requests in order, before graphqlBody.
	queuedGraphqlBodies   []string
	receivedGraphqlBodies []string
	lastAuthorization     string
}

type receivedLinearGraphqlRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

func TestGetIssueProjectUuid_Success_WhenTokenIsReusedAcrossQueries(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		graphqlBody:   `{"data":{"issue":{"project":{"id":"project-uuid-1"}}}}`,
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	firstProjectUuid, err := linearClient.GetIssueProjectUuid(context.Background(), "issue-uuid-1")
	require.NoError(t, err)

	secondProjectUuid, err := linearClient.GetIssueProjectUuid(context.Background(), "issue-uuid-1")
	require.NoError(t, err)

	assert.Equal(t, "project-uuid-1", firstProjectUuid)
	assert.Equal(t, "project-uuid-1", secondProjectUuid)
	assert.Equal(t, int32(1), fakeApi.tokenRequestCount.Load())
	assert.Equal(t, "Bearer token-1", fakeApi.lastAuthorization)
}

func TestGetIssueProjectUuid_Success_WhenIssueIsInNoProject(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		graphqlBody:   `{"data":{"issue":{"project":null}}}`,
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	projectUuid, err := linearClient.GetIssueProjectUuid(context.Background(), "issue-uuid-1")
	require.NoError(t, err)
	assert.Empty(t, projectUuid)
}

func TestGetProject_Success_WhenProjectIsFound(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		graphqlBody:   `{"data":{"project":{"id":"project-uuid-1","name":"Bridge"}}}`,
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	linearProject, err := linearClient.GetProject(context.Background(), "8a6b3c2d1e0f")
	require.NoError(t, err)
	assert.Equal(t, "project-uuid-1", linearProject.Uuid)
	assert.Equal(t, "Bridge", linearProject.Name)
}

func TestGetProject_Failure_WhenGraphqlReturnsError(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		graphqlBody:   `{"data":null,"errors":[{"message":"Entity not found"}]}`,
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	_, err := linearClient.GetProject(context.Background(), "missing")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Entity not found")
}

func TestGetIssueProjectUuid_Success_WhenUnauthorizedResponseForcesNewToken(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusUnauthorized,
		graphqlBody:   `{"errors":[{"message":"Authentication required"}]}`,
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	_, err := linearClient.GetIssueProjectUuid(context.Background(), "issue-uuid-1")
	require.Error(t, err)

	fakeApi.graphqlStatus = http.StatusOK
	fakeApi.graphqlBody = `{"data":{"issue":{"project":{"id":"project-uuid-1"}}}}`

	_, err = linearClient.GetIssueProjectUuid(context.Background(), "issue-uuid-1")
	require.NoError(t, err)
	assert.Equal(t, int32(2), fakeApi.tokenRequestCount.Load())
	assert.Equal(t, "Bearer token-2", fakeApi.lastAuthorization)
}

func TestGetProject_Failure_WhenTokenRequestIsRefused(t *testing.T) {
	linearServer := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		responseWriter.WriteHeader(http.StatusBadRequest)
		_, _ = responseWriter.Write([]byte(`{"error":"invalid_client"}`))
	}))
	t.Cleanup(linearServer.Close)

	linearClient := infra.NewLinearClient(linearServer.URL, "test-client-id", "test-client-secret")

	_, err := linearClient.GetProject(context.Background(), "8a6b3c2d1e0f")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid_client")
}

func TestCreateAgentActivity_Success_WhenAgentActivityIsCreated(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		graphqlBody:   `{"data":{"agentActivityCreate":{"success":true}}}`,
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	err := linearClient.CreateAgentActivity(context.Background(), "agent-session-1", &infra.LinearAgentActivityContent{
		Type: infra.ThoughtLinearAgentActivityTypeEnum,
		Body: "Starting",
	})
	require.NoError(t, err)
}

func TestCreateAgentActivity_Failure_WhenAgentActivityIsNotCreated(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		graphqlBody:   `{"data":{"agentActivityCreate":{"success":false}}}`,
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	err := linearClient.CreateAgentActivity(context.Background(), "agent-session-1", &infra.LinearAgentActivityContent{
		Type: infra.ThoughtLinearAgentActivityTypeEnum,
		Body: "Starting",
	})
	require.Error(t, err)
}

func TestMoveIssueToCompletedState_Success_WhenFirstCompletedStateByPositionIsChosen(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		queuedGraphqlBodies: []string{
			`{"data":{"issue":{"team":{"states":{"nodes":[{"id":"state-review","name":"In Review","type":"started","position":0.5},{"id":"state-released","name":"Released","type":"completed","position":3},{"id":"state-done","name":"Done","type":"completed","position":1.5}]}}}}}`,
			`{"data":{"issueUpdate":{"success":true}}}`,
		},
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	require.NoError(t, linearClient.MoveIssueToCompletedState(context.Background(), "issue-uuid-1"))
	require.Len(t, fakeApi.receivedGraphqlBodies, 2)

	var statesRequest receivedLinearGraphqlRequest
	require.NoError(t, json.Unmarshal([]byte(fakeApi.receivedGraphqlBodies[0]), &statesRequest))
	assert.Contains(t, statesRequest.Query, "states(first: 250) { nodes { id name type position } }")
	assert.Equal(t, "issue-uuid-1", statesRequest.Variables["issueId"])

	var issueUpdateRequest receivedLinearGraphqlRequest
	require.NoError(t, json.Unmarshal([]byte(fakeApi.receivedGraphqlBodies[1]), &issueUpdateRequest))
	assert.Contains(t, issueUpdateRequest.Query, "issueUpdate(id: $issueId, input: $input)")
	assert.Equal(t, "issue-uuid-1", issueUpdateRequest.Variables["issueId"])
	assert.Equal(t, map[string]any{"stateId": "state-done"}, issueUpdateRequest.Variables["input"])
}

func TestMoveIssueToCompletedState_Failure_WhenTeamHasNoCompletedState(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		graphqlBody:   `{"data":{"issue":{"team":{"states":{"nodes":[{"id":"state-todo","name":"Todo","type":"unstarted","position":1}]}}}}}`,
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	err := linearClient.MoveIssueToCompletedState(context.Background(), "issue-uuid-1")
	require.ErrorIs(t, err, infra.ErrLinearWorkflowStateNotFound)
	assert.Contains(t, err.Error(), "completed state")
	assert.Len(t, fakeApi.receivedGraphqlBodies, 1)
}

func TestMoveIssueToCompletedState_Failure_WhenIssueIsNotUpdated(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		queuedGraphqlBodies: []string{
			`{"data":{"issue":{"team":{"states":{"nodes":[{"id":"state-done","name":"Done","type":"completed","position":1}]}}}}}`,
			`{"data":{"issueUpdate":{"success":false}}}`,
		},
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	err := linearClient.MoveIssueToCompletedState(context.Background(), "issue-uuid-1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "update the issue to state state-done")
	assert.Contains(t, err.Error(), "Linear did not update the issue")
}

func TestMoveIssueToNamedState_Success_WhenStateNameMatchesInAnyCase(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		queuedGraphqlBodies: []string{
			`{"data":{"issue":{"team":{"states":{"nodes":[{"id":"state-todo","name":"Todo","type":"unstarted","position":1},{"id":"state-review","name":"in REVIEW","type":"started","position":2}]}}}}}`,
			`{"data":{"issueUpdate":{"success":true}}}`,
		},
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	require.NoError(t, linearClient.MoveIssueToNamedState(context.Background(), "issue-uuid-1", "In Review"))
	require.Len(t, fakeApi.receivedGraphqlBodies, 2)

	var statesRequest receivedLinearGraphqlRequest
	require.NoError(t, json.Unmarshal([]byte(fakeApi.receivedGraphqlBodies[0]), &statesRequest))
	assert.Contains(t, statesRequest.Query, "states(first: 250) { nodes { id name type position } }")
	assert.Equal(t, "issue-uuid-1", statesRequest.Variables["issueId"])

	var issueUpdateRequest receivedLinearGraphqlRequest
	require.NoError(t, json.Unmarshal([]byte(fakeApi.receivedGraphqlBodies[1]), &issueUpdateRequest))
	assert.Equal(t, "issue-uuid-1", issueUpdateRequest.Variables["issueId"])
	assert.Equal(t, map[string]any{"stateId": "state-review"}, issueUpdateRequest.Variables["input"])
}

func TestMoveIssueToNamedState_Success_WhenSeveralStatesMatchTheName(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		queuedGraphqlBodies: []string{
			`{"data":{"issue":{"team":{"states":{"nodes":[{"id":"state-review-late","name":"In Review","type":"started","position":4},{"id":"state-review-early","name":"in review","type":"started","position":2.5},{"id":"state-done","name":"Done","type":"completed","position":1}]}}}}}`,
			`{"data":{"issueUpdate":{"success":true}}}`,
		},
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	require.NoError(t, linearClient.MoveIssueToNamedState(context.Background(), "issue-uuid-1", "In Review"))
	require.Len(t, fakeApi.receivedGraphqlBodies, 2)

	var issueUpdateRequest receivedLinearGraphqlRequest
	require.NoError(t, json.Unmarshal([]byte(fakeApi.receivedGraphqlBodies[1]), &issueUpdateRequest))
	assert.Equal(t, map[string]any{"stateId": "state-review-early"}, issueUpdateRequest.Variables["input"])
}

func TestMoveIssueToNamedState_Failure_WhenTeamHasNoStateWithTheName(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		graphqlBody:   `{"data":{"issue":{"team":{"states":{"nodes":[{"id":"state-todo","name":"Todo","type":"unstarted","position":1},{"id":"state-reviewed","name":"In Review Later","type":"started","position":2}]}}}}}`,
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	err := linearClient.MoveIssueToNamedState(context.Background(), "issue-uuid-1", "In Review")
	require.ErrorIs(t, err, infra.ErrLinearWorkflowStateNotFound)
	assert.Contains(t, err.Error(), `"In Review"`)
	assert.Len(t, fakeApi.receivedGraphqlBodies, 1)
}

func TestListBlockingIssues_Success_WhenOnlyBlocksRelationsAreReturned(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		graphqlBody: `{"data":{"issue":{"inverseRelations":{"nodes":[` +
			`{"type":"blocks","issue":{"identifier":"PER-12","state":{"type":"started"}}},` +
			`{"type":"related","issue":{"identifier":"PER-13","state":{"type":"started"}}},` +
			`{"type":"duplicate","issue":{"identifier":"PER-14","state":{"type":"canceled"}}},` +
			`{"type":"blocks","issue":{"identifier":"PER-15","state":{"type":"completed"}}}` +
			`]}}}}`,
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	blockingIssues, err := linearClient.ListBlockingIssues(context.Background(), "issue-uuid-1")
	require.NoError(t, err)
	assert.Equal(t, []infra.LinearBlockingIssue{
		{
			Identifier: "PER-12",
			StateType:  "started",
		},
		{
			Identifier: "PER-15",
			StateType:  "completed",
		},
	}, blockingIssues)

	require.Len(t, fakeApi.receivedGraphqlBodies, 1)

	var inverseRelationsRequest receivedLinearGraphqlRequest
	require.NoError(t, json.Unmarshal([]byte(fakeApi.receivedGraphqlBodies[0]), &inverseRelationsRequest))
	assert.Contains(t, inverseRelationsRequest.Query, "inverseRelations(first: 250) { nodes { type issue { identifier state { type } } } }")
	assert.Equal(t, "issue-uuid-1", inverseRelationsRequest.Variables["issueId"])
}

func TestListBlockingIssues_Success_WhenIssueHasNoRelations(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		graphqlBody:   `{"data":{"issue":{"inverseRelations":{"nodes":[]}}}}`,
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	blockingIssues, err := linearClient.ListBlockingIssues(context.Background(), "issue-uuid-1")
	require.NoError(t, err)
	assert.Empty(t, blockingIssues)
	assert.NotNil(t, blockingIssues)
}

func TestListBlockingIssues_Failure_WhenGraphqlReturnsError(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		graphqlBody:   `{"data":null,"errors":[{"message":"Entity not found"}]}`,
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	blockingIssues, err := linearClient.ListBlockingIssues(context.Background(), "issue-uuid-1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "get the blocking issues of Linear issue issue-uuid-1")
	assert.Contains(t, err.Error(), "Entity not found")
	assert.Nil(t, blockingIssues)
}

func TestIssueHasAssigneeOrDelegate_Success_WhenIssueIsRead(t *testing.T) {
	testCases := map[string]struct {
		graphqlBody                string
		issueHasAssigneeOrDelegate bool
	}{
		"no assignee and no delegate": {
			graphqlBody:                `{"data":{"issue":{"assignee":null,"delegate":null}}}`,
			issueHasAssigneeOrDelegate: false,
		},
		"only an assignee": {
			graphqlBody:                `{"data":{"issue":{"assignee":{"id":"person-1"},"delegate":null}}}`,
			issueHasAssigneeOrDelegate: true,
		},
		"only a delegate": {
			graphqlBody:                `{"data":{"issue":{"assignee":null,"delegate":{"id":"app-1"}}}}`,
			issueHasAssigneeOrDelegate: true,
		},
	}

	for testCaseName, testCase := range testCases {
		t.Run(testCaseName, func(t *testing.T) {
			fakeApi := &fakeLinearApi{
				graphqlStatus: http.StatusOK,
				graphqlBody:   testCase.graphqlBody,
			}

			linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

			issueHasAssigneeOrDelegate, err := linearClient.IssueHasAssigneeOrDelegate(context.Background(), "issue-uuid-1")
			require.NoError(t, err)
			assert.Equal(t, testCase.issueHasAssigneeOrDelegate, issueHasAssigneeOrDelegate)
		})
	}
}

func TestIssueHasAssigneeOrDelegate_Failure_WhenGraphqlReturnsError(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		graphqlBody:   `{"data":null,"errors":[{"message":"Entity not found"}]}`,
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	_, err := linearClient.IssueHasAssigneeOrDelegate(context.Background(), "issue-uuid-1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Entity not found")
}

func TestDelegateIssueToApp_Success_WhenAppBecomesDelegate(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		queuedGraphqlBodies: []string{
			`{"data":{"viewer":{"id":"app-1"}}}`,
			`{"data":{"issueUpdate":{"success":true}}}`,
		},
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	require.NoError(t, linearClient.DelegateIssueToApp(context.Background(), "issue-uuid-1"))
	require.Len(t, fakeApi.receivedGraphqlBodies, 2)

	var issueUpdateRequest receivedLinearGraphqlRequest
	require.NoError(t, json.Unmarshal([]byte(fakeApi.receivedGraphqlBodies[1]), &issueUpdateRequest))
	assert.Contains(t, issueUpdateRequest.Query, "issueUpdate(id: $issueId, input: $input)")
	assert.Equal(t, "issue-uuid-1", issueUpdateRequest.Variables["issueId"])
	assert.Equal(t, map[string]any{"delegateId": "app-1"}, issueUpdateRequest.Variables["input"])
}

func TestDelegateIssueToApp_Failure_WhenAppUserCannotBeRead(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		graphqlBody:   `{"data":null,"errors":[{"message":"Not allowed"}]}`,
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	err := linearClient.DelegateIssueToApp(context.Background(), "issue-uuid-1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "get the Linear user of the app")
	assert.Len(t, fakeApi.receivedGraphqlBodies, 1)
}

func TestDelegateIssueToApp_Failure_WhenIssueIsNotUpdated(t *testing.T) {
	fakeApi := &fakeLinearApi{
		graphqlStatus: http.StatusOK,
		queuedGraphqlBodies: []string{
			`{"data":{"viewer":{"id":"app-1"}}}`,
			`{"data":{"issueUpdate":{"success":false}}}`,
		},
	}

	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeApi).URL, "test-client-id", "test-client-secret")

	err := linearClient.DelegateIssueToApp(context.Background(), "issue-uuid-1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Linear did not update the issue")
}

func newFakeLinearServer(t *testing.T, fakeApi *fakeLinearApi) *httptest.Server {
	t.Helper()

	linearServer := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/oauth/token":
			require.NoError(t, request.ParseForm())
			assert.Equal(t, "client_credentials", request.PostForm.Get("grant_type"))
			assert.Equal(t, "test-client-id", request.PostForm.Get("client_id"))

			tokenNumber := fakeApi.tokenRequestCount.Add(1)

			_ = json.NewEncoder(responseWriter).Encode(map[string]any{
				"access_token": "token-" + string(rune('0'+tokenNumber)),
				"expires_in":   2592000,
			})
		case "/graphql":
			graphqlRequestBody, err := io.ReadAll(request.Body)
			require.NoError(t, err)

			fakeApi.receivedGraphqlBodies = append(fakeApi.receivedGraphqlBodies, string(graphqlRequestBody))
			fakeApi.lastAuthorization = request.Header.Get("Authorization")

			graphqlResponseBody := fakeApi.graphqlBody

			if len(fakeApi.queuedGraphqlBodies) > 0 {
				graphqlResponseBody = fakeApi.queuedGraphqlBodies[0]
				fakeApi.queuedGraphqlBodies = fakeApi.queuedGraphqlBodies[1:]
			}

			responseWriter.WriteHeader(fakeApi.graphqlStatus)
			_, _ = responseWriter.Write([]byte(graphqlResponseBody))
		default:
			responseWriter.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(linearServer.Close)

	return linearServer
}
