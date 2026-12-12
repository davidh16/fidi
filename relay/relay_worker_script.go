// Package relay holds the Cloudflare Worker that keeps the webhooks, so the bridge can upload it.
package relay

import (
	"crypto/sha256"
	"encoding/hex"

	_ "embed"
)

// WebhookRelayWorkerModuleName is the name of the Worker module in the upload.
const WebhookRelayWorkerModuleName = "webhook_relay.js"

//go:embed src/webhook_relay.js
var WebhookRelayWorkerScript []byte

// WebhookRelayWorkerScriptHash changes with each change of the Worker code.
func WebhookRelayWorkerScriptHash() string {
	workerScriptHash := sha256.Sum256(WebhookRelayWorkerScript)

	return hex.EncodeToString(workerScriptHash[:])
}
