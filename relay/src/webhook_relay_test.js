import { strict as assert } from "node:assert";
import { DatabaseSync } from "node:sqlite";
import { beforeEach, test } from "node:test";

import webhookRelayWorker, { WebhookRelay } from "./webhook_relay.js";

const relaySecret = "relay-secret";

class FakeWebSocket {
  constructor() {
    this.sentMessages = [];
    this.closeEvent = null;
  }

  send(message) {
    if (this.closeEvent) {
      throw new Error("the socket is closed");
    }

    this.sentMessages.push(message);
  }

  close(closeCode, closeReason) {
    this.closeEvent = { closeCode, closeReason };
  }

  sentWebhooks() {
    return this.sentMessages.map((sentMessage) => JSON.parse(sentMessage));
  }
}

// The Workers runtime has these globals. Node has none of them, and its Response refuses status 101.
globalThis.WebSocketPair = class {
  constructor() {
    this[0] = new FakeWebSocket();
    this[1] = new FakeWebSocket();
  }
};
globalThis.WebSocketRequestResponsePair = class {};

const NodeResponse = globalThis.Response;
globalThis.Response = class extends NodeResponse {
  constructor(responseBody, responseInit) {
    if (responseInit?.status !== 101) {
      super(responseBody, responseInit);
      return;
    }

    super(null, { status: 200 });
    this.upgradeStatus = 101;
    this.webSocket = responseInit.webSocket;
  }
};

function newFakeDurableObjectContext() {
  const database = new DatabaseSync(":memory:");
  const acceptedSockets = [];

  return {
    acceptedSockets,
    storage: {
      sql: {
        exec(query, ...bindings) {
          const sqliteBindings = bindings.map((binding) => (binding instanceof ArrayBuffer ? new Uint8Array(binding) : binding));
          const resultRows = database.prepare(query).all(...sqliteBindings);

          return {
            toArray: () => resultRows,
            one: () => resultRows[0],
          };
        },
      },
    },
    acceptWebSocket(bridgeSocket) {
      acceptedSockets.push(bridgeSocket);
    },
    getWebSockets() {
      return acceptedSockets.filter((acceptedSocket) => !acceptedSocket.closeEvent);
    },
    setWebSocketAutoResponse() {},
  };
}

let durableObjectContext;
let webhookRelay;
let workerEnv;

beforeEach(() => {
  durableObjectContext = newFakeDurableObjectContext();
  webhookRelay = new WebhookRelay(durableObjectContext);
  workerEnv = {
    RELAY_SECRET: relaySecret,
    WEBHOOK_RELAY: {
      idFromName: (objectName) => objectName,
      get: () => webhookRelay,
    },
  };
});

function postWebhook(webhookPath, webhookBody, webhookHeaders = {}) {
  return webhookRelayWorker.fetch(
    new Request(`https://relay.example.workers.dev${webhookPath}`, {
      method: "POST",
      headers: webhookHeaders,
      body: webhookBody,
    }),
    workerEnv,
  );
}

async function connectBridge(authorizationHeader = `Bearer ${relaySecret}`) {
  const connectResponse = await webhookRelayWorker.fetch(
    new Request("https://relay.example.workers.dev/relay/connect", {
      headers: { Upgrade: "websocket", Authorization: authorizationHeader },
    }),
    workerEnv,
  );

  return { connectResponse, bridgeSocket: durableObjectContext.acceptedSockets.at(-1) };
}

test("a webhook reaches the connected bridge with its exact body and headers", async () => {
  const { connectResponse, bridgeSocket } = await connectBridge();
  assert.equal(connectResponse.upgradeStatus, 101);

  const webhookBody = '{"type":"AgentSessionEvent", "text":"čćž"}';
  const webhookResponse = await postWebhook("/api/v1/webhooks/linear/claude", webhookBody, {
    "Content-Type": "application/json",
    "Linear-Signature": "abc123",
    "Linear-Delivery": "delivery-1",
    "CF-Connecting-IP": "203.0.113.7",
  });
  assert.equal(webhookResponse.status, 200);

  const [relayedWebhook] = bridgeSocket.sentWebhooks();
  assert.equal(relayedWebhook.type, "webhook");
  assert.equal(relayedWebhook.path, "/api/v1/webhooks/linear/claude");
  assert.equal(Buffer.from(relayedWebhook.bodyBase64, "base64").toString("utf8"), webhookBody);
  assert.equal(relayedWebhook.headers["linear-signature"], "abc123");
  assert.equal(relayedWebhook.headers["linear-delivery"], "delivery-1");
  assert.equal(relayedWebhook.headers["cf-connecting-ip"], undefined);
  assert.ok(Math.abs(relayedWebhook.receivedAtMs - Date.now()) < 5000);
});

test("stored webhooks reach the bridge in order when it connects later", async () => {
  await postWebhook("/api/v1/webhooks/github", "first");
  await postWebhook("/api/v1/webhooks/linear/codex", "second");

  const { bridgeSocket } = await connectBridge();

  const relayedBodies = bridgeSocket.sentWebhooks().map((relayedWebhook) => atob(relayedWebhook.bodyBase64));
  assert.deepEqual(relayedBodies, ["first", "second"]);
});

test("a confirmed webhook does not reach the bridge again", async () => {
  await postWebhook("/api/v1/webhooks/github", "first");
  await postWebhook("/api/v1/webhooks/github", "second");

  const { bridgeSocket: firstBridgeSocket } = await connectBridge();
  const [firstWebhook] = firstBridgeSocket.sentWebhooks();
  await webhookRelay.webSocketMessage(firstBridgeSocket, JSON.stringify({ type: "ack", id: firstWebhook.id }));
  await webhookRelay.webSocketMessage(firstBridgeSocket, "not json");

  const { bridgeSocket: secondBridgeSocket } = await connectBridge();

  const relayedBodies = secondBridgeSocket.sentWebhooks().map((relayedWebhook) => atob(relayedWebhook.bodyBase64));
  assert.deepEqual(relayedBodies, ["second"]);
});

test("a new bridge connection closes the old one", async () => {
  const { bridgeSocket: oldBridgeSocket } = await connectBridge();
  const { bridgeSocket: newBridgeSocket } = await connectBridge();

  assert.equal(oldBridgeSocket.closeEvent.closeCode, 4000);
  assert.equal(newBridgeSocket.closeEvent, null);

  await postWebhook("/api/v1/webhooks/github", "after the reconnect");
  assert.equal(oldBridgeSocket.sentMessages.length, 0);
  assert.equal(newBridgeSocket.sentMessages.length, 1);
});

test("a bridge with a wrong secret cannot connect", async () => {
  for (const authorizationHeader of ["Bearer wrong-secret", "", `Bearer ${relaySecret}x`]) {
    const { connectResponse } = await connectBridge(authorizationHeader);
    assert.equal(connectResponse.status, 401);
  }

  assert.equal(durableObjectContext.acceptedSockets.length, 0);
});

test("the relay refuses a connection when it has no secret", async () => {
  workerEnv.RELAY_SECRET = undefined;

  const { connectResponse } = await connectBridge("Bearer undefined");
  assert.equal(connectResponse.status, 401);
});

test("the relay refuses a connection without a WebSocket upgrade", async () => {
  const connectResponse = await webhookRelayWorker.fetch(
    new Request("https://relay.example.workers.dev/relay/connect", {
      headers: { Authorization: `Bearer ${relaySecret}` },
    }),
    workerEnv,
  );

  assert.equal(connectResponse.status, 426);
});

test("the relay refuses unknown paths and other methods", async () => {
  assert.equal((await postWebhook("/api/v1/webhooks/linear/other", "body")).status, 404);
  assert.equal((await postWebhook("/", "body")).status, 404);

  const getResponse = await webhookRelayWorker.fetch(new Request("https://relay.example.workers.dev/api/v1/webhooks/github"), workerEnv);
  assert.equal(getResponse.status, 405);
});

test("the relay refuses a body that does not fit in one stored row", async () => {
  const webhookResponse = await postWebhook("/api/v1/webhooks/github", new Uint8Array(1_900_001));
  assert.equal(webhookResponse.status, 413);

  const { bridgeSocket } = await connectBridge();
  assert.equal(bridgeSocket.sentMessages.length, 0);
});

test("the relay deletes webhooks older than seven days", async (testContext) => {
  testContext.mock.timers.enable({ apis: ["Date"], now: Date.parse("2026-12-01T00:00:00Z") });
  await postWebhook("/api/v1/webhooks/github", "old");

  testContext.mock.timers.setTime(Date.parse("2026-12-09T00:00:00Z"));
  await postWebhook("/api/v1/webhooks/github", "new");

  const { bridgeSocket } = await connectBridge();

  const relayedBodies = bridgeSocket.sentWebhooks().map((relayedWebhook) => atob(relayedWebhook.bodyBase64));
  assert.deepEqual(relayedBodies, ["new"]);
});
