package infra

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/davidh16/coding-agent-bridge/logger"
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

type webhookRelayContextKey struct{}

type relayedWebhookMessage struct {
	Type         string            `json:"type"`
	Id           int64             `json:"id"`
	Path         string            `json:"path"`
	Headers      map[string]string `json:"headers"`
	BodyBase64   string            `json:"bodyBase64"`
	ReceivedAtMs int64             `json:"receivedAtMs"`
}

type relayedWebhookAck struct {
	Type string `json:"type"`
	Id   int64  `json:"id"`
}

// WebhookRelayClient collects the webhooks that the Cloudflare Worker relay keeps, and hands them to the router.
type WebhookRelayClient struct {
	relayConnectURL string
	relaySecret     string
	appLogger       *logger.Logger
}

// NewWebhookRelayClientFromEnvironment returns nil when WEBHOOK_RELAY_URL is empty, so the bridge takes webhooks only on its server.
func NewWebhookRelayClientFromEnvironment(appLogger *logger.Logger) (*WebhookRelayClient, error) {
	relayURL := os.Getenv("WEBHOOK_RELAY_URL")
	relaySecret := os.Getenv("WEBHOOK_RELAY_SECRET")

	if relayURL == "" && relaySecret == "" {
		return nil, nil
	}

	if relayURL == "" || relaySecret == "" {
		return nil, errors.New("set both WEBHOOK_RELAY_URL and WEBHOOK_RELAY_SECRET, or neither")
	}

	if !strings.HasPrefix(relayURL, "https://") && !strings.HasPrefix(relayURL, "http://") {
		return nil, errors.New("WEBHOOK_RELAY_URL must start with https://")
	}

	return NewWebhookRelayClient(relayURL, relaySecret, appLogger), nil
}

// NewWebhookRelayClient takes the https address of the relay Worker.
func NewWebhookRelayClient(relayURL string, relaySecret string, appLogger *logger.Logger) *WebhookRelayClient {
	relayConnectURL := strings.TrimSuffix(relayURL, "/") + webhookRelayConnectPath
	relayConnectURL = strings.Replace(relayConnectURL, "https://", "wss://", 1)
	relayConnectURL = strings.Replace(relayConnectURL, "http://", "ws://", 1)

	return &WebhookRelayClient{
		relayConnectURL: relayConnectURL,
		relaySecret:     relaySecret,
		appLogger:       appLogger,
	}
}

// ContextWithWebhookRelayReceivedAt marks a request as relayed, with the time at which the relay received the webhook.
func ContextWithWebhookRelayReceivedAt(requestCtx context.Context, relayReceivedAt time.Time) context.Context {
	return context.WithValue(requestCtx, webhookRelayContextKey{}, relayReceivedAt)
}

// WebhookRelayReceivedAt returns the time at which the relay received the webhook of this request.
// It returns false for a request that did not come through the relay.
func WebhookRelayReceivedAt(requestCtx context.Context) (time.Time, bool) {
	relayReceivedAt, cameThroughRelay := requestCtx.Value(webhookRelayContextKey{}).(time.Time)

	return relayReceivedAt, cameThroughRelay
}

// RunWebhookRelay stays connected to the relay until ctx ends, and connects again after each failure.
// The webhook that is in progress when ctx ends finishes first.
func (webhookRelayClient *WebhookRelayClient) RunWebhookRelay(ctx context.Context, webhookHandler http.Handler) {
	reconnectWait := firstWebhookRelayReconnectWait

	for ctx.Err() == nil {
		connectedAt := time.Now()
		err := webhookRelayClient.receiveRelayedWebhooks(ctx, webhookHandler)

		if ctx.Err() != nil {
			return
		}

		// A connection that worked for a while resets the wait, so a short outage reconnects quickly.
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

func (webhookRelayClient *WebhookRelayClient) receiveRelayedWebhooks(ctx context.Context, webhookHandler http.Handler) error {
	relayConnection, _, err := websocket.Dial(ctx, webhookRelayClient.relayConnectURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + webhookRelayClient.relaySecret}},
	})
	if err != nil {
		return err
	}
	defer relayConnection.CloseNow()

	relayConnection.SetReadLimit(maxWebhookRelayMessageBytes)

	webhookRelayClient.appLogger.Info().Msg("webhook relay connected")

	connectionCtx, cancelConnection := context.WithCancel(ctx)
	defer cancelConnection()

	var lastPongAtUnixNano atomic.Int64
	lastPongAtUnixNano.Store(time.Now().UnixNano())

	go webhookRelayClient.pingRelay(connectionCtx, relayConnection, &lastPongAtUnixNano)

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

		webhookIsHandled := webhookRelayClient.handleRelayedWebhook(ctx, webhookHandler, &relayedWebhook)
		if !webhookIsHandled {
			continue
		}

		ackMessage, err := json.Marshal(relayedWebhookAck{Type: "ack", Id: relayedWebhook.Id})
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

// handleRelayedWebhook passes the webhook to the router as a normal request.
// It returns true when the relay can delete the webhook. A server error keeps it for the next connection.
func (webhookRelayClient *WebhookRelayClient) handleRelayedWebhook(ctx context.Context, webhookHandler http.Handler, relayedWebhook *relayedWebhookMessage) bool {
	webhookBody, err := base64.StdEncoding.DecodeString(relayedWebhook.BodyBase64)
	if err != nil {
		webhookRelayClient.appLogger.Warn().
			Err(err).
			Int64("relayed_webhook_id", relayedWebhook.Id).
			Msg("relayed webhook has a body that is not base64")

		return true
	}

	relayReceivedAt := time.UnixMilli(relayedWebhook.ReceivedAtMs)
	requestCtx := ContextWithWebhookRelayReceivedAt(context.WithoutCancel(ctx), relayReceivedAt)

	webhookRequest, err := http.NewRequestWithContext(requestCtx, http.MethodPost, relayedWebhook.Path, bytes.NewReader(webhookBody))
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

	webhookResponse := &relayedWebhookResponse{headers: http.Header{}}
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

// relayedWebhookResponse keeps only the status code. The relay answered Linear or GitHub already.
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
