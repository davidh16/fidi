package tests

import (
	"context"
	"encoding/json"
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
	lastAuthorization string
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
			fakeApi.lastAuthorization = request.Header.Get("Authorization")
			responseWriter.WriteHeader(fakeApi.graphqlStatus)
			_, _ = responseWriter.Write([]byte(fakeApi.graphqlBody))
		default:
			responseWriter.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(linearServer.Close)

	return linearServer
}
