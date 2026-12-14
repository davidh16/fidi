package tests

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/davidh16/fidi/infra"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newFakeRelayComputersServer answers the computer paths like the relay, for the relay secret only.
func newFakeRelayComputersServer(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()

	removedComputerIds := &[]string{}

	fakeRelayServer := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, relayRequest *http.Request) {
		if relayRequest.Header.Get("Authorization") != "Bearer "+testWebhookRelaySecret {
			responseWriter.WriteHeader(http.StatusUnauthorized)
			return
		}

		switch {
		case relayRequest.Method == http.MethodGet && relayRequest.URL.Path == "/relay/computers":
			responseWriter.Header().Set("Content-Type", "application/json")
			_, _ = responseWriter.Write([]byte(`{"computers":[{"id":"computer-mac","name":"mac","projects":[{"linearProjectUuid":"linear-project-1","githubRepository":"davidh16/fidi"}],"connected":true,"lastSeenAtMs":1765000000000}]}`))
		case relayRequest.Method == http.MethodDelete && relayRequest.URL.Path == "/relay/computer-labels":
			http.Error(responseWriter, "The relay still has computers. Remove them first.", http.StatusConflict)
		case relayRequest.Method == http.MethodDelete && relayRequest.URL.Path == "/relay/computers/computer-mac":
			*removedComputerIds = append(*removedComputerIds, "computer-mac")
			responseWriter.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(responseWriter, relayRequest)
		}
	}))
	t.Cleanup(fakeRelayServer.Close)

	return fakeRelayServer, removedComputerIds
}

func TestWebhookRelayComputersClient_Success_WhenComputersAreListed(t *testing.T) {
	fakeRelayServer, _ := newFakeRelayComputersServer(t)

	relayComputers, err := infra.NewWebhookRelayComputersClient().ListRelayComputers(context.Background(), fakeRelayServer.URL+"/", testWebhookRelaySecret)
	require.NoError(t, err)

	assert.Equal(t, []infra.RelayComputer{{
		Id:   "computer-mac",
		Name: "mac",
		Projects: []infra.ComputerProject{{
			LinearProjectUuid: "linear-project-1",
			GithubRepository:  "davidh16/fidi",
		}},
		Connected:              true,
		LastSeenAtMilliseconds: 1765000000000,
	}}, relayComputers)
}

func TestWebhookRelayComputersClient_Success_WhenComputerIsRemoved(t *testing.T) {
	fakeRelayServer, removedComputerIds := newFakeRelayComputersServer(t)

	require.NoError(t, infra.NewWebhookRelayComputersClient().RemoveRelayComputer(context.Background(), fakeRelayServer.URL, testWebhookRelaySecret, "computer-mac"))

	assert.Equal(t, []string{"computer-mac"}, *removedComputerIds)
}

func TestWebhookRelayComputersClient_Failure_WhenComputerIsUnknown(t *testing.T) {
	fakeRelayServer, _ := newFakeRelayComputersServer(t)

	err := infra.NewWebhookRelayComputersClient().RemoveRelayComputer(context.Background(), fakeRelayServer.URL, testWebhookRelaySecret, "computer-unknown")
	assert.ErrorIs(t, err, infra.ErrRelayComputerNotFound)
}

func TestWebhookRelayComputersClient_Failure_WhenSecretIsWrong(t *testing.T) {
	fakeRelayServer, _ := newFakeRelayComputersServer(t)

	_, err := infra.NewWebhookRelayComputersClient().ListRelayComputers(context.Background(), fakeRelayServer.URL, "wrong-secret")
	assert.ErrorContains(t, err, "status 401")
}

func TestWebhookRelayComputersClient_Failure_WhenLabelsAreDeletedWhileComputersRemain(t *testing.T) {
	fakeRelayServer, _ := newFakeRelayComputersServer(t)

	err := infra.NewWebhookRelayComputersClient().DeleteRelayComputerLabels(context.Background(), fakeRelayServer.URL, testWebhookRelaySecret)
	assert.ErrorContains(t, err, "status 409")
	assert.ErrorContains(t, err, "Remove them first.")
}
