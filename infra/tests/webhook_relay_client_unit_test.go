package tests

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/logger"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testWebhookRelaySecret = "relay-test-secret"

const (
	testComputerId   = "computer-mac"
	testComputerName = "mac"
)

var (
	firstTestProject = infra.ComputerProject{
		LinearProjectUuid: "linear-project-1",
		GithubRepository:  "davidh16/fidi",
	}

	secondTestProject = infra.ComputerProject{
		LinearProjectUuid: "linear-project-2",
		GithubRepository:  "davidh16/other",
	}
)

// fakeWebhookRelay accepts the bridge, sends the queued webhooks on each connection, and collects the acks.
type fakeWebhookRelay struct {
	server                    *httptest.Server
	webhooksToSend            []map[string]any
	ackedWebhookIds           chan int64
	computerProjectLists      chan []infra.ComputerProject
	handoverMessages          chan issueHandoverTestMessage
	acceptedConnectionNumbers chan int
	closeAfterSending         bool
	// refusalStatus is zero when the relay accepts the computer.
	refusalStatus int

	mutex                   sync.Mutex
	connectHeaders          []http.Header
	acceptedConnectionCount int
}

func newFakeWebhookRelay(t *testing.T, webhooksToSend []map[string]any, closeAfterSending bool) *fakeWebhookRelay {
	t.Helper()

	webhookRelay := &fakeWebhookRelay{
		webhooksToSend:            webhooksToSend,
		ackedWebhookIds:           make(chan int64, 10),
		computerProjectLists:      make(chan []infra.ComputerProject, 10),
		handoverMessages:          make(chan issueHandoverTestMessage, 10),
		acceptedConnectionNumbers: make(chan int, 10),
		closeAfterSending:         closeAfterSending,
	}

	webhookRelay.server = httptest.NewServer(http.HandlerFunc(webhookRelay.acceptBridge))
	t.Cleanup(webhookRelay.server.Close)

	return webhookRelay
}

func (webhookRelay *fakeWebhookRelay) acceptBridge(responseWriter http.ResponseWriter, connectRequest *http.Request) {
	webhookRelay.mutex.Lock()
	webhookRelay.connectHeaders = append(webhookRelay.connectHeaders, connectRequest.Header.Clone())
	webhookRelay.acceptedConnectionCount++
	acceptedConnectionCount := webhookRelay.acceptedConnectionCount
	webhookRelay.mutex.Unlock()

	if connectRequest.URL.Path != "/relay/connect" {
		http.NotFound(responseWriter, connectRequest)
		return
	}

	if webhookRelay.refusalStatus != 0 {
		http.Error(responseWriter, "This computer was removed from the relay.", webhookRelay.refusalStatus)
		return
	}

	bridgeConnection, err := websocket.Accept(responseWriter, connectRequest, nil)
	if err != nil {
		return
	}

	defer bridgeConnection.CloseNow()

	webhookRelay.acceptedConnectionNumbers <- acceptedConnectionCount

	for _, webhookToSend := range webhookRelay.webhooksToSend {
		webhookMessage, _ := json.Marshal(webhookToSend)
		if err := bridgeConnection.Write(connectRequest.Context(), websocket.MessageText, webhookMessage); err != nil {
			return
		}
	}

	ackedWebhookCount := 0

	for ackedWebhookCount < len(webhookRelay.webhooksToSend) {
		readCtx, cancelRead := context.WithTimeout(connectRequest.Context(), 300*time.Millisecond)
		_, bridgeMessage, err := bridgeConnection.Read(readCtx)
		cancelRead()
		if err != nil {
			break
		}

		if webhookRelay.collectBridgeMessage(bridgeMessage) {
			ackedWebhookCount++
		}
	}

	if webhookRelay.closeAfterSending {
		bridgeConnection.Close(websocket.StatusGoingAway, "test relay closes")
		return
	}

	for {
		_, bridgeMessage, err := bridgeConnection.Read(connectRequest.Context())
		if err != nil {
			return
		}

		webhookRelay.collectBridgeMessage(bridgeMessage)
	}
}

// collectBridgeMessage passes an ack, a project list or a handover to its channel, and returns true for an ack.
func (webhookRelay *fakeWebhookRelay) collectBridgeMessage(bridgeMessage []byte) bool {
	var parsedBridgeMessage struct {
		Type            string                  `json:"type"`
		Id              int64                   `json:"id"`
		Projects        []infra.ComputerProject `json:"projects"`
		IssueUuid       string                  `json:"issueUuid"`
		HandoffDocument string                  `json:"handoffDocument"`
	}

	if json.Unmarshal(bridgeMessage, &parsedBridgeMessage) != nil {
		return false
	}

	switch parsedBridgeMessage.Type {
	case "ack":
		webhookRelay.ackedWebhookIds <- parsedBridgeMessage.Id
		return true
	case "projects":
		webhookRelay.computerProjectLists <- parsedBridgeMessage.Projects
	case "handover":
		webhookRelay.handoverMessages <- issueHandoverTestMessage{
			issueUuid:       parsedBridgeMessage.IssueUuid,
			handoffDocument: parsedBridgeMessage.HandoffDocument,
		}
	}

	return false
}

type issueHandoverTestMessage struct {
	issueUuid       string
	handoffDocument string
}

type receivedWebhookRequest struct {
	path             string
	body             string
	headers          http.Header
	relayReceivedAt  time.Time
	cameThroughRelay bool
}

func relayedTestWebhook(webhookId int64, webhookPath string, webhookBody string, receivedAt time.Time) map[string]any {
	return map[string]any{
		"type":         "webhook",
		"id":           webhookId,
		"path":         webhookPath,
		"headers":      map[string]string{"content-type": "application/json", "linear-signature": "signature-1"},
		"bodyBase64":   base64.StdEncoding.EncodeToString([]byte(webhookBody)),
		"receivedAtMs": receivedAt.UnixMilli(),
	}
}

// newTestWebhookRelayClient makes a client for this computer, which has computerProjects.
func newTestWebhookRelayClient(t *testing.T, webhookRelay *fakeWebhookRelay, computerProjects []infra.ComputerProject, webhookRelayOutbox *infra.WebhookRelayOutbox) *infra.WebhookRelayClient {
	t.Helper()

	t.Setenv("LOG_LEVEL", "error")
	listComputerProjects := func(ctx context.Context) ([]infra.ComputerProject, error) {
		return computerProjects, nil
	}

	webhookRelayClient := infra.NewWebhookRelayClient(webhookRelayOutbox, logger.NewLogger())
	webhookRelayClient.PrepareWebhookRelayConnection(&infra.WebhookRelayConnectionSettings{
		RelayURL:             webhookRelay.server.URL,
		RelaySecret:          testWebhookRelaySecret,
		ComputerId:           testComputerId,
		ComputerName:         testComputerName,
		ListComputerProjects: listComputerProjects,
	})

	return webhookRelayClient
}

// runTestWebhookRelay runs the relay client until the test ends, and answers each webhook with responseStatus.
func runTestWebhookRelay(t *testing.T, webhookRelay *fakeWebhookRelay, responseStatus int) chan receivedWebhookRequest {
	t.Helper()

	receivedWebhooks := make(chan receivedWebhookRequest, 10)
	webhookHandler := http.HandlerFunc(func(responseWriter http.ResponseWriter, webhookRequest *http.Request) {
		webhookBody, _ := io.ReadAll(webhookRequest.Body)
		relayReceivedAt, cameThroughRelay := infra.WebhookRelayReceivedAt(webhookRequest.Context())

		receivedWebhooks <- receivedWebhookRequest{
			path:             webhookRequest.URL.Path,
			body:             string(webhookBody),
			headers:          webhookRequest.Header,
			relayReceivedAt:  relayReceivedAt,
			cameThroughRelay: cameThroughRelay,
		}

		responseWriter.WriteHeader(responseStatus)
	})

	webhookRelayClient := newTestWebhookRelayClient(t, webhookRelay, []infra.ComputerProject{secondTestProject, firstTestProject}, infra.NewWebhookRelayOutbox())

	relayCtx, stopWebhookRelay := context.WithCancel(context.Background())
	relayStopped := startTestWebhookRelayClient(relayCtx, webhookRelayClient, webhookHandler)

	t.Cleanup(func() {
		stopWebhookRelay()
		<-relayStopped
	})

	return receivedWebhooks
}

// startTestWebhookRelayClient runs the relay client until relayCtx ends. It closes the returned channel when the run stops.
func startTestWebhookRelayClient(relayCtx context.Context, webhookRelayClient *infra.WebhookRelayClient, webhookHandler http.Handler) <-chan struct{} {
	relayStopped := make(chan struct{})

	go func() {
		defer close(relayStopped)

		webhookRelayClient.RunWebhookRelay(relayCtx, webhookHandler)
	}()

	return relayStopped
}

func TestWebhookRelayClient_Success_WhenRelayedWebhookReachesHandler(t *testing.T) {
	relayReceivedAt := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	webhookRelay := newFakeWebhookRelay(t, []map[string]any{
		relayedTestWebhook(7, "/api/v1/webhooks/linear/claude", `{"text":"čćž"}`, relayReceivedAt),
	}, false)

	receivedWebhooks := runTestWebhookRelay(t, webhookRelay, http.StatusOK)

	receivedWebhook := <-receivedWebhooks
	assert.Equal(t, "/api/v1/webhooks/linear/claude", receivedWebhook.path)
	assert.Equal(t, `{"text":"čćž"}`, receivedWebhook.body)
	assert.Equal(t, "signature-1", receivedWebhook.headers.Get("Linear-Signature"))
	assert.True(t, receivedWebhook.cameThroughRelay)
	assert.True(t, relayReceivedAt.Equal(receivedWebhook.relayReceivedAt))

	assert.Equal(t, int64(7), <-webhookRelay.ackedWebhookIds)

	assert.Equal(t, []infra.ComputerProject{firstTestProject, secondTestProject}, <-webhookRelay.computerProjectLists)

	webhookRelay.mutex.Lock()
	defer webhookRelay.mutex.Unlock()

	assert.Equal(t, "Bearer "+testWebhookRelaySecret, webhookRelay.connectHeaders[0].Get("Authorization"))
	assert.Equal(t, testComputerId, webhookRelay.connectHeaders[0].Get("X-Fidi-Computer-Id"))
	assert.Equal(t, testComputerName, webhookRelay.connectHeaders[0].Get("X-Fidi-Computer-Name"))
}

func TestWebhookRelayClient_Success_WhenRefusedWebhookIsConfirmed(t *testing.T) {
	webhookRelay := newFakeWebhookRelay(t, []map[string]any{
		relayedTestWebhook(3, "/api/v1/webhooks/github", "{}", time.Now()),
	}, false)

	runTestWebhookRelay(t, webhookRelay, http.StatusUnauthorized)

	assert.Equal(t, int64(3), <-webhookRelay.ackedWebhookIds)
}

func TestWebhookRelayClient_Failure_WhenServerErrorKeepsWebhook(t *testing.T) {
	webhookRelay := newFakeWebhookRelay(t, []map[string]any{
		relayedTestWebhook(4, "/api/v1/webhooks/github", "{}", time.Now()),
	}, false)

	receivedWebhooks := runTestWebhookRelay(t, webhookRelay, http.StatusInternalServerError)
	<-receivedWebhooks

	select {
	case ackedWebhookId := <-webhookRelay.ackedWebhookIds:
		t.Fatalf("the client confirmed webhook %d after a server error", ackedWebhookId)
	case <-time.After(500 * time.Millisecond):
	}
}

func TestWebhookRelayClient_Success_WhenRelayClosesConnection(t *testing.T) {
	webhookRelay := newFakeWebhookRelay(t, []map[string]any{
		relayedTestWebhook(5, "/api/v1/webhooks/github", "{}", time.Now()),
	}, true)

	receivedWebhooks := runTestWebhookRelay(t, webhookRelay, http.StatusOK)

	assert.Equal(t, 1, <-webhookRelay.acceptedConnectionNumbers)
	<-receivedWebhooks

	select {
	case secondConnection := <-webhookRelay.acceptedConnectionNumbers:
		assert.Equal(t, 2, secondConnection)
	case <-time.After(5 * time.Second):
		t.Fatal("the client did not connect again")
	}
}

func TestWebhookRelayClient_Success_WhenContextEndsRunStops(t *testing.T) {
	webhookRelay := newFakeWebhookRelay(t, nil, false)
	webhookRelayClient := newTestWebhookRelayClient(t, webhookRelay, nil, infra.NewWebhookRelayOutbox())

	relayCtx, stopWebhookRelay := context.WithCancel(context.Background())
	relayStopped := startTestWebhookRelayClient(relayCtx, webhookRelayClient, http.NotFoundHandler())

	assert.False(t, webhookRelayClient.IsConnected())

	<-webhookRelay.acceptedConnectionNumbers
	require.Eventually(t, webhookRelayClient.IsConnected, 5*time.Second, 10*time.Millisecond)

	stopWebhookRelay()

	select {
	case <-relayStopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the relay client did not stop")
	}

	assert.False(t, webhookRelayClient.IsConnected())
}

func TestWebhookRelayClient_Failure_WhenRelayRefusesComputer(t *testing.T) {
	webhookRelay := newFakeWebhookRelay(t, nil, false)
	webhookRelay.refusalStatus = http.StatusForbidden
	webhookRelayClient := newTestWebhookRelayClient(t, webhookRelay, nil, infra.NewWebhookRelayOutbox())

	relayStopped := startTestWebhookRelayClient(context.Background(), webhookRelayClient, http.NotFoundHandler())

	select {
	case <-relayStopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the relay client did not stop after the refusal")
	}

	relayRefusal := webhookRelayClient.RelayRefusal()
	require.NotNil(t, relayRefusal)
	assert.Equal(t, http.StatusForbidden, relayRefusal.StatusCode)
	assert.Equal(t, "This computer was removed from the relay.", relayRefusal.RefusalReason)
	assert.False(t, webhookRelayClient.IsConnected())
}

func TestWebhookRelayClient_Success_WhenEmptyProjectListIsSent(t *testing.T) {
	webhookRelay := newFakeWebhookRelay(t, nil, false)
	webhookRelayClient := newTestWebhookRelayClient(t, webhookRelay, nil, infra.NewWebhookRelayOutbox())

	relayCtx, stopWebhookRelay := context.WithCancel(context.Background())
	relayStopped := startTestWebhookRelayClient(relayCtx, webhookRelayClient, http.NotFoundHandler())

	t.Cleanup(func() {
		stopWebhookRelay()
		<-relayStopped
	})

	assert.Equal(t, []infra.ComputerProject{}, <-webhookRelay.computerProjectLists)
}

func TestWebhookRelayClient_Success_WhenOutboxMessageIsSentAfterConnect(t *testing.T) {
	webhookRelay := newFakeWebhookRelay(t, nil, false)
	webhookRelayOutbox := infra.NewWebhookRelayOutbox()
	require.NoError(t, webhookRelayOutbox.SendIssueHandover("linear-issue-1", "The tests pass."))

	webhookRelayClient := newTestWebhookRelayClient(t, webhookRelay, nil, webhookRelayOutbox)

	relayCtx, stopWebhookRelay := context.WithCancel(context.Background())
	relayStopped := startTestWebhookRelayClient(relayCtx, webhookRelayClient, http.NotFoundHandler())

	t.Cleanup(func() {
		stopWebhookRelay()
		<-relayStopped
	})

	assert.Equal(t, issueHandoverTestMessage{
		issueUuid:       "linear-issue-1",
		handoffDocument: "The tests pass.",
	}, <-webhookRelay.handoverMessages)
}
