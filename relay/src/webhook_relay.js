// The Worker receives the webhooks of Linear and GitHub, and keeps them in one Durable Object.
// The bridge connects out to the Durable Object over a WebSocket, and confirms each webhook that it handled.

const webhookPathPattern = /^\/api\/v1\/webhooks\/(linear\/(claude|codex)|github)$/;
const bridgeConnectPath = "/relay/connect";
const webhookRelayObjectName = "webhook-relay";

// A Durable Object SQLite row holds at most 2 MB, so the body must stay below it with its headers.
const maxStoredWebhookBodyBytes = 1_900_000;
const webhookRetentionMs = 7 * 24 * 60 * 60 * 1000;

const bridgeReplacedCloseCode = 4000;
const pingMessage = "ping";
const pongMessage = "pong";

// Cloudflare adds these headers. The bridge needs none of them.
const droppedHeaderPrefixes = ["cf-", "x-forwarded-", "x-real-ip", "host", "content-length", "connection", "accept-encoding"];

export default {
  async fetch(request, env) {
    const requestPath = new URL(request.url).pathname;
    const webhookRelay = env.WEBHOOK_RELAY.get(env.WEBHOOK_RELAY.idFromName(webhookRelayObjectName));

    if (requestPath === bridgeConnectPath) {
      if (request.headers.get("Upgrade") !== "websocket") {
        return new Response("A WebSocket upgrade is required.", { status: 426 });
      }

      if (!bridgeIsAuthorized(request, env.RELAY_SECRET)) {
        return new Response("Unauthorized.", { status: 401 });
      }

      return webhookRelay.fetch(request);
    }

    if (!webhookPathPattern.test(requestPath)) {
      return new Response("Not found.", { status: 404 });
    }

    if (request.method !== "POST") {
      return new Response("Method not allowed.", { status: 405 });
    }

    return webhookRelay.fetch(request);
  },
};

export class WebhookRelay {
  constructor(ctx) {
    this.ctx = ctx;

    this.ctx.storage.sql.exec(`CREATE TABLE IF NOT EXISTS relayed_webhooks (
      id INTEGER PRIMARY KEY AUTOINCREMENT,
      path TEXT NOT NULL,
      headers_json TEXT NOT NULL,
      body BLOB NOT NULL,
      received_at_ms INTEGER NOT NULL
    )`);

    // The Durable Object answers the pings of the bridge without waking up.
    this.ctx.setWebSocketAutoResponse(new WebSocketRequestResponsePair(pingMessage, pongMessage));
  }

  async fetch(request) {
    const requestPath = new URL(request.url).pathname;

    if (requestPath === bridgeConnectPath) {
      return this.connectBridge();
    }

    return this.storeWebhook(request, requestPath);
  }

  async storeWebhook(request, webhookPath) {
    const webhookBody = await request.arrayBuffer();
    if (webhookBody.byteLength > maxStoredWebhookBodyBytes) {
      return new Response("The webhook body is too large for the relay.", { status: 413 });
    }

    const receivedAtMs = Date.now();
    const webhookHeadersJson = JSON.stringify(keptWebhookHeaders(request.headers));

    this.ctx.storage.sql.exec("DELETE FROM relayed_webhooks WHERE received_at_ms < ?", receivedAtMs - webhookRetentionMs);

    const storedWebhook = this.ctx.storage.sql.exec(
      "INSERT INTO relayed_webhooks (path, headers_json, body, received_at_ms) VALUES (?, ?, ?, ?) RETURNING id",
      webhookPath,
      webhookHeadersJson,
      webhookBody,
      receivedAtMs,
    ).one();

    const webhookMessage = relayedWebhookMessage({
      id: storedWebhook.id,
      path: webhookPath,
      headers_json: webhookHeadersJson,
      body: webhookBody,
      received_at_ms: receivedAtMs,
    });

    for (const bridgeSocket of this.ctx.getWebSockets()) {
      sendToBridgeOrIgnore(bridgeSocket, webhookMessage);
    }

    return new Response(null, { status: 200 });
  }

  // connectBridge accepts the bridge, and sends it every stored webhook in the order of arrival.
  // Only one bridge is connected at a time, so a new connection replaces the old one.
  connectBridge() {
    for (const oldBridgeSocket of this.ctx.getWebSockets()) {
      oldBridgeSocket.close(bridgeReplacedCloseCode, "A new bridge connection replaced this one.");
    }

    const [bridgeClientSocket, bridgeServerSocket] = Object.values(new WebSocketPair());
    this.ctx.acceptWebSocket(bridgeServerSocket);

    const storedWebhooks = this.ctx.storage.sql.exec(
      "SELECT id, path, headers_json, body, received_at_ms FROM relayed_webhooks ORDER BY id",
    ).toArray();

    for (const storedWebhook of storedWebhooks) {
      sendToBridgeOrIgnore(bridgeServerSocket, relayedWebhookMessage(storedWebhook));
    }

    return new Response(null, { status: 101, webSocket: bridgeClientSocket });
  }

  // The bridge sends {"type":"ack","id":N} after it handled webhook N.
  async webSocketMessage(bridgeSocket, bridgeMessage) {
    let parsedBridgeMessage;
    try {
      parsedBridgeMessage = JSON.parse(bridgeMessage);
    } catch {
      return;
    }

    if (parsedBridgeMessage?.type === "ack" && Number.isInteger(parsedBridgeMessage.id)) {
      this.ctx.storage.sql.exec("DELETE FROM relayed_webhooks WHERE id = ?", parsedBridgeMessage.id);
    }
  }

  async webSocketClose(bridgeSocket, closeCode, closeReason) {
    try {
      bridgeSocket.close(closeCode, closeReason);
    } catch {
      // The socket is closed already.
    }
  }
}

function bridgeIsAuthorized(request, relaySecret) {
  if (!relaySecret) {
    return false;
  }

  const authorizationHeader = request.headers.get("Authorization") ?? "";
  const textEncoder = new TextEncoder();
  const receivedBytes = textEncoder.encode(authorizationHeader);
  const expectedBytes = textEncoder.encode(`Bearer ${relaySecret}`);

  if (receivedBytes.length !== expectedBytes.length) {
    return false;
  }

  let differingBits = 0;
  for (let byteIndex = 0; byteIndex < expectedBytes.length; byteIndex++) {
    differingBits |= receivedBytes[byteIndex] ^ expectedBytes[byteIndex];
  }

  return differingBits === 0;
}

function keptWebhookHeaders(requestHeaders) {
  const webhookHeaders = {};

  for (const [headerName, headerValue] of requestHeaders) {
    const headerIsDropped = droppedHeaderPrefixes.some((droppedPrefix) => headerName.startsWith(droppedPrefix));
    if (!headerIsDropped) {
      webhookHeaders[headerName] = headerValue;
    }
  }

  return webhookHeaders;
}

function relayedWebhookMessage(storedWebhook) {
  return JSON.stringify({
    type: "webhook",
    id: storedWebhook.id,
    path: storedWebhook.path,
    headers: JSON.parse(storedWebhook.headers_json),
    bodyBase64: bytesToBase64(new Uint8Array(storedWebhook.body)),
    receivedAtMs: storedWebhook.received_at_ms,
  });
}

function sendToBridgeOrIgnore(bridgeSocket, webhookMessage) {
  try {
    bridgeSocket.send(webhookMessage);
  } catch {
    // The webhook stays stored, and the bridge gets it at its next connection.
  }
}

function bytesToBase64(bodyBytes) {
  const charactersPerChunk = 0x8000;
  let binaryText = "";

  for (let chunkStart = 0; chunkStart < bodyBytes.length; chunkStart += charactersPerChunk) {
    binaryText += String.fromCharCode(...bodyBytes.subarray(chunkStart, chunkStart + charactersPerChunk));
  }

  return btoa(binaryText);
}
