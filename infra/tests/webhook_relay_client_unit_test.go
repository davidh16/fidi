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

	"github.com/davidh16/coding-agent-bridge/infra"
	"github.com/davidh16/coding-agent-bridge/logger"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testWebhookRelaySecret = "relay-test-secret"

// fakeWebhookRelay accepts the bridge, sends the queued webhooks on each connection, and collects the acks.
type fakeWebhookRelay struct {
	server            *httptest.Server
	webhooksToSend    []map[string]any
	ackedWebhookIds   chan int64
	connectionCount   chan int
	closeAfterSending bool

	mutex                   sync.Mutex
	authorizationHeaders    []string
	acceptedConnectionCount int
}

func newFakeWebhookRelay(t *testing.T, webhooksToSend []map[string]any, closeAfterSending bool) *fakeWebhookRelay {
	t.Helper()

	webhookRelay := &fakeWebhookRelay{
		webhooksToSend:    webhooksToSend,
		ackedWebhookIds:   make(chan int64, 10),
		connectionCount:   make(chan int, 10),
		closeAfterSending: closeAfterSending,
	}

	webhookRelay.server = httptest.NewServer(http.HandlerFunc(webhookRelay.acceptBridge))
	t.Cleanup(webhookRelay.server.Close)

	return webhookRelay
}

func (webhookRelay *fakeWebhookRelay) acceptBridge(responseWriter http.ResponseWriter, connectRequest *http.Request) {
	webhookRelay.mutex.Lock()
	webhookRelay.authorizationHeaders = append(webhookRelay.authorizationHeaders, connectRequest.Header.Get("Authorization"))
	webhookRelay.acceptedConnectionCount++
	acceptedConnectionCount := webhookRelay.acceptedConnectionCount
	webhookRelay.mutex.Unlock()

	if connectRequest.URL.Path != "/relay/connect" {
		http.NotFound(responseWriter, connectRequest)
		return
	}

	bridgeConnection, err := websocket.Accept(responseWriter, connectRequest, nil)
	if err != nil {
		return
	}
	defer bridgeConnection.CloseNow()

	webhookRelay.connectionCount <- acceptedConnectionCount

	for _, webhookToSend := range webhookRelay.webhooksToSend {
		webhookMessage, _ := json.Marshal(webhookToSend)
		if err := bridgeConnection.Write(connectRequest.Context(), websocket.MessageText, webhookMessage); err != nil {
			return
		}
	}

	for range webhookRelay.webhooksToSend {
		readCtx, cancelRead := context.WithTimeout(connectRequest.Context(), 300*time.Millisecond)
		_, ackMessage, err := bridgeConnection.Read(readCtx)
		cancelRead()
		if err != nil {
			break
		}

		var webhookAck struct {
			Type string `json:"type"`
			Id   int64  `json:"id"`
		}
		if json.Unmarshal(ackMessage, &webhookAck) == nil && webhookAck.Type == "ack" {
			webhookRelay.ackedWebhookIds <- webhookAck.Id
		}
	}

	if webhookRelay.closeAfterSending {
		bridgeConnection.Close(websocket.StatusGoingAway, "test relay closes")
		return
	}

	<-connectRequest.Context().Done()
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

	t.Setenv("LOG_LEVEL", "error")
	webhookRelayClient := infra.NewWebhookRelayClient(webhookRelay.server.URL, testWebhookRelaySecret, logger.NewLogger())

	relayCtx, stopWebhookRelay := context.WithCancel(context.Background())
	relayStopped := make(chan struct{})

	go func() {
		defer close(relayStopped)

		webhookRelayClient.RunWebhookRelay(relayCtx, webhookHandler)
	}()

	t.Cleanup(func() {
		stopWebhookRelay()
		<-relayStopped
	})

	return receivedWebhooks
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

	webhookRelay.mutex.Lock()
	defer webhookRelay.mutex.Unlock()
	assert.Equal(t, "Bearer "+testWebhookRelaySecret, webhookRelay.authorizationHeaders[0])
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

	assert.Equal(t, 1, <-webhookRelay.connectionCount)
	<-receivedWebhooks

	select {
	case secondConnection := <-webhookRelay.connectionCount:
		assert.Equal(t, 2, secondConnection)
	case <-time.After(5 * time.Second):
		t.Fatal("the client did not connect again")
	}
}

func TestWebhookRelayClient_Success_WhenContextEndsRunStops(t *testing.T) {
	webhookRelay := newFakeWebhookRelay(t, nil, false)
	webhookRelayClient := infra.NewWebhookRelayClient(webhookRelay.server.URL, testWebhookRelaySecret, logger.NewLogger())

	relayCtx, stopWebhookRelay := context.WithCancel(context.Background())
	relayStopped := make(chan struct{})

	go func() {
		defer close(relayStopped)

		webhookRelayClient.RunWebhookRelay(relayCtx, http.NotFoundHandler())
	}()

	<-webhookRelay.connectionCount
	stopWebhookRelay()

	select {
	case <-relayStopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the relay client did not stop")
	}
}

func TestNewWebhookRelayClientFromEnvironment_Success_WhenRelayIsNotSet(t *testing.T) {
	t.Setenv("WEBHOOK_RELAY_URL", "")
	t.Setenv("WEBHOOK_RELAY_SECRET", "")

	webhookRelayClient, err := infra.NewWebhookRelayClientFromEnvironment(logger.NewLogger())

	require.NoError(t, err)
	assert.Nil(t, webhookRelayClient)
}

func TestNewWebhookRelayClientFromEnvironment_Failure_WhenSettingIsMissing(t *testing.T) {
	for _, relaySettings := range []struct {
		relayURL    string
		relaySecret string
	}{
		{relayURL: "https://relay.example.workers.dev", relaySecret: ""},
		{relayURL: "", relaySecret: testWebhookRelaySecret},
		{relayURL: "relay.example.workers.dev", relaySecret: testWebhookRelaySecret},
	} {
		t.Setenv("WEBHOOK_RELAY_URL", relaySettings.relayURL)
		t.Setenv("WEBHOOK_RELAY_SECRET", relaySettings.relaySecret)

		_, err := infra.NewWebhookRelayClientFromEnvironment(logger.NewLogger())

		assert.Error(t, err, relaySettings)
	}
}
