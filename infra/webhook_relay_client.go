package infra

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/davidh16/fidi/logger"
)

const webhookRelayConnectPath = "/relay/connect"

// The relay sends a body of at most 1,900,000 bytes in base64, with its headers.
const maxWebhookRelayMessageBytes = 4 << 20

const webhookRelayPingInterval = 30 * time.Second

// The connection is dead when no pong arrives within this time after a ping.
const webhookRelayPongTimeout = 2 * webhookRelayPingInterval

const firstWebhookRelayReconnectWait = time.Second

const maxWebhookRelayReconnectWait = time.Minute

const webhookRelayAckTimeout = 10 * time.Second

const (
	webhookRelayPingMessage = "ping"
	webhookRelayPongMessage = "pong"
)

const (
	computerUuidHeaderName = "X-Fidi-Computer-Id"
	computerNameHeaderName = "X-Fidi-Computer-Name"
)

// The relay explains a refusal in a short text body.
const maxWebhookRelayRefusalBytes = 1024

// The bridge reads its projects at this interval, and sends the list to the relay when it changed.
const computerProjectListCheckInterval = 30 * time.Second

// The statuses with which the relay refuses a computer, after which the bridge stops reconnecting.
var webhookRelayRefusalStatuses = []int{http.StatusBadRequest, http.StatusForbidden, http.StatusConflict}

// ComputerProject is a project of this computer, as the relay knows it.
type ComputerProject struct {
	LinearProjectUuid string `json:"linearProjectUuid"`
	GithubRepository  string `json:"githubRepository"`
}

// WebhookRelayRefusalError is the answer of the relay when it refuses this computer.
type WebhookRelayRefusalError struct {
	StatusCode    int
	RefusalReason string
}

func (refusalError *WebhookRelayRefusalError) Error() string {
	return fmt.Sprintf("the webhook relay refused this computer (status %d): %s", refusalError.StatusCode, refusalError.RefusalReason)
}

// ComputerProjectsLister returns the projects that this computer has.
type ComputerProjectsLister func(ctx context.Context) ([]ComputerProject, error)

// WebhookRelayConnectionSettings are the values of the stored relay and of this computer that the connection to the relay needs.
type WebhookRelayConnectionSettings struct {
	// RelayUrl is the https address of the relay Worker.
	RelayUrl             string
	RelaySecret          string
	ComputerUuid         string
	ComputerName         string
	ListComputerProjects ComputerProjectsLister
}

type webhookRelayContextKey struct{}

type relayedWebhookMessage struct {
	Type                   string            `json:"type"`
	Id                     int64             `json:"id"`
	Path                   string            `json:"path"`
	Headers                map[string]string `json:"headers"`
	BodyBase64             string            `json:"bodyBase64"`
	ReceivedAtMilliseconds int64             `json:"receivedAtMs"`
}

type relayedWebhookAck struct {
	Type string `json:"type"`
	Id   int64  `json:"id"`
}

type computerProjectListMessage struct {
	Type     string            `json:"type"`
	Projects []ComputerProject `json:"projects"`
}

type WebhookRelayClientInterface interface {
	// PrepareWebhookRelayConnection gives the client the relay and the identity of this computer, before RunWebhookRelay.
	PrepareWebhookRelayConnection(connectionSettings *WebhookRelayConnectionSettings)
	// IsPrepared returns true after PrepareWebhookRelayConnection.
	IsPrepared() bool
	// ComputerUuid returns the ID with which this computer connects to the relay, or "" before PrepareWebhookRelayConnection.
	ComputerUuid() string
	// IsConnected returns true while the bridge has an open connection to the relay.
	IsConnected() bool
	// RelayRefusal returns the refusal of the relay, or nil when the relay did not refuse this computer.
	RelayRefusal() *WebhookRelayRefusalError
	// RunWebhookRelay stays connected to the relay, and connects again after each failure, until ctx ends or the relay refuses this computer.
	RunWebhookRelay(ctx context.Context, webhookHandler http.Handler)
}

// WebhookRelayClient collects the webhooks that the Cloudflare Worker relay keeps, and hands them to the router.
type WebhookRelayClient struct {
	webhookRelayOutbox *WebhookRelayOutbox
	appLogger          *logger.Logger
	// Nil until PrepareWebhookRelayConnection, and always nil when no relay is set up.
	connectionSettings atomic.Pointer[WebhookRelayConnectionSettings]
	relayConnected     atomic.Bool
	relayRefusal       atomic.Pointer[WebhookRelayRefusalError]
}

func NewWebhookRelayClient(webhookRelayOutbox *WebhookRelayOutbox, appLogger *logger.Logger) *WebhookRelayClient {
	return &WebhookRelayClient{
		webhookRelayOutbox: webhookRelayOutbox,
		appLogger:          appLogger,
	}
}

func (webhookRelayClient *WebhookRelayClient) PrepareWebhookRelayConnection(connectionSettings *WebhookRelayConnectionSettings) {
	webhookRelayClient.connectionSettings.Store(connectionSettings)
}

func (webhookRelayClient *WebhookRelayClient) IsPrepared() bool {
	return webhookRelayClient.connectionSettings.Load() != nil
}

func (webhookRelayClient *WebhookRelayClient) ComputerUuid() string {
	connectionSettings := webhookRelayClient.connectionSettings.Load()
	if connectionSettings == nil {
		return ""
	}

	return connectionSettings.ComputerUuid
}

func (webhookRelayClient *WebhookRelayClient) IsConnected() bool {
	return webhookRelayClient.relayConnected.Load()
}

func (webhookRelayClient *WebhookRelayClient) RelayRefusal() *WebhookRelayRefusalError {
	return webhookRelayClient.relayRefusal.Load()
}

func (webhookRelayClient *WebhookRelayClient) RunWebhookRelay(ctx context.Context, webhookHandler http.Handler) {
	connectionSettings := webhookRelayClient.connectionSettings.Load()
	if connectionSettings == nil {
		return
	}

	reconnectWait := firstWebhookRelayReconnectWait

	for ctx.Err() == nil {
		connectedAt := time.Now()
		var relayRefusal *WebhookRelayRefusalError

		err := webhookRelayClient.receiveRelayedWebhooks(ctx, connectionSettings, webhookHandler)
		if ctx.Err() != nil {
			return
		}

		if errors.As(err, &relayRefusal) {
			webhookRelayClient.relayRefusal.Store(relayRefusal)
			webhookRelayClient.appLogger.Error().Err(err).Msg("webhook relay refused this computer, the bridge stops reconnecting")

			return
		}

		// A connection that worked for a while resets the wait.
		if time.Since(connectedAt) > maxWebhookRelayReconnectWait {
			reconnectWait = firstWebhookRelayReconnectWait
		}

		webhookRelayClient.appLogger.Warn().
			Err(err).
			Dur("reconnect_wait", reconnectWait).
			Msg("webhook relay connection lost")

		reconnectTimer := time.NewTimer(reconnectWait)

		select {
		case <-reconnectTimer.C:
		case <-ctx.Done():
			reconnectTimer.Stop()
			return
		}

		reconnectWait = min(2*reconnectWait, maxWebhookRelayReconnectWait)
	}
}

func (webhookRelayClient *WebhookRelayClient) receiveRelayedWebhooks(ctx context.Context, connectionSettings *WebhookRelayConnectionSettings, webhookHandler http.Handler) error {
	relayConnectUrl := strings.TrimSuffix(connectionSettings.RelayUrl, "/") + webhookRelayConnectPath
	relayConnectUrl = strings.Replace(relayConnectUrl, "https://", "wss://", 1)
	relayConnectUrl = strings.Replace(relayConnectUrl, "http://", "ws://", 1)

	relayConnection, connectResponse, err := websocket.Dial(ctx, relayConnectUrl, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization":        []string{"Bearer " + connectionSettings.RelaySecret},
			computerUuidHeaderName: []string{connectionSettings.ComputerUuid},
			computerNameHeaderName: []string{connectionSettings.ComputerName},
		},
	})
	if err != nil {
		if connectResponse != nil && slices.Contains(webhookRelayRefusalStatuses, connectResponse.StatusCode) {
			refusalReason, _ := io.ReadAll(io.LimitReader(connectResponse.Body, maxWebhookRelayRefusalBytes))

			return &WebhookRelayRefusalError{
				StatusCode:    connectResponse.StatusCode,
				RefusalReason: strings.TrimSpace(string(refusalReason)),
			}
		}

		return err
	}

	defer relayConnection.CloseNow()

	relayConnection.SetReadLimit(maxWebhookRelayMessageBytes)

	webhookRelayClient.relayConnected.Store(true)
	defer webhookRelayClient.relayConnected.Store(false)

	webhookRelayClient.appLogger.Info().Msg("webhook relay connected")

	connectionCtx, cancelConnection := context.WithCancel(ctx)
	defer cancelConnection()

	var lastPongAtUnixNano atomic.Int64
	lastPongAtUnixNano.Store(time.Now().UnixNano())

	go webhookRelayClient.pingRelay(connectionCtx, relayConnection, &lastPongAtUnixNano)
	go webhookRelayClient.sendComputerProjectList(connectionCtx, relayConnection, connectionSettings.ListComputerProjects)
	go webhookRelayClient.sendOutboxMessages(connectionCtx, relayConnection)

	for {
		messageType, relayMessage, err := relayConnection.Read(connectionCtx)
		if err != nil {
			return err
		}

		if messageType != websocket.MessageText {
			continue
		}

		if string(relayMessage) == webhookRelayPongMessage {
			lastPongAtUnixNano.Store(time.Now().UnixNano())
			continue
		}

		var relayedWebhook relayedWebhookMessage
		if err := json.Unmarshal(relayMessage, &relayedWebhook); err != nil || relayedWebhook.Type != "webhook" {
			webhookRelayClient.appLogger.Warn().Err(err).Msg("unknown webhook relay message")
			continue
		}

		webhookCanBeConfirmed := webhookRelayClient.handleRelayedWebhook(ctx, webhookHandler, &relayedWebhook)
		if !webhookCanBeConfirmed {
			continue
		}

		ackMessage, err := json.Marshal(relayedWebhookAck{
			Type: "ack",
			Id:   relayedWebhook.Id,
		})
		if err != nil {
			return err
		}

		ackCtx, cancelAck := context.WithTimeout(context.WithoutCancel(ctx), webhookRelayAckTimeout)
		err = relayConnection.Write(ackCtx, websocket.MessageText, ackMessage)
		cancelAck()
		if err != nil {
			return err
		}

		if ctx.Err() != nil {
			relayConnection.Close(websocket.StatusNormalClosure, "the bridge stops")
			return ctx.Err()
		}
	}
}

// pingRelay sends a ping at each interval, and closes the connection when the pongs stop.
func (webhookRelayClient *WebhookRelayClient) pingRelay(connectionCtx context.Context, relayConnection *websocket.Conn, lastPongAtUnixNano *atomic.Int64) {
	pingTicker := time.NewTicker(webhookRelayPingInterval)
	defer pingTicker.Stop()

	for {
		select {
		case <-connectionCtx.Done():
			return
		case <-pingTicker.C:
		}

		if time.Since(time.Unix(0, lastPongAtUnixNano.Load())) > webhookRelayPongTimeout {
			relayConnection.Close(websocket.StatusGoingAway, "no pong from the relay")
			return
		}

		if err := relayConnection.Write(connectionCtx, websocket.MessageText, []byte(webhookRelayPingMessage)); err != nil {
			return
		}
	}
}

// sendOutboxMessages sends the waiting outbox messages while the connection is open, and puts a failed message back.
func (webhookRelayClient *WebhookRelayClient) sendOutboxMessages(connectionCtx context.Context, relayConnection *websocket.Conn) {
	for {
		var outboxMessage []byte

		select {
		case <-connectionCtx.Done():
			return
		case outboxMessage = <-webhookRelayClient.webhookRelayOutbox.waitingMessages:
		}

		if err := relayConnection.Write(connectionCtx, websocket.MessageText, outboxMessage); err != nil {
			if !webhookRelayClient.webhookRelayOutbox.addWaitingMessage(outboxMessage) {
				webhookRelayClient.appLogger.Error().Err(err).Msg("message for the webhook relay dropped, the outbox is full")
			}

			return
		}
	}
}

// sendComputerProjectList sends the projects of this computer after the connect, and again after each change.
func (webhookRelayClient *WebhookRelayClient) sendComputerProjectList(connectionCtx context.Context, relayConnection *websocket.Conn, listComputerProjects ComputerProjectsLister) {
	checkTicker := time.NewTicker(computerProjectListCheckInterval)
	defer checkTicker.Stop()

	var sentComputerProjects []ComputerProject
	listIsSent := false

	for {
		computerProjects, err := listComputerProjects(connectionCtx)
		if err != nil {
			webhookRelayClient.appLogger.Warn().Err(err).Msg("failed to read the projects for the webhook relay")
		}

		// An empty list is sent as [], not as null.
		if computerProjects == nil {
			computerProjects = []ComputerProject{}
		}

		slices.SortFunc(computerProjects, func(firstProject ComputerProject, secondProject ComputerProject) int {
			return strings.Compare(firstProject.LinearProjectUuid, secondProject.LinearProjectUuid)
		})

		listIsChanged := !listIsSent || !slices.Equal(computerProjects, sentComputerProjects)

		if err == nil && listIsChanged {
			listMessage, err := json.Marshal(computerProjectListMessage{
				Type:     "projects",
				Projects: computerProjects,
			})
			if err != nil {
				return
			}

			if err := relayConnection.Write(connectionCtx, websocket.MessageText, listMessage); err != nil {
				return
			}

			sentComputerProjects = computerProjects
			listIsSent = true
		}

		select {
		case <-connectionCtx.Done():
			return
		case <-checkTicker.C:
		}
	}
}

// handleRelayedWebhook passes the webhook to the router, and returns true when the relay can delete the webhook.
func (webhookRelayClient *WebhookRelayClient) handleRelayedWebhook(ctx context.Context, webhookHandler http.Handler, relayedWebhook *relayedWebhookMessage) bool {
	webhookBody, err := base64.StdEncoding.DecodeString(relayedWebhook.BodyBase64)
	if err != nil {
		webhookRelayClient.appLogger.Warn().
			Err(err).
			Int64("relayed_webhook_id", relayedWebhook.Id).
			Msg("relayed webhook has a body that is not base64")

		return true
	}

	relayReceivedAt := time.UnixMilli(relayedWebhook.ReceivedAtMilliseconds)
	requestCtx := ContextWithWebhookRelayReceivedAt(context.WithoutCancel(ctx), relayReceivedAt)

	webhookRequest, err := http.NewRequestWithContext(
		requestCtx,
		http.MethodPost,
		relayedWebhook.Path,
		bytes.NewReader(webhookBody),
	)
	if err != nil {
		webhookRelayClient.appLogger.Warn().
			Err(err).
			Int64("relayed_webhook_id", relayedWebhook.Id).
			Msg("relayed webhook has a path that is not valid")

		return true
	}

	for headerName, headerValue := range relayedWebhook.Headers {
		webhookRequest.Header.Set(headerName, headerValue)
	}

	webhookResponse := &relayedWebhookResponse{
		headers: http.Header{},
	}

	webhookHandler.ServeHTTP(webhookResponse, webhookRequest)

	if webhookResponse.statusCode >= http.StatusInternalServerError {
		webhookRelayClient.appLogger.Error().
			Int64("relayed_webhook_id", relayedWebhook.Id).
			Int("status", webhookResponse.statusCode).
			Msg("relayed webhook failed, the relay keeps it")

		return false
	}

	return true
}

// relayedWebhookResponse keeps only the status code.
type relayedWebhookResponse struct {
	headers    http.Header
	statusCode int
}

func (webhookResponse *relayedWebhookResponse) Header() http.Header {
	return webhookResponse.headers
}

func (webhookResponse *relayedWebhookResponse) Write(responseBody []byte) (int, error) {
	if webhookResponse.statusCode == 0 {
		webhookResponse.statusCode = http.StatusOK
	}

	return len(responseBody), nil
}

func (webhookResponse *relayedWebhookResponse) WriteHeader(statusCode int) {
	if webhookResponse.statusCode == 0 {
		webhookResponse.statusCode = statusCode
	}
}

// ContextWithWebhookRelayReceivedAt marks a request as relayed, with the time at which the relay received the webhook.
func ContextWithWebhookRelayReceivedAt(requestCtx context.Context, relayReceivedAt time.Time) context.Context {
	return context.WithValue(requestCtx, webhookRelayContextKey{}, relayReceivedAt)
}

// WebhookRelayReceivedAt returns the time at which the relay received the webhook of this request, or false for a request that did not come through the relay.
func WebhookRelayReceivedAt(requestCtx context.Context) (time.Time, bool) {
	relayReceivedAt, cameThroughRelay := requestCtx.Value(webhookRelayContextKey{}).(time.Time)

	return relayReceivedAt, cameThroughRelay
}
