import { strict as assert } from "node:assert";
import { createHmac } from "node:crypto";
import { DatabaseSync } from "node:sqlite";
import { afterEach, beforeEach, test } from "node:test";

import webhookRelayWorker, { WebhookRelay } from "./webhook_relay.js";

const relaySecret = "relay-secret";

class FakeWebSocket {
  constructor() {
    this.sentMessages = [];
    this.closeEvent = null;
    this.attachment = null;
    this.tags = [];
  }

  serializeAttachment(attachment) {
    this.attachment = structuredClone(attachment);
  }

  deserializeAttachment() {
    return structuredClone(this.attachment);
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

  const fakeContext = {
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
      setAlarm(alarmTimeMs) {
        fakeContext.alarmTimes.push(alarmTimeMs);
      },
    },
    acceptWebSocket(bridgeSocket, socketTags = []) {
      bridgeSocket.tags = socketTags;
      acceptedSockets.push(bridgeSocket);
    },
    getWebSockets(socketTag) {
      return acceptedSockets.filter(
        (acceptedSocket) => !acceptedSocket.closeEvent && (socketTag === undefined || acceptedSocket.tags.includes(socketTag)),
      );
    },
    setWebSocketAutoResponse() {},
    alarmTimes: [],
  };

  return fakeContext;
}

// FakeLinear answers the token requests and the label queries and mutations of the relay.
class FakeLinear {
  constructor() {
    this.expectedClientId = "claude-client-id";
    this.tokenRequestCount = 0;
    this.issuedTokens = [];
    this.refusedTokens = new Set();
    this.labelGroup = null;
    this.labelUpdates = [];
    this.nextLabelNumber = 1;
    this.issuesByUuid = new Map();
    this.postedActivities = [];
  }

  async fetch(requestURL, requestInit) {
    if (requestURL === "https://api.linear.app/oauth/token") {
      const tokenRequest = new URLSearchParams(requestInit.body);
      assert.equal(tokenRequest.get("scope"), "read,write,app:assignable,app:mentionable");
      assert.equal(tokenRequest.get("client_id"), this.expectedClientId);

      this.tokenRequestCount++;
      const accessToken = `token-${this.tokenRequestCount}`;
      this.issuedTokens.push(accessToken);

      return Response.json({ access_token: accessToken, expires_in: 2591999 });
    }

    const accessToken = requestInit.headers.Authorization.replace("Bearer ", "");
    if (this.refusedTokens.has(accessToken)) {
      return Response.json({ errors: [{ message: "Authentication required" }] }, { status: 401 });
    }

    const { query: graphqlQuery, variables: graphqlVariables } = JSON.parse(requestInit.body);

    if (graphqlQuery.includes("issue(id:")) {
      const linearIssue = this.issuesByUuid.get(graphqlVariables.issueUuid);
      const issueLabels = linearIssue.labelUuids.map((labelUuid) => ({
        id: labelUuid,
        parent: this.labelGroup?.children.nodes.some((childLabel) => childLabel.id === labelUuid) ? { name: "Computer" } : null,
      }));

      return Response.json({
        data: { issue: { project: linearIssue.projectUuid ? { id: linearIssue.projectUuid } : null, labels: { nodes: issueLabels } } },
      });
    }

    if (graphqlQuery.includes("issueAddLabel")) {
      this.issuesByUuid.get(graphqlVariables.issueUuid).labelUuids.push(graphqlVariables.labelUuid);
      return Response.json({ data: { issueAddLabel: { success: true } } });
    }

    if (graphqlQuery.includes("issueRemoveLabel")) {
      const linearIssue = this.issuesByUuid.get(graphqlVariables.issueUuid);
      linearIssue.labelUuids = linearIssue.labelUuids.filter((labelUuid) => labelUuid !== graphqlVariables.labelUuid);
      return Response.json({ data: { issueRemoveLabel: { success: true } } });
    }

    if (graphqlQuery.includes("agentActivityCreate")) {
      this.postedActivities.push({ accessToken, ...graphqlVariables.input });
      return Response.json({ data: { agentActivityCreate: { success: true } } });
    }

    if (graphqlQuery.includes("issueLabels(")) {
      return Response.json({ data: { issueLabels: { nodes: this.labelGroup ? [this.labelGroup] : [] } } });
    }

    if (graphqlQuery.includes("issueLabelCreate")) {
      const labelUuid = `label-${this.nextLabelNumber++}`;

      if (graphqlVariables.input.isGroup) {
        assert.equal(graphqlVariables.input.groupType, "singleSelect");
        this.labelGroup = { id: labelUuid, team: null, children: { nodes: [] } };
      } else {
        assert.equal(graphqlVariables.input.parentId, this.labelGroup.id);
        this.labelGroup.children.nodes.push({ id: labelUuid, name: graphqlVariables.input.name });
      }

      return Response.json({ data: { issueLabelCreate: { issueLabel: { id: labelUuid } } } });
    }

    if (graphqlQuery.includes("issueLabelDelete") && graphqlVariables.labelUuid === this.labelGroup.id) {
      this.labelGroup = null;
      return Response.json({ data: { issueLabelDelete: { success: true } } });
    }

    if (graphqlQuery.includes("issueLabelDelete")) {
      this.labelGroup.children.nodes = this.labelGroup.children.nodes.filter((childLabel) => childLabel.id !== graphqlVariables.labelUuid);
      return Response.json({ data: { issueLabelDelete: { success: true } } });
    }

    if (graphqlQuery.includes("issueLabelUpdate")) {
      this.labelUpdates.push(graphqlVariables);
      const updatedLabel = this.labelGroup.children.nodes.find((childLabel) => childLabel.id === graphqlVariables.labelUuid);
      updatedLabel.name = graphqlVariables.input.name;

      return Response.json({ data: { issueLabelUpdate: { success: true } } });
    }

    throw new Error(`unexpected Linear request: ${graphqlQuery}`);
  }

  labelNames() {
    return this.labelGroup.children.nodes.map((childLabel) => childLabel.name);
  }

  labelUuidOfComputer(computerName) {
    return this.labelGroup.children.nodes.find((childLabel) => childLabel.name === computerName).id;
  }

  issueLabelNames(issueUuid) {
    return this.issuesByUuid.get(issueUuid).labelUuids.map(
      (labelUuid) => this.labelGroup.children.nodes.find((childLabel) => childLabel.id === labelUuid)?.name ?? labelUuid,
    );
  }
}

let durableObjectContext;
let webhookRelay;
let workerEnv;
let fakeLinear;

const nodeFetch = globalThis.fetch;

beforeEach(() => {
  fakeLinear = new FakeLinear();
  globalThis.fetch = (requestURL, requestInit) => fakeLinear.fetch(requestURL, requestInit);

  durableObjectContext = newFakeDurableObjectContext();
  workerEnv = {
    RELAY_SECRET: relaySecret,
    LINEAR_CLAUDE_CLIENT_ID: "claude-client-id",
    LINEAR_CLAUDE_CLIENT_SECRET: "claude-client-secret",
    WEBHOOK_RELAY: {
      idFromName: (objectName) => objectName,
      get: () => webhookRelay,
    },
  };
  webhookRelay = new WebhookRelay(durableObjectContext, workerEnv);
});

afterEach(() => {
  globalThis.fetch = nodeFetch;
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

const macComputer = { computerId: "computer-mac", computerName: "mac" };
const linuxComputer = { computerId: "computer-linux", computerName: "linux-test" };

async function connectBridge(authorizationHeader = `Bearer ${relaySecret}`, connectingComputer = macComputer) {
  const acceptedSocketCount = durableObjectContext.acceptedSockets.length;
  const connectResponse = await webhookRelayWorker.fetch(
    new Request("https://relay.example.workers.dev/relay/connect", {
      headers: {
        Upgrade: "websocket",
        Authorization: authorizationHeader,
        "X-Fidi-Computer-Id": connectingComputer.computerId,
        "X-Fidi-Computer-Name": connectingComputer.computerName,
      },
    }),
    workerEnv,
  );

  const acceptedNewSocket = durableObjectContext.acceptedSockets.length > acceptedSocketCount;

  return { connectResponse, bridgeSocket: acceptedNewSocket ? durableObjectContext.acceptedSockets.at(-1) : null };
}

function storedComputers() {
  return durableObjectContext.storage.sql.exec("SELECT id, name, projects_json FROM computers ORDER BY name").toArray();
}

function storedWebhookCount() {
  return durableObjectContext.storage.sql.exec("SELECT COUNT(*) AS webhook_count FROM relayed_webhooks").one().webhook_count;
}

function storedRecipientCount() {
  return durableObjectContext.storage.sql.exec("SELECT COUNT(*) AS recipient_count FROM webhook_recipients").one().recipient_count;
}

const fidiProject = { linearProjectUuid: "linear-project-1", githubRepository: "davidh16/fidi" };

function githubWebhookBody(githubRepository, webhookText) {
  return JSON.stringify({ repository: { full_name: githubRepository }, text: webhookText });
}

function decodedBody(relayedWebhook) {
  return Buffer.from(relayedWebhook.bodyBase64, "base64").toString("utf8");
}

function relayedBodies(bridgeSocket) {
  return bridgeSocket.sentWebhooks().map((relayedWebhook) => decodedBody(relayedWebhook));
}

function sendProjects(bridgeSocket, computerProjects) {
  return webhookRelay.webSocketMessage(bridgeSocket, JSON.stringify({ type: "projects", projects: computerProjects }));
}

// registerComputer connects a computer, sends its projects, and disconnects it.
async function registerComputer(connectingComputer, computerProjects) {
  const { bridgeSocket } = await connectBridge(undefined, connectingComputer);
  await sendProjects(bridgeSocket, computerProjects);
  bridgeSocket.close(1000, "the test disconnects the computer");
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
  assert.equal(decodedBody(relayedWebhook), webhookBody);
  assert.equal(relayedWebhook.headers["linear-signature"], "abc123");
  assert.equal(relayedWebhook.headers["linear-delivery"], "delivery-1");
  assert.equal(relayedWebhook.headers["cf-connecting-ip"], undefined);
  assert.ok(Math.abs(relayedWebhook.receivedAtMs - Date.now()) < 5000);
});

test("stored webhooks reach the bridge in order when it connects later", async () => {
  await registerComputer(macComputer, [fidiProject]);
  await postWebhook("/api/v1/webhooks/github", githubWebhookBody("davidh16/fidi", "first"));
  await postWebhook("/api/v1/webhooks/linear/codex", "second");

  const { bridgeSocket } = await connectBridge();

  assert.deepEqual(relayedBodies(bridgeSocket), [githubWebhookBody("davidh16/fidi", "first"), "second"]);
});

test("a confirmed webhook does not reach the bridge again", async () => {
  await registerComputer(macComputer, [fidiProject]);
  await postWebhook("/api/v1/webhooks/linear/claude", "first");
  await postWebhook("/api/v1/webhooks/linear/claude", "second");

  const { bridgeSocket: firstBridgeSocket } = await connectBridge();
  const [firstWebhook] = firstBridgeSocket.sentWebhooks();
  await webhookRelay.webSocketMessage(firstBridgeSocket, JSON.stringify({ type: "ack", id: firstWebhook.id }));
  await webhookRelay.webSocketMessage(firstBridgeSocket, "not json");

  const { bridgeSocket: secondBridgeSocket } = await connectBridge();

  assert.deepEqual(relayedBodies(secondBridgeSocket), ["second"]);
});

test("a new bridge connection closes the old one of the same computer", async () => {
  const { bridgeSocket: oldBridgeSocket } = await connectBridge();
  const { bridgeSocket: newBridgeSocket } = await connectBridge();

  assert.equal(oldBridgeSocket.closeEvent.closeCode, 4000);
  assert.equal(newBridgeSocket.closeEvent, null);

  await postWebhook("/api/v1/webhooks/linear/claude", "after the reconnect");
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
  await registerComputer(macComputer, [fidiProject]);
  await postWebhook("/api/v1/webhooks/linear/claude", "old");

  testContext.mock.timers.setTime(Date.parse("2026-12-09T00:00:00Z"));
  await postWebhook("/api/v1/webhooks/linear/claude", "new");

  const { bridgeSocket } = await connectBridge();

  assert.deepEqual(relayedBodies(bridgeSocket), ["new"]);
  assert.equal(storedRecipientCount(), 1);
});

test("two computers stay connected, and both get a Linear webhook", async () => {
  const { bridgeSocket: macBridgeSocket } = await connectBridge(undefined, macComputer);
  const { bridgeSocket: linuxBridgeSocket } = await connectBridge(undefined, linuxComputer);

  await postWebhook("/api/v1/webhooks/linear/claude", "for both");

  assert.equal(macBridgeSocket.closeEvent, null);
  assert.equal(linuxBridgeSocket.closeEvent, null);
  assert.equal(macBridgeSocket.sentMessages.length, 1);
  assert.equal(linuxBridgeSocket.sentMessages.length, 1);
  assert.deepEqual(
    storedComputers().map((storedComputer) => storedComputer.name),
    ["linux-test", "mac"],
  );
});

test("a GitHub webhook reaches only the computers that have its repository", async () => {
  const { bridgeSocket: macBridgeSocket } = await connectBridge(undefined, macComputer);
  const { bridgeSocket: linuxBridgeSocket } = await connectBridge(undefined, linuxComputer);
  await sendProjects(macBridgeSocket, [fidiProject]);
  await sendProjects(linuxBridgeSocket, [{ linearProjectUuid: "linear-project-2", githubRepository: "davidh16/other" }]);

  await postWebhook("/api/v1/webhooks/github", githubWebhookBody("DavidH16/Fidi", "for the mac"));

  assert.deepEqual(relayedBodies(macBridgeSocket), [githubWebhookBody("DavidH16/Fidi", "for the mac")]);
  assert.deepEqual(relayedBodies(linuxBridgeSocket), []);
});

test("the relay does not store a webhook that no computer gets", async () => {
  await registerComputer(macComputer, [fidiProject]);

  await postWebhook("/api/v1/webhooks/github", githubWebhookBody("davidh16/unknown", "for nobody"));
  await postWebhook("/api/v1/webhooks/github", "not json");

  const { bridgeSocket } = await connectBridge();
  assert.deepEqual(relayedBodies(bridgeSocket), []);
  assert.equal(storedWebhookCount(), 0);
});

test("a webhook stays until each of its computers confirmed it", async () => {
  await registerComputer(linuxComputer, []);
  const { bridgeSocket: macBridgeSocket } = await connectBridge(undefined, macComputer);
  await postWebhook("/api/v1/webhooks/linear/claude", "for both");

  const [macWebhook] = macBridgeSocket.sentWebhooks();
  await webhookRelay.webSocketMessage(macBridgeSocket, JSON.stringify({ type: "ack", id: macWebhook.id }));

  const { bridgeSocket: linuxBridgeSocket } = await connectBridge(undefined, linuxComputer);
  assert.deepEqual(relayedBodies(linuxBridgeSocket), ["for both"]);

  await webhookRelay.webSocketMessage(linuxBridgeSocket, JSON.stringify({ type: "ack", id: macWebhook.id }));
  assert.equal(storedWebhookCount(), 0);
  assert.equal(storedRecipientCount(), 0);
});

test("the relay refuses a bridge without a valid computer ID and name", async () => {
  for (const connectingComputer of [
    { computerId: "", computerName: "mac" },
    { computerId: "computer-mac", computerName: "" },
    { computerId: "computer-mac", computerName: "Mac Book" },
  ]) {
    const { connectResponse, bridgeSocket } = await connectBridge(undefined, connectingComputer);
    assert.equal(connectResponse.status, 400);
    assert.equal(bridgeSocket, null);
  }

  assert.deepEqual(storedComputers(), []);
});

test("the relay refuses a removed computer", async () => {
  durableObjectContext.storage.sql.exec("INSERT INTO removed_computers (id, removed_at_ms) VALUES (?, ?)", "computer-mac", Date.now());

  const { connectResponse, bridgeSocket } = await connectBridge(undefined, macComputer);

  assert.equal(connectResponse.status, 403);
  assert.equal(bridgeSocket, null);
});

test("the relay refuses a name that another computer has", async () => {
  await connectBridge(undefined, macComputer);

  const { connectResponse, bridgeSocket } = await connectBridge(undefined, { computerId: "computer-other", computerName: "mac" });

  assert.equal(connectResponse.status, 409);
  assert.equal(bridgeSocket, null);
});

test("a computer can change its name", async () => {
  await connectBridge(undefined, macComputer);
  await connectBridge(undefined, { computerId: "computer-mac", computerName: "studio" });

  assert.deepEqual(
    storedComputers().map((storedComputer) => [storedComputer.id, storedComputer.name]),
    [["computer-mac", "studio"]],
  );
});

test("the relay stores the projects of a computer", async () => {
  const { bridgeSocket } = await connectBridge(undefined, macComputer);

  await sendProjects(bridgeSocket, [fidiProject]);
  await webhookRelay.webSocketMessage(bridgeSocket, JSON.stringify({ type: "projects", projects: [{ linearProjectUuid: 7 }] }));

  assert.deepEqual(JSON.parse(storedComputers()[0].projects_json), [fidiProject]);
});

function storedComputerLabelUuids() {
  return durableObjectContext.storage.sql.exec("SELECT name, linear_label_uuid FROM computers ORDER BY name").toArray()
    .map((storedComputer) => [storedComputer.name, storedComputer.linear_label_uuid]);
}

test("a connection asks the alarm to sync the labels of the computers", async () => {
  await connectBridge(undefined, macComputer);

  assert.equal(durableObjectContext.alarmTimes.length, 1);
});

test("the alarm creates the label group and one label for each computer", async () => {
  await connectBridge(undefined, macComputer);
  await connectBridge(undefined, linuxComputer);

  await webhookRelay.alarm();

  assert.deepEqual(fakeLinear.labelNames(), ["linux-test", "mac"]);
  assert.deepEqual(storedComputerLabelUuids(), [["linux-test", "label-2"], ["mac", "label-3"]]);
});

test("the alarm keeps the token and the labels that exist", async () => {
  await connectBridge(undefined, macComputer);
  await webhookRelay.alarm();
  await webhookRelay.alarm();

  assert.equal(fakeLinear.tokenRequestCount, 1);
  assert.deepEqual(fakeLinear.labelNames(), ["mac"]);
});

test("the alarm uses a label that a person made with the name of the computer", async () => {
  fakeLinear.labelGroup = { id: "group-1", team: null, children: { nodes: [{ id: "label-made-by-person", name: "Mac" }] } };
  await connectBridge(undefined, macComputer);

  await webhookRelay.alarm();

  assert.deepEqual(fakeLinear.labelNames(), ["Mac"]);
  assert.deepEqual(storedComputerLabelUuids(), [["mac", "label-made-by-person"]]);
});

test("the alarm renames the label of a computer that changed its name", async () => {
  await connectBridge(undefined, macComputer);
  await webhookRelay.alarm();

  await connectBridge(undefined, { computerId: "computer-mac", computerName: "studio" });
  await webhookRelay.alarm();

  assert.deepEqual(fakeLinear.labelNames(), ["studio"]);
  assert.deepEqual(fakeLinear.labelUpdates, [{ labelUuid: "label-2", input: { name: "studio" } }]);
});

test("the alarm gets a new token after Linear refuses the old one", async () => {
  await connectBridge(undefined, macComputer);
  await webhookRelay.alarm();

  fakeLinear.refusedTokens.add("token-1");
  await connectBridge(undefined, linuxComputer);
  await webhookRelay.alarm();

  assert.equal(fakeLinear.tokenRequestCount, 2);
  assert.deepEqual(fakeLinear.labelNames(), ["mac", "linux-test"]);
});

test("the alarm uses the Codex app when the Claude app is not set", async () => {
  workerEnv.LINEAR_CLAUDE_CLIENT_ID = undefined;
  workerEnv.LINEAR_CODEX_CLIENT_ID = "codex-client-id";
  fakeLinear.expectedClientId = "codex-client-id";
  workerEnv.LINEAR_CODEX_CLIENT_SECRET = "codex-client-secret";
  await connectBridge(undefined, macComputer);

  await webhookRelay.alarm();

  assert.deepEqual(fakeLinear.labelNames(), ["mac"]);
});

test("the alarm does nothing when the relay has no Linear app", async () => {
  workerEnv.LINEAR_CLAUDE_CLIENT_ID = undefined;
  await connectBridge(undefined, macComputer);

  await webhookRelay.alarm();

  assert.equal(fakeLinear.tokenRequestCount, 0);
  assert.deepEqual(storedComputerLabelUuids(), [["mac", null]]);
});

test("the alarm fails when Linear refuses, so Cloudflare runs it again", async () => {
  await connectBridge(undefined, macComputer);
  fakeLinear.fetch = async () => Response.json({ errors: [{ message: "Forbidden" }] }, { status: 400 });

  await assert.rejects(webhookRelay.alarm(), /Linear refused/);
});

const claudeWebhookSecret = "claude-webhook-secret";
const linearIssueUuid = "linear-issue-1";
const agentSessionUuid = "agent-session-1";

function postSignedLinearWebhook(linearWebhook, webhookSecret = claudeWebhookSecret) {
  const webhookBody = JSON.stringify(linearWebhook);
  const webhookSignature = createHmac("sha256", webhookSecret).update(webhookBody).digest("hex");

  return postWebhook("/api/v1/webhooks/linear/claude", webhookBody, { "Linear-Signature": webhookSignature });
}

function sessionCreatedWebhook() {
  return { type: "AgentSessionEvent", action: "created", agentSession: { id: agentSessionUuid, issue: { id: linearIssueUuid } } };
}

function sessionPromptedWebhook(promptText, promptSignal) {
  return {
    type: "AgentSessionEvent",
    action: "prompted",
    agentSession: { id: agentSessionUuid, issue: { id: linearIssueUuid } },
    agentActivity: { content: { body: promptText }, signal: promptSignal },
  };
}

function relayedWebhookActions(bridgeSocket) {
  return relayedBodies(bridgeSocket).map((relayedBody) => JSON.parse(relayedBody).action);
}

// connectOwnerTestComputers connects the mac and the linux computer with their projects, and creates their labels.
async function connectOwnerTestComputers(macProjects, linuxProjects) {
  workerEnv.LINEAR_CLAUDE_WEBHOOK_SECRET = claudeWebhookSecret;

  const { bridgeSocket: macBridgeSocket } = await connectBridge(undefined, macComputer);
  const { bridgeSocket: linuxBridgeSocket } = await connectBridge(undefined, linuxComputer);
  await sendProjects(macBridgeSocket, macProjects);
  await sendProjects(linuxBridgeSocket, linuxProjects);
  await webhookRelay.alarm();

  return { macBridgeSocket, linuxBridgeSocket };
}

test("the relay refuses a Linear webhook with a wrong signature", async () => {
  await connectOwnerTestComputers([fidiProject], []);

  const webhookResponse = await postSignedLinearWebhook(sessionCreatedWebhook(), "wrong-secret");

  assert.equal(webhookResponse.status, 401);
  assert.equal(storedWebhookCount(), 0);
});

test("the computer label of the issue decides the owner", async () => {
  const { macBridgeSocket, linuxBridgeSocket } = await connectOwnerTestComputers([fidiProject], [fidiProject]);
  fakeLinear.issuesByUuid.set(linearIssueUuid, { projectUuid: "linear-project-1", labelUuids: [fakeLinear.labelUuidOfComputer("linux-test")] });

  await postSignedLinearWebhook(sessionCreatedWebhook());
  assert.deepEqual(relayedWebhookActions(linuxBridgeSocket), []);

  await webhookRelay.alarm();

  assert.deepEqual(relayedWebhookActions(linuxBridgeSocket), ["created"]);
  assert.deepEqual(relayedWebhookActions(macBridgeSocket), []);
  assert.deepEqual(fakeLinear.postedActivities, []);
});

test("the only computer with the project is the owner, and gets the label", async () => {
  const { macBridgeSocket, linuxBridgeSocket } = await connectOwnerTestComputers([fidiProject], []);
  fakeLinear.issuesByUuid.set(linearIssueUuid, { projectUuid: "linear-project-1", labelUuids: [] });

  await postSignedLinearWebhook(sessionCreatedWebhook());
  await webhookRelay.alarm();

  assert.deepEqual(relayedWebhookActions(macBridgeSocket), ["created"]);
  assert.deepEqual(relayedWebhookActions(linuxBridgeSocket), []);
  assert.deepEqual(fakeLinear.issueLabelNames(linearIssueUuid), ["mac"]);
  assert.deepEqual(fakeLinear.postedActivities, []);
});

test("the relay asks which computer works on the issue when both have the project", async () => {
  const { macBridgeSocket, linuxBridgeSocket } = await connectOwnerTestComputers([fidiProject], [fidiProject]);
  fakeLinear.issuesByUuid.set(linearIssueUuid, { projectUuid: "linear-project-1", labelUuids: [] });

  await postSignedLinearWebhook(sessionCreatedWebhook());
  await webhookRelay.alarm();

  assert.deepEqual(fakeLinear.postedActivities, [
    {
      accessToken: "token-1",
      agentSessionId: agentSessionUuid,
      content: { type: "elicitation", body: "Which computer should work on this issue?" },
      signal: "select",
      signalMetadata: { options: [{ label: "linux-test", value: "linux-test" }, { label: "mac", value: "mac" }] },
    },
  ]);
  assert.deepEqual(relayedWebhookActions(macBridgeSocket), []);

  await postSignedLinearWebhook(sessionPromptedWebhook(" Mac "));
  await webhookRelay.alarm();

  assert.deepEqual(relayedWebhookActions(macBridgeSocket), ["created"]);
  assert.deepEqual(relayedWebhookActions(linuxBridgeSocket), []);
  assert.deepEqual(fakeLinear.issueLabelNames(linearIssueUuid), ["mac"]);

  await postSignedLinearWebhook(sessionPromptedWebhook("Fix the tests too."));

  assert.deepEqual(relayedWebhookActions(macBridgeSocket), ["created", "prompted"]);
  assert.deepEqual(relayedWebhookActions(linuxBridgeSocket), []);
});

test("the relay asks again after an answer with no known computer", async () => {
  await connectOwnerTestComputers([fidiProject], [fidiProject]);
  fakeLinear.issuesByUuid.set(linearIssueUuid, { projectUuid: "linear-project-1", labelUuids: [] });
  await postSignedLinearWebhook(sessionCreatedWebhook());
  await webhookRelay.alarm();

  await postSignedLinearWebhook(sessionPromptedWebhook("the laptop"));
  await webhookRelay.alarm();

  assert.equal(fakeLinear.postedActivities.length, 2);
  assert.equal(fakeLinear.postedActivities[1].content.body, 'No computer has the name "the laptop". Which computer should work on this issue?');
});

test("a stop before the answer forgets the waiting session", async () => {
  const { macBridgeSocket } = await connectOwnerTestComputers([fidiProject], [fidiProject]);
  fakeLinear.issuesByUuid.set(linearIssueUuid, { projectUuid: "linear-project-1", labelUuids: [] });
  await postSignedLinearWebhook(sessionCreatedWebhook());
  await webhookRelay.alarm();

  await postSignedLinearWebhook(sessionPromptedWebhook("", "stop"));
  await webhookRelay.alarm();

  assert.deepEqual(relayedWebhookActions(macBridgeSocket), []);
  assert.equal(storedWebhookCount(), 0);
  assert.equal(durableObjectContext.storage.sql.exec("SELECT COUNT(*) AS session_count FROM agent_sessions").one().session_count, 0);
});

test("a webhook that arrives before the decision waits, and goes to the owner", async () => {
  const { macBridgeSocket } = await connectOwnerTestComputers([fidiProject], []);
  fakeLinear.issuesByUuid.set(linearIssueUuid, { projectUuid: "linear-project-1", labelUuids: [] });

  await postSignedLinearWebhook(sessionCreatedWebhook());
  await postSignedLinearWebhook(sessionPromptedWebhook("Also update the README."));
  await webhookRelay.alarm();

  assert.deepEqual(relayedWebhookActions(macBridgeSocket), ["created", "prompted"]);
});

test("the relay posts that it waits when the owner is offline", async () => {
  const { macBridgeSocket } = await connectOwnerTestComputers([fidiProject], []);
  macBridgeSocket.close(1000, "the mac sleeps");
  fakeLinear.issuesByUuid.set(linearIssueUuid, { projectUuid: "linear-project-1", labelUuids: [] });

  await postSignedLinearWebhook(sessionCreatedWebhook());
  await webhookRelay.alarm();

  assert.deepEqual(fakeLinear.postedActivities.map((postedActivity) => postedActivity.content), [
    { type: "thought", body: "Waiting for mac to connect. The work starts then." },
  ]);

  const { bridgeSocket: newMacBridgeSocket } = await connectBridge(undefined, macComputer);
  assert.deepEqual(relayedWebhookActions(newMacBridgeSocket), ["created"]);
});

test("the label of the owner replaces another label of the group", async () => {
  await connectOwnerTestComputers([fidiProject], []);
  fakeLinear.labelGroup.children.nodes.push({ id: "label-of-old-computer", name: "old-computer" });
  fakeLinear.issuesByUuid.set(linearIssueUuid, { projectUuid: "linear-project-1", labelUuids: ["label-of-old-computer"] });

  await postSignedLinearWebhook(sessionCreatedWebhook());
  await webhookRelay.alarm();

  assert.deepEqual(fakeLinear.issueLabelNames(linearIssueUuid), ["mac"]);
});

test("the relay posts an error when no computer is registered", async () => {
  workerEnv.LINEAR_CLAUDE_WEBHOOK_SECRET = claudeWebhookSecret;
  fakeLinear.issuesByUuid.set(linearIssueUuid, { projectUuid: "linear-project-1", labelUuids: [] });

  await postSignedLinearWebhook(sessionCreatedWebhook());
  await webhookRelay.alarm();

  assert.equal(fakeLinear.postedActivities[0].content.type, "error");
  assert.equal(storedWebhookCount(), 0);
});

test("a session from before the owner rules goes to every computer", async () => {
  const { macBridgeSocket, linuxBridgeSocket } = await connectOwnerTestComputers([fidiProject], []);

  await postSignedLinearWebhook(sessionPromptedWebhook("Continue."));

  assert.deepEqual(relayedWebhookActions(macBridgeSocket), ["prompted"]);
  assert.deepEqual(relayedWebhookActions(linuxBridgeSocket), ["prompted"]);
});

test("the relay adds the new column to the webhook table of an older relay", async () => {
  durableObjectContext = newFakeDurableObjectContext();
  durableObjectContext.storage.sql.exec(`CREATE TABLE relayed_webhooks (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    path TEXT NOT NULL,
    headers_json TEXT NOT NULL,
    body BLOB NOT NULL,
    received_at_ms INTEGER NOT NULL
  )`);
  webhookRelay = new WebhookRelay(durableObjectContext, workerEnv);
  const { macBridgeSocket } = await connectOwnerTestComputers([fidiProject], []);
  fakeLinear.issuesByUuid.set(linearIssueUuid, { projectUuid: "linear-project-1", labelUuids: [] });

  const webhookResponse = await postSignedLinearWebhook(sessionCreatedWebhook());
  await webhookRelay.alarm();

  assert.equal(webhookResponse.status, 200);
  assert.deepEqual(relayedWebhookActions(macBridgeSocket), ["created"]);
});

function issueChangedWebhook() {
  return { type: "Issue", action: "update", data: { id: linearIssueUuid } };
}

function relayedPaths(bridgeSocket) {
  return bridgeSocket.sentWebhooks().map((relayedWebhook) => relayedWebhook.path);
}

function relayedMessageBody(bridgeSocket, messagePath) {
  const relayedMessage = bridgeSocket.sentWebhooks().find((relayedWebhook) => relayedWebhook.path === messagePath);

  return JSON.parse(decodedBody(relayedMessage));
}

function sendHandover(bridgeSocket, handoffDocument) {
  return webhookRelay.webSocketMessage(bridgeSocket, JSON.stringify({ type: "handover", issueUuid: linearIssueUuid, handoffDocument }));
}

function storedIssueOwner() {
  return durableObjectContext.storage.sql.exec("SELECT computer_id FROM issue_owners WHERE issue_uuid = ?", linearIssueUuid).one()?.computer_id;
}

// connectComputersWithMacOwner connects both computers, and makes the mac the owner of the issue with one agent session.
// The mac confirms the webhook of the session.
async function connectComputersWithMacOwner() {
  const ownerTestComputers = await connectOwnerTestComputers([fidiProject], [fidiProject]);
  fakeLinear.issuesByUuid.set(linearIssueUuid, { projectUuid: "linear-project-1", labelUuids: [fakeLinear.labelUuidOfComputer("mac")] });
  await postSignedLinearWebhook(sessionCreatedWebhook());
  await webhookRelay.alarm();
  await confirmRelayedWebhooks(ownerTestComputers.macBridgeSocket);

  return ownerTestComputers;
}

async function confirmRelayedWebhooks(bridgeSocket) {
  for (const relayedWebhook of bridgeSocket.sentWebhooks()) {
    await webhookRelay.webSocketMessage(bridgeSocket, JSON.stringify({ type: "ack", id: relayedWebhook.id }));
  }
}

function changeIssueLabelTo(computerName) {
  fakeLinear.issuesByUuid.get(linearIssueUuid).labelUuids = [fakeLinear.labelUuidOfComputer(computerName)];
}

const issueHandoverRequestPath = "/api/v1/relay/issue-handover-request";
const issueHandoverPath = "/api/v1/relay/issue-handover";

test("a new Computer label moves the issue with the handoff of the old computer", async () => {
  const { macBridgeSocket, linuxBridgeSocket } = await connectComputersWithMacOwner();
  changeIssueLabelTo("linux-test");

  await postSignedLinearWebhook(issueChangedWebhook());
  await webhookRelay.alarm();

  assert.deepEqual(relayedMessageBody(macBridgeSocket, issueHandoverRequestPath), { issue_uuid: linearIssueUuid });
  assert.deepEqual(fakeLinear.postedActivities.map((postedActivity) => postedActivity.content.body), ["This issue moves from mac to linux-test."]);

  await postSignedLinearWebhook(sessionPromptedWebhook("Also fix the README."));
  assert.deepEqual(relayedWebhookActions(macBridgeSocket).filter(Boolean), ["created"]);
  assert.deepEqual(relayedPaths(linuxBridgeSocket).filter((relayedPath) => relayedPath.includes("relay")), []);

  await sendHandover(macBridgeSocket, "The tests pass. The README is next.");

  assert.deepEqual(relayedPaths(linuxBridgeSocket).slice(-2), [issueHandoverPath, "/api/v1/webhooks/linear/claude"]);
  assert.deepEqual(relayedMessageBody(linuxBridgeSocket, issueHandoverPath), {
    issue_uuid: linearIssueUuid,
    handoff_document: "The tests pass. The README is next.",
  });
  assert.equal(storedIssueOwner(), "computer-linux");
  assert.equal(
    fakeLinear.postedActivities[1].content.body,
    "linux-test works on this issue now. It starts from the handoff of the old computer. Write a message here to continue the work.",
  );
  assert.equal(fakeLinear.postedActivities[1].content.type, "response");

  await postSignedLinearWebhook(sessionPromptedWebhook("Thanks."));
  assert.equal(JSON.parse(relayedBodies(linuxBridgeSocket).at(-1)).agentActivity.content.body, "Thanks.");
});

test("the label that the relay adds itself does not move the issue", async () => {
  const { macBridgeSocket } = await connectComputersWithMacOwner();

  await postSignedLinearWebhook(issueChangedWebhook());
  await webhookRelay.alarm();

  assert.deepEqual(relayedPaths(macBridgeSocket).filter((relayedPath) => relayedPath === issueHandoverRequestPath), []);
  assert.equal(storedIssueOwner(), "computer-mac");
});

test("an issue without a Computer label keeps its owner", async () => {
  await connectComputersWithMacOwner();
  fakeLinear.issuesByUuid.get(linearIssueUuid).labelUuids = [];

  await postSignedLinearWebhook(issueChangedWebhook());
  await webhookRelay.alarm();

  assert.equal(storedIssueOwner(), "computer-mac");
});

test("an offline old computer gets the request later, and the issue moves at once", async () => {
  const { macBridgeSocket, linuxBridgeSocket } = await connectComputersWithMacOwner();
  macBridgeSocket.close(1000, "the mac sleeps");
  changeIssueLabelTo("linux-test");

  await postSignedLinearWebhook(issueChangedWebhook());
  await webhookRelay.alarm();

  assert.equal(storedIssueOwner(), "computer-linux");
  assert.deepEqual(relayedMessageBody(linuxBridgeSocket, issueHandoverPath), { issue_uuid: linearIssueUuid, handoff_document: "" });

  const { bridgeSocket: newMacBridgeSocket } = await connectBridge(undefined, macComputer);
  assert.deepEqual(relayedPaths(newMacBridgeSocket), [issueHandoverRequestPath]);
});

test("the move ends without a handoff when the old computer does not answer in time", async () => {
  const { linuxBridgeSocket } = await connectComputersWithMacOwner();
  changeIssueLabelTo("linux-test");
  await postSignedLinearWebhook(issueChangedWebhook());
  await webhookRelay.alarm();

  const issueMoveEndsAtMs = durableObjectContext.storage.sql.exec("SELECT ends_at_ms FROM issue_moves").one().ends_at_ms;
  assert.equal(durableObjectContext.alarmTimes.at(-1), issueMoveEndsAtMs);
  assert.equal(storedIssueOwner(), "computer-mac");

  durableObjectContext.storage.sql.exec("UPDATE issue_moves SET ends_at_ms = ?", Date.now() - 1);
  await webhookRelay.alarm();

  assert.equal(storedIssueOwner(), "computer-linux");
  assert.deepEqual(relayedMessageBody(linuxBridgeSocket, issueHandoverPath).handoff_document, "");
});

test("a webhook that the old computer did not confirm goes to the new computer after the handoff", async () => {
  const { macBridgeSocket, linuxBridgeSocket } = await connectComputersWithMacOwner();
  await postSignedLinearWebhook(sessionPromptedWebhook("Not confirmed yet."));
  changeIssueLabelTo("linux-test");

  await postSignedLinearWebhook(issueChangedWebhook());
  await webhookRelay.alarm();
  await sendHandover(macBridgeSocket, "handoff");

  assert.deepEqual(relayedPaths(linuxBridgeSocket).slice(-2), [issueHandoverPath, "/api/v1/webhooks/linear/claude"]);
  assert.equal(JSON.parse(relayedBodies(linuxBridgeSocket).at(-1)).agentActivity.content.body, "Not confirmed yet.");

  const { bridgeSocket: newMacBridgeSocket } = await connectBridge(undefined, macComputer);
  assert.ok(!relayedBodies(newMacBridgeSocket).some((relayedBody) => relayedBody.includes("Not confirmed yet.")));
});

test("a new session during the move waits, and goes to the new computer", async () => {
  const { macBridgeSocket, linuxBridgeSocket } = await connectComputersWithMacOwner();
  changeIssueLabelTo("linux-test");
  await postSignedLinearWebhook(issueChangedWebhook());
  await webhookRelay.alarm();

  const newSessionWebhook = sessionCreatedWebhook();
  newSessionWebhook.agentSession.id = "agent-session-2";
  await postSignedLinearWebhook(newSessionWebhook);
  await webhookRelay.alarm();
  assert.deepEqual(relayedWebhookActions(linuxBridgeSocket).filter(Boolean), []);

  await sendHandover(macBridgeSocket, "handoff");

  assert.deepEqual(relayedPaths(linuxBridgeSocket).slice(-2), [issueHandoverPath, "/api/v1/webhooks/linear/claude"]);
  assert.equal(JSON.parse(relayedBodies(linuxBridgeSocket).at(-1)).agentSession.id, "agent-session-2");
});

test("a handover from another computer than the old owner changes nothing", async () => {
  const { linuxBridgeSocket } = await connectComputersWithMacOwner();
  changeIssueLabelTo("linux-test");
  await postSignedLinearWebhook(issueChangedWebhook());
  await webhookRelay.alarm();

  await sendHandover(linuxBridgeSocket, "a handoff from the wrong computer");

  assert.equal(storedIssueOwner(), "computer-mac");
});

test("an Issue webhook of the Codex app also moves the issue, and both copies make one move", async () => {
  const { macBridgeSocket } = await connectComputersWithMacOwner();
  workerEnv.LINEAR_CODEX_WEBHOOK_SECRET = "codex-webhook-secret";
  changeIssueLabelTo("linux-test");

  await postSignedLinearWebhook(issueChangedWebhook());
  const issueWebhookBody = JSON.stringify(issueChangedWebhook());
  await postWebhook("/api/v1/webhooks/linear/codex", issueWebhookBody, {
    "Linear-Signature": createHmac("sha256", "codex-webhook-secret").update(issueWebhookBody).digest("hex"),
  });
  await webhookRelay.alarm();

  assert.deepEqual(relayedPaths(macBridgeSocket).filter((relayedPath) => relayedPath === issueHandoverRequestPath), [issueHandoverRequestPath]);
});

test("a stop during the move waits, and goes to the new computer", async () => {
  const { macBridgeSocket, linuxBridgeSocket } = await connectComputersWithMacOwner();
  changeIssueLabelTo("linux-test");
  await postSignedLinearWebhook(issueChangedWebhook());
  await webhookRelay.alarm();

  await postSignedLinearWebhook(sessionPromptedWebhook("", "stop"));
  await sendHandover(macBridgeSocket, "handoff");

  assert.equal(JSON.parse(relayedBodies(linuxBridgeSocket).at(-1)).agentActivity.signal, "stop");
  assert.equal(storedIssueOwner(), "computer-linux");
});

test("an issue that moves to a completed state goes to every computer, and its Computer label is checked", async () => {
  const { macBridgeSocket, linuxBridgeSocket } = await connectComputersWithMacOwner();
  changeIssueLabelTo("linux-test");

  await postSignedLinearWebhook(issueFinishedWebhook("completed"));
  await webhookRelay.alarm();

  assert.deepEqual(relayedLinearIssueStateTypes(macBridgeSocket), ["completed"]);
  assert.deepEqual(relayedLinearIssueStateTypes(linuxBridgeSocket), ["completed"]);
  assert.deepEqual(relayedPaths(macBridgeSocket).filter((relayedPath) => relayedPath === issueHandoverRequestPath), [issueHandoverRequestPath]);
});

test("an issue that moves to a canceled state goes to every computer", async () => {
  const { macBridgeSocket, linuxBridgeSocket } = await connectComputersWithMacOwner();

  await postSignedLinearWebhook(issueFinishedWebhook("canceled"));

  assert.deepEqual(relayedLinearIssueStateTypes(macBridgeSocket), ["canceled"]);
  assert.deepEqual(relayedLinearIssueStateTypes(linuxBridgeSocket), ["canceled"]);
});

test("an issue that moves to a started state, or that changes without a state change, goes to no computer", async () => {
  const { macBridgeSocket, linuxBridgeSocket } = await connectComputersWithMacOwner();
  const completedIssueWithNewTitle = issueFinishedWebhook("completed");
  completedIssueWithNewTitle.updatedFrom = { title: "Old title" };

  await postSignedLinearWebhook(issueFinishedWebhook("started"));
  await postSignedLinearWebhook(completedIssueWithNewTitle);

  assert.deepEqual(relayedLinearIssueStateTypes(macBridgeSocket), []);
  assert.deepEqual(relayedLinearIssueStateTypes(linuxBridgeSocket), []);
});

// issueFinishedWebhook moves the issue from the started state to a state of stateType.
function issueFinishedWebhook(stateType) {
  return {
    type: "Issue",
    action: "update",
    data: { id: linearIssueUuid, identifier: "PER-12", state: { id: `state-${stateType}`, type: stateType } },
    updatedFrom: { stateId: "state-started" },
  };
}

// relayedLinearIssueStateTypes returns the state types of the Issue webhooks that the bridge got.
function relayedLinearIssueStateTypes(bridgeSocket) {
  return relayedBodies(bridgeSocket)
    .map((relayedBody) => JSON.parse(relayedBody))
    .filter((relayedWebhook) => relayedWebhook.type === "Issue")
    .map((relayedWebhook) => relayedWebhook.data.state.type);
}

function requestComputers(requestMethod, requestPath, authorizationHeader = `Bearer ${relaySecret}`) {
  return webhookRelayWorker.fetch(
    new Request(`https://relay.example.workers.dev${requestPath}`, {
      method: requestMethod,
      headers: { Authorization: authorizationHeader },
    }),
    workerEnv,
  );
}

test("the relay lists the computers with their projects and connection", async () => {
  await registerComputer(linuxComputer, [fidiProject]);
  await connectBridge(undefined, macComputer);

  const listResponse = await requestComputers("GET", "/relay/computers");
  const { computers } = await listResponse.json();

  assert.equal(listResponse.status, 200);
  assert.deepEqual(
    computers.map((computer) => [computer.id, computer.name, computer.connected, computer.projects]),
    [
      ["computer-linux", "linux-test", false, [fidiProject]],
      ["computer-mac", "mac", true, []],
    ],
  );
  assert.equal(typeof computers[0].lastSeenAtMs, "number");
});

test("the relay refuses the computer paths without the relay secret", async () => {
  const listResponse = await requestComputers("GET", "/relay/computers", "Bearer wrong-secret");
  const removeResponse = await requestComputers("DELETE", "/relay/computers/computer-mac", "");

  assert.equal(listResponse.status, 401);
  assert.equal(removeResponse.status, 401);
});

test("a removed computer is closed, refused, and loses its label", async () => {
  const { bridgeSocket: macBridgeSocket } = await connectBridge(undefined, macComputer);
  await connectBridge(undefined, linuxComputer);
  await webhookRelay.alarm();

  const removeResponse = await requestComputers("DELETE", "/relay/computers/computer-mac");
  await webhookRelay.alarm();

  assert.equal(removeResponse.status, 204);
  assert.equal(macBridgeSocket.closeEvent.closeCode, 4001);
  assert.deepEqual(storedComputers().map((storedComputer) => storedComputer.name), ["linux-test"]);
  assert.deepEqual(fakeLinear.labelNames(), ["linux-test"]);

  const { connectResponse } = await connectBridge(undefined, macComputer);
  assert.equal(connectResponse.status, 403);
});

test("the relay deletes the Computer labels after the last computer is removed, and does not create them again", async () => {
  await connectBridge(undefined, macComputer);
  await webhookRelay.alarm();

  await requestComputers("DELETE", "/relay/computers/computer-mac");
  await webhookRelay.alarm();
  const deleteLabelsResponse = await requestComputers("DELETE", "/relay/computer-labels");
  await webhookRelay.alarm();

  assert.equal(deleteLabelsResponse.status, 204);
  assert.equal(fakeLinear.labelGroup, null);
});

test("the relay refuses to delete the Computer labels while it has a computer", async () => {
  await connectBridge(undefined, macComputer);
  await webhookRelay.alarm();

  const deleteLabelsResponse = await requestComputers("DELETE", "/relay/computer-labels");
  const deleteLabelsWithoutSecretResponse = await requestComputers("DELETE", "/relay/computer-labels", "");

  assert.equal(deleteLabelsResponse.status, 409);
  assert.equal(deleteLabelsWithoutSecretResponse.status, 401);
  assert.deepEqual(fakeLinear.labelNames(), ["mac"]);
});

test("the relay answers 404 when it removes an unknown computer", async () => {
  const removeResponse = await requestComputers("DELETE", "/relay/computers/computer-unknown");

  assert.equal(removeResponse.status, 404);
});

test("the unconfirmed webhooks of a removed computer are dropped", async () => {
  const { bridgeSocket: macBridgeSocket } = await connectBridge(undefined, macComputer);
  await sendProjects(macBridgeSocket, [fidiProject]);
  await postWebhook("/api/v1/webhooks/github", githubWebhookBody("davidh16/fidi", "first"));

  await requestComputers("DELETE", "/relay/computers/computer-mac");

  assert.equal(storedRecipientCount(), 0);
  assert.equal(storedWebhookCount(), 0);
});

test("an issue of a removed computer gets a new owner at its next webhook", async () => {
  const { linuxBridgeSocket } = await connectComputersWithMacOwner();

  await requestComputers("DELETE", "/relay/computers/computer-mac");
  await postSignedLinearWebhook(sessionPromptedWebhook("Continue on the other computer."));
  await webhookRelay.alarm();

  assert.equal(storedIssueOwner(), "computer-linux");
  assert.equal(JSON.parse(relayedBodies(linuxBridgeSocket).at(-1)).agentActivity.content.body, "Continue on the other computer.");
});

test("a move from a removed computer ends at once on the new computer", async () => {
  const { linuxBridgeSocket } = await connectComputersWithMacOwner();
  changeIssueLabelTo("linux-test");
  await postSignedLinearWebhook(issueChangedWebhook());
  await webhookRelay.alarm();

  await requestComputers("DELETE", "/relay/computers/computer-mac");

  assert.equal(storedIssueOwner(), "computer-linux");
  assert.deepEqual(relayedMessageBody(linuxBridgeSocket, issueHandoverPath), { issue_uuid: linearIssueUuid, handoff_document: "" });
});

test("a move to a removed computer goes back to the old computer", async () => {
  const { macBridgeSocket } = await connectComputersWithMacOwner();
  changeIssueLabelTo("linux-test");
  await postSignedLinearWebhook(issueChangedWebhook());
  await webhookRelay.alarm();

  await requestComputers("DELETE", "/relay/computers/computer-linux");
  await sendHandover(macBridgeSocket, "");

  assert.equal(storedIssueOwner(), "computer-mac");
});
