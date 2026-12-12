package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/davidh16/coding-agent-bridge/infra"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeLinearAPI struct {
	tokenRequestCount atomic.Int32
	graphQLStatus     int
	graphQLBody       string
	lastAuthorization string
}

func newFakeLinearServer(t *testing.T, fakeAPI *fakeLinearAPI) *httptest.Server {
	t.Helper()

	linearServer := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/oauth/token":
			require.NoError(t, request.ParseForm())
			assert.Equal(t, "client_credentials", request.PostForm.Get("grant_type"))
			assert.Equal(t, "test-client-id", request.PostForm.Get("client_id"))

			tokenNumber := fakeAPI.tokenRequestCount.Add(1)

			_ = json.NewEncoder(responseWriter).Encode(map[string]any{
				"access_token": "token-" + string(rune('0'+tokenNumber)),
				"expires_in":   2592000,
			})
		case "/graphql":
			fakeAPI.lastAuthorization = request.Header.Get("Authorization")
			responseWriter.WriteHeader(fakeAPI.graphQLStatus)
			_, _ = responseWriter.Write([]byte(fakeAPI.graphQLBody))
		default:
			responseWriter.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(linearServer.Close)

	return linearServer
}

func TestLinearClient_Success_WhenTokenIsReusedAcrossQueries(t *testing.T) {
	fakeAPI := &fakeLinearAPI{
		graphQLStatus: http.StatusOK,
		graphQLBody:   `{"data":{"issue":{"project":{"id":"project-uuid-1"}}}}`,
	}
	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeAPI).URL, "test-client-id", "test-client-secret")

	firstProjectUuid, err := linearClient.GetIssueProjectUuid(context.Background(), "issue-uuid-1")
	require.NoError(t, err)

	secondProjectUuid, err := linearClient.GetIssueProjectUuid(context.Background(), "issue-uuid-1")
	require.NoError(t, err)

	assert.Equal(t, "project-uuid-1", firstProjectUuid)
	assert.Equal(t, "project-uuid-1", secondProjectUuid)
	assert.Equal(t, int32(1), fakeAPI.tokenRequestCount.Load())
	assert.Equal(t, "Bearer token-1", fakeAPI.lastAuthorization)
}

func TestLinearClient_Success_WhenIssueIsInNoProject(t *testing.T) {
	fakeAPI := &fakeLinearAPI{
		graphQLStatus: http.StatusOK,
		graphQLBody:   `{"data":{"issue":{"project":null}}}`,
	}
	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeAPI).URL, "test-client-id", "test-client-secret")

	projectUuid, err := linearClient.GetIssueProjectUuid(context.Background(), "issue-uuid-1")

	require.NoError(t, err)
	assert.Empty(t, projectUuid)
}

func TestLinearClient_Success_WhenProjectIsFound(t *testing.T) {
	fakeAPI := &fakeLinearAPI{
		graphQLStatus: http.StatusOK,
		graphQLBody:   `{"data":{"project":{"id":"project-uuid-1","name":"Bridge"}}}`,
	}
	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeAPI).URL, "test-client-id", "test-client-secret")

	linearProject, err := linearClient.GetProject(context.Background(), "8a6b3c2d1e0f")

	require.NoError(t, err)
	assert.Equal(t, "project-uuid-1", linearProject.Uuid)
	assert.Equal(t, "Bridge", linearProject.Name)
}

func TestLinearClient_Failure_WhenGraphQLReturnsError(t *testing.T) {
	fakeAPI := &fakeLinearAPI{
		graphQLStatus: http.StatusOK,
		graphQLBody:   `{"data":null,"errors":[{"message":"Entity not found"}]}`,
	}
	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeAPI).URL, "test-client-id", "test-client-secret")

	_, err := linearClient.GetProject(context.Background(), "missing")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "Entity not found")
}

func TestLinearClient_Success_WhenUnauthorizedResponseForcesNewToken(t *testing.T) {
	fakeAPI := &fakeLinearAPI{
		graphQLStatus: http.StatusUnauthorized,
		graphQLBody:   `{"errors":[{"message":"Authentication required"}]}`,
	}
	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeAPI).URL, "test-client-id", "test-client-secret")

	_, err := linearClient.GetIssueProjectUuid(context.Background(), "issue-uuid-1")
	require.Error(t, err)

	fakeAPI.graphQLStatus = http.StatusOK
	fakeAPI.graphQLBody = `{"data":{"issue":{"project":{"id":"project-uuid-1"}}}}`

	_, err = linearClient.GetIssueProjectUuid(context.Background(), "issue-uuid-1")

	require.NoError(t, err)
	assert.Equal(t, int32(2), fakeAPI.tokenRequestCount.Load())
	assert.Equal(t, "Bearer token-2", fakeAPI.lastAuthorization)
}

func TestLinearClient_Failure_WhenTokenRequestIsRefused(t *testing.T) {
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

func TestLinearClient_Success_WhenAgentActivityIsCreated(t *testing.T) {
	fakeAPI := &fakeLinearAPI{
		graphQLStatus: http.StatusOK,
		graphQLBody:   `{"data":{"agentActivityCreate":{"success":true}}}`,
	}
	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeAPI).URL, "test-client-id", "test-client-secret")

	err := linearClient.CreateAgentActivity(context.Background(), "agent-session-1", &infra.LinearAgentActivityContent{
		Type: infra.ThoughtLinearAgentActivityTypeEnum,
		Body: "Starting",
	})

	require.NoError(t, err)
}

func TestLinearClient_Failure_WhenAgentActivityIsNotCreated(t *testing.T) {
	fakeAPI := &fakeLinearAPI{
		graphQLStatus: http.StatusOK,
		graphQLBody:   `{"data":{"agentActivityCreate":{"success":false}}}`,
	}
	linearClient := infra.NewLinearClient(newFakeLinearServer(t, fakeAPI).URL, "test-client-id", "test-client-secret")

	err := linearClient.CreateAgentActivity(context.Background(), "agent-session-1", &infra.LinearAgentActivityContent{
		Type: infra.ThoughtLinearAgentActivityTypeEnum,
		Body: "Starting",
	})

	require.Error(t, err)
}
