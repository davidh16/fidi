// The Worker receives the webhooks of Linear and GitHub, and keeps them in one Durable Object.
// Each computer that runs the bridge connects out to the Durable Object over a WebSocket, and confirms each webhook that it handled.
// The Durable Object keeps the registry of the computers, and keeps one Linear label for each computer.

const webhookPathPattern = /^\/api\/v1\/webhooks\/(linear\/(claude|codex)|github)$/;
const githubWebhookPath = "/api/v1/webhooks/github";
const linearWebhookPathPattern = /^\/api\/v1\/webhooks\/linear\/(claude|codex)$/;
const bridgeConnectPath = "/relay/connect";
// GET lists the computers. DELETE on the path of one computer removes it.
const computersPath = "/relay/computers";
const computerPathPattern = /^\/relay\/computers\/([A-Za-z0-9-]{1,64})$/;
const computerLabelsPath = "/relay/computer-labels";
const webhookRelayObjectName = "webhook-relay";

// The largest webhook body that the relay stores.
const maxStoredWebhookBodyBytes = 1_900_000;
const webhookRetentionMs = 7 * 24 * 60 * 60 * 1000;

const bridgeReplacedCloseCode = 4000;
const computerRemovedCloseCode = 4001;

const computerIdHeaderName = "X-Fidi-Computer-Id";
const computerNameHeaderName = "X-Fidi-Computer-Name";
const computerIdPattern = /^[A-Za-z0-9-]{1,64}$/;
// A computer name is also the name of its label in Linear.
const computerNamePattern = /^[a-z0-9][a-z0-9-]{0,39}$/;

// The relay refuses a connection with these statuses. The bridge stops reconnecting after them.
const missingComputerIdentityStatus = 400;
const removedComputerStatus = 403;
const takenComputerNameStatus = 409;

// The order in which the relay picks the Linear app that writes the labels.
const linearAgentKinds = ["claude", "codex"];

const linearTokenURL = "https://api.linear.app/oauth/token";
const linearGraphqlURL = "https://api.linear.app/graphql";
// Must be the same scopes as the bridge asks for.
const linearClientCredentialsScope = "read,write,app:assignable,app:mentionable";
const linearAccessTokenRenewalMarginMs = 60 * 60 * 1000;
const linearRequestTimeoutMs = 5000;

// The label group whose labels name the computer that works on an issue. An issue has at most one label of the group.
const computerLabelGroupName = "Computer";
const computerLabelGroupDescription = "The computer that runs the agent of this issue. Fidi sets it.";

const ownerQuestionText = "Which computer should work on this issue?";

// An issue that moves to a Linear state of one of these types no longer blocks other issues.
const finishedIssueStateTypes = ["completed", "canceled"];

// The relay stores these messages for a computer like webhooks. The bridge handles them on these paths.
const issueHandoverRequestPath = "/api/v1/relay/issue-handover-request";
const issueHandoverPath = "/api/v1/relay/issue-handover";
const issueHandoverWaitMs = 10 * 60 * 1000;

// The states of an agent session in the table agent_sessions.
const decidingSessionState = "deciding";
const askedSessionState = "asked";
const ownedSessionState = "owned";
const movingSessionState = "moving";

const pingMessage = "ping";
const pongMessage = "pong";

// The relay drops these headers before it sends a webhook to the bridge.
const droppedHeaderNamesAndPrefixes = ["cf-", "x-forwarded-", "x-real-ip", "host", "content-length", "connection", "accept-encoding"];

export default {
  async fetch(request, env) {
    const requestPath = new URL(request.url).pathname;
    const webhookRelay = env.WEBHOOK_RELAY.get(env.WEBHOOK_RELAY.idFromName(webhookRelayObjectName));

    const pathIsForBridge =
      requestPath === bridgeConnectPath ||
      requestPath === computersPath ||
      requestPath === computerLabelsPath ||
      computerPathPattern.test(requestPath);

    if (requestPath === bridgeConnectPath && request.headers.get("Upgrade") !== "websocket") {
      return new Response("A WebSocket upgrade is required.", { status: 426 });
    }

    if (pathIsForBridge) {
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
  constructor(ctx, env) {
    this.ctx = ctx;
    this.env = env;

    this.ctx.storage.sql.exec(`CREATE TABLE IF NOT EXISTS computers (
      id TEXT PRIMARY KEY,
      name TEXT NOT NULL UNIQUE,
      projects_json TEXT NOT NULL DEFAULT '[]',
      last_seen_at_ms INTEGER NOT NULL,
      linear_label_uuid TEXT
    )`);

    // linear_access_tokens holds the token of the Linear app of each agent, and the time at which it expires.
    this.ctx.storage.sql.exec(`CREATE TABLE IF NOT EXISTS linear_access_tokens (
      agent_kind TEXT PRIMARY KEY,
      access_token TEXT NOT NULL,
      expires_at_ms INTEGER NOT NULL
    )`);

    this.ctx.storage.sql.exec(`CREATE TABLE IF NOT EXISTS removed_computers (
      id TEXT PRIMARY KEY,
      removed_at_ms INTEGER NOT NULL
    )`);

    // removed_computer_labels holds the Linear labels of removed computers until the alarm deletes them.
    this.ctx.storage.sql.exec(`CREATE TABLE IF NOT EXISTS removed_computer_labels (
      linear_label_uuid TEXT PRIMARY KEY
    )`);

    // A webhook with a waiting_session_uuid waits until the relay knows the owner computer of its agent session.
    this.ctx.storage.sql.exec(`CREATE TABLE IF NOT EXISTS relayed_webhooks (
      id INTEGER PRIMARY KEY AUTOINCREMENT,
      path TEXT NOT NULL,
      headers_json TEXT NOT NULL,
      body BLOB NOT NULL,
      received_at_ms INTEGER NOT NULL,
      waiting_session_uuid TEXT
    )`);

    // A relay from before the owner rules has the table without this column.
    const relayedWebhookColumns = this.ctx.storage.sql.exec("PRAGMA table_info(relayed_webhooks)").toArray();
    if (!relayedWebhookColumns.some((relayedWebhookColumn) => relayedWebhookColumn.name === "waiting_session_uuid")) {
      this.ctx.storage.sql.exec("ALTER TABLE relayed_webhooks ADD COLUMN waiting_session_uuid TEXT");
    }

    // state is "deciding" while the relay reads the issue, "asked" while it waits for the answer, "owned" after,
    // and "moving" while the issue moves to another computer.
    // answer_text holds the answer to the question until the alarm reads it.
    this.ctx.storage.sql.exec(`CREATE TABLE IF NOT EXISTS agent_sessions (
      session_uuid TEXT PRIMARY KEY,
      agent_kind TEXT NOT NULL,
      issue_uuid TEXT NOT NULL,
      state TEXT NOT NULL,
      answer_text TEXT,
      created_at_ms INTEGER NOT NULL
    )`);

    // issue_owners holds the computer that works on each issue. Each agent session of the issue goes to it.
    this.ctx.storage.sql.exec(`CREATE TABLE IF NOT EXISTS issue_owners (
      issue_uuid TEXT PRIMARY KEY,
      computer_id TEXT NOT NULL
    )`);

    // webhook_recipients holds the computers that did not confirm a webhook yet.
    this.ctx.storage.sql.exec(`CREATE TABLE IF NOT EXISTS webhook_recipients (
      webhook_id INTEGER NOT NULL,
      computer_id TEXT NOT NULL,
      PRIMARY KEY (webhook_id, computer_id)
    )`);

    // issue_label_checks holds the issues whose Computer label the alarm compares with the owner.
    this.ctx.storage.sql.exec(`CREATE TABLE IF NOT EXISTS issue_label_checks (
      issue_uuid TEXT PRIMARY KEY
    )`);

    // issue_moves holds the issues that move to another computer. The move ends at the handoff, or at ends_at_ms.
    this.ctx.storage.sql.exec(`CREATE TABLE IF NOT EXISTS issue_moves (
      issue_uuid TEXT PRIMARY KEY,
      from_computer_id TEXT NOT NULL,
      to_computer_id TEXT NOT NULL,
      ends_at_ms INTEGER NOT NULL
    )`);

    // The Durable Object answers the pings of the bridge without waking up.
    this.ctx.setWebSocketAutoResponse(new WebSocketRequestResponsePair(pingMessage, pongMessage));
  }

  async fetch(request) {
    const requestPath = new URL(request.url).pathname;

    if (requestPath === bridgeConnectPath) {
      return this.connectBridge(request.headers.get(computerIdHeaderName) ?? "", request.headers.get(computerNameHeaderName) ?? "");
    }

    if (requestPath === computersPath && request.method === "GET") {
      return Response.json({ computers: this.listComputers() });
    }

    const pathComputerId = computerPathPattern.exec(requestPath)?.[1];
    if (pathComputerId && request.method === "DELETE") {
      return this.removeComputer(pathComputerId);
    }

    if (requestPath === computerLabelsPath && request.method === "DELETE") {
      return this.deleteComputerLabels();
    }

    if (requestPath === computersPath || requestPath === computerLabelsPath || pathComputerId) {
      return new Response("Method not allowed.", { status: 405 });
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

    this.deleteOldWebhooks(receivedAtMs - webhookRetentionMs);

    const linearAgentKind = linearWebhookPathPattern.exec(webhookPath)?.[1];
    let linearWebhookSecret;
    let webhookRouting;

    if (linearAgentKind) {
      linearWebhookSecret = this.env?.[`LINEAR_${linearAgentKind.toUpperCase()}_WEBHOOK_SECRET`];
    }

    // Without the webhook secret of the agent, the webhook goes to every computer.
    if (linearWebhookSecret) {
      const signatureIsValid = await linearSignatureIsValid(linearWebhookSecret, request.headers.get("linear-signature") ?? "", webhookBody);
      if (!signatureIsValid) {
        return new Response("The Linear signature is not valid.", { status: 401 });
      }

      webhookRouting = this.routeLinearWebhook(linearAgentKind, parsedJsonOrNull(webhookBody));
    } else {
      webhookRouting = { recipientComputerIds: this.webhookRecipientComputerIds(webhookPath, webhookBody), waitingSessionUuid: null };
    }

    const { recipientComputerIds, waitingSessionUuid } = webhookRouting;
    if (recipientComputerIds.length === 0 && !waitingSessionUuid) {
      return new Response(null, { status: 200 });
    }

    this.insertRelayedWebhook(
      {
        path: webhookPath,
        headers_json: webhookHeadersJson,
        body: webhookBody,
        received_at_ms: receivedAtMs,
        waiting_session_uuid: waitingSessionUuid,
      },
      recipientComputerIds,
    );

    // The alarm decides the owner computer.
    if (waitingSessionUuid) {
      this.ctx.storage.setAlarm(Date.now());
    }

    return new Response(null, { status: 200 });
  }

  insertRelayedWebhook(relayedWebhook, recipientComputerIds) {
    const storedWebhook = this.ctx.storage.sql.exec(
      "INSERT INTO relayed_webhooks (path, headers_json, body, received_at_ms, waiting_session_uuid) VALUES (?, ?, ?, ?, ?) RETURNING id",
      relayedWebhook.path,
      relayedWebhook.headers_json,
      relayedWebhook.body,
      relayedWebhook.received_at_ms,
      relayedWebhook.waiting_session_uuid ?? null,
    ).one();

    for (const recipientComputerId of recipientComputerIds) {
      this.ctx.storage.sql.exec("INSERT INTO webhook_recipients (webhook_id, computer_id) VALUES (?, ?)", storedWebhook.id, recipientComputerId);
    }

    const webhookMessage = relayedWebhookMessage({ ...relayedWebhook, id: storedWebhook.id });

    for (const recipientComputerId of recipientComputerIds) {
      this.sendToConnectedBridges(recipientComputerId, webhookMessage);
    }

    return storedWebhook.id;
  }

  sendToConnectedBridges(computerId, bridgeMessage) {
    for (const bridgeSocket of this.ctx.getWebSockets(computerId)) {
      sendToBridgeOrIgnore(bridgeSocket, bridgeMessage);
    }
  }

  deleteOldWebhooks(oldestKeptAtMs) {
    this.ctx.storage.sql.exec(
      "DELETE FROM webhook_recipients WHERE webhook_id IN (SELECT id FROM relayed_webhooks WHERE received_at_ms < ?)",
      oldestKeptAtMs,
    );
    this.ctx.storage.sql.exec("DELETE FROM relayed_webhooks WHERE received_at_ms < ?", oldestKeptAtMs);
    this.ctx.storage.sql.exec("DELETE FROM agent_sessions WHERE state != ? AND created_at_ms < ?", ownedSessionState, oldestKeptAtMs);
  }

  // routeLinearWebhook returns the computers that get a signed Linear webhook, or the agent session whose owner it waits for.
  routeLinearWebhook(agentKind, linearWebhook) {
    const routingToEveryComputer = { recipientComputerIds: this.allComputerIds(), waitingSessionUuid: null };
    const routingToNoComputer = { recipientComputerIds: [], waitingSessionUuid: null };
    const sessionUuid = linearWebhook?.agentSession?.id;

    // The alarm compares the Computer label of a changed issue with its owner.
    // Only a move to a finished state goes to every computer, because a blocked issue can be on any computer.
    if (linearWebhook?.type === "Issue" && typeof linearWebhook.data?.id === "string") {
      this.ctx.storage.sql.exec("INSERT INTO issue_label_checks (issue_uuid) VALUES (?) ON CONFLICT (issue_uuid) DO NOTHING", linearWebhook.data.id);
      this.ctx.storage.setAlarm(Date.now());

      return isIssueFinished(linearWebhook) ? routingToEveryComputer : routingToNoComputer;
    }

    if (linearWebhook?.type !== "AgentSessionEvent" || typeof sessionUuid !== "string") {
      return routingToEveryComputer;
    }

    if (linearWebhook.action === "created") {
      const issueUuid = linearWebhook.agentSession.issue?.id;
      if (typeof issueUuid !== "string") {
        return routingToEveryComputer;
      }

      this.ctx.storage.sql.exec(
        `INSERT INTO agent_sessions (session_uuid, agent_kind, issue_uuid, state, created_at_ms) VALUES (?, ?, ?, ?, ?)
         ON CONFLICT (session_uuid) DO NOTHING`,
        sessionUuid,
        agentKind,
        issueUuid,
        decidingSessionState,
        Date.now(),
      );

      return { recipientComputerIds: [], waitingSessionUuid: sessionUuid };
    }

    const agentSession = this.queryFirstRow("SELECT state, issue_uuid FROM agent_sessions WHERE session_uuid = ?", sessionUuid);

    // A session that started before the relay had owner rules has no row.
    if (!agentSession) {
      return routingToEveryComputer;
    }

    if (agentSession.state === ownedSessionState) {
      const issueOwner = this.queryFirstRow("SELECT computer_id FROM issue_owners WHERE issue_uuid = ?", agentSession.issue_uuid);

      if (issueOwner) {
        return { recipientComputerIds: [issueOwner.computer_id], waitingSessionUuid: null };
      }

      // The owner of the issue was removed. The alarm decides a new owner, and the webhook waits for it.
      this.ctx.storage.sql.exec("UPDATE agent_sessions SET state = ? WHERE session_uuid = ?", decidingSessionState, sessionUuid);
      this.ctx.storage.setAlarm(Date.now());

      return { recipientComputerIds: [], waitingSessionUuid: sessionUuid };
    }

    // During a move, each webhook of the session waits, also a stop.
    if (agentSession.state === movingSessionState) {
      return { recipientComputerIds: [], waitingSessionUuid: sessionUuid };
    }

    const agentActivity = linearWebhook.agentActivity;

    if (agentActivity?.signal === "stop") {
      this.forgetWaitingSession(sessionUuid);
      return routingToNoComputer;
    }

    // After the question, the next message of the person is the answer. No computer gets it.
    if (agentSession.state === askedSessionState) {
      const answerText = agentActivity?.content?.body ?? agentActivity?.body ?? "";
      this.ctx.storage.sql.exec("UPDATE agent_sessions SET answer_text = ? WHERE session_uuid = ?", answerText, sessionUuid);
      this.ctx.storage.setAlarm(Date.now());

      return routingToNoComputer;
    }

    return { recipientComputerIds: [], waitingSessionUuid: sessionUuid };
  }

  allComputerIds() {
    return this.ctx.storage.sql.exec("SELECT id FROM computers ORDER BY id").toArray().map((computer) => computer.id);
  }

  forgetWaitingSession(sessionUuid) {
    this.ctx.storage.sql.exec("DELETE FROM relayed_webhooks WHERE waiting_session_uuid = ?", sessionUuid);
    this.ctx.storage.sql.exec("DELETE FROM agent_sessions WHERE session_uuid = ?", sessionUuid);
  }

  // A GitHub webhook goes to each computer that has a project with its repository. An unsigned Linear webhook goes to each computer.
  webhookRecipientComputerIds(webhookPath, webhookBody) {
    const computers = this.ctx.storage.sql.exec("SELECT id, projects_json FROM computers ORDER BY id").toArray();

    if (webhookPath !== githubWebhookPath) {
      return computers.map((computer) => computer.id);
    }

    const githubRepository = githubWebhookRepository(webhookBody);

    return computers
      .filter((computer) => JSON.parse(computer.projects_json).some((computerProject) => computerProject.githubRepository.toLowerCase() === githubRepository))
      .map((computer) => computer.id);
  }

  listComputers() {
    return this.ctx.storage.sql.exec("SELECT id, name, projects_json, last_seen_at_ms FROM computers ORDER BY name").toArray()
      .map((computer) => ({
        id: computer.id,
        name: computer.name,
        projects: JSON.parse(computer.projects_json),
        connected: this.ctx.getWebSockets(computer.id).length > 0,
        lastSeenAtMs: computer.last_seen_at_ms,
      }));
  }

  // removeComputer deletes the computer from the registry, and refuses its connections from then on.
  // Its moves end, its unconfirmed webhooks are dropped, and its issues get a new owner at their next webhook.
  async removeComputer(computerId) {
    const removedComputer = this.queryFirstRow("SELECT id, name, linear_label_uuid FROM computers WHERE id = ?", computerId);
    if (!removedComputer) {
      return new Response("No computer has this ID.", { status: 404 });
    }

    this.ctx.storage.sql.exec(
      "INSERT INTO removed_computers (id, removed_at_ms) VALUES (?, ?) ON CONFLICT (id) DO NOTHING",
      computerId,
      Date.now(),
    );
    this.ctx.storage.sql.exec("DELETE FROM computers WHERE id = ?", computerId);

    // A move to the removed computer goes back to the old computer.
    this.ctx.storage.sql.exec("UPDATE issue_moves SET to_computer_id = from_computer_id WHERE to_computer_id = ?", computerId);

    // A move from the removed computer ends with no handoff, and takes its unconfirmed webhooks of the issue along.
    const issueMovesFromComputer = this.ctx.storage.sql.exec("SELECT issue_uuid FROM issue_moves WHERE from_computer_id = ?", computerId).toArray();

    for (const issueMove of issueMovesFromComputer) {
      await this.finishIssueMove(issueMove.issue_uuid, "");
    }

    this.ctx.storage.sql.exec("DELETE FROM issue_owners WHERE computer_id = ?", computerId);
    this.ctx.storage.sql.exec("DELETE FROM webhook_recipients WHERE computer_id = ?", computerId);
    this.deleteWebhooksWithoutRecipients();

    if (removedComputer.linear_label_uuid) {
      this.ctx.storage.sql.exec(
        "INSERT INTO removed_computer_labels (linear_label_uuid) VALUES (?) ON CONFLICT DO NOTHING",
        removedComputer.linear_label_uuid,
      );
      this.ctx.storage.setAlarm(Date.now());
    }

    for (const bridgeSocket of this.ctx.getWebSockets(computerId)) {
      bridgeSocket.close(computerRemovedCloseCode, "This computer was removed from the relay.");
    }

    return new Response(null, { status: 204 });
  }

  // connectBridge registers the computer, accepts its bridge, and sends it every stored webhook in the order of arrival.
  // A new connection of a computer replaces its old one.
  connectBridge(computerId, computerName) {
    if (!computerIdPattern.test(computerId) || !computerNamePattern.test(computerName)) {
      return new Response("The bridge sent no valid computer ID and name. Update Fidi.", { status: missingComputerIdentityStatus });
    }

    const removedComputer = this.queryFirstRow("SELECT id FROM removed_computers WHERE id = ?", computerId);
    if (removedComputer) {
      return new Response("This computer was removed from the relay. Import the settings again to join.", { status: removedComputerStatus });
    }

    const computerWithName = this.queryFirstRow("SELECT id FROM computers WHERE name = ?", computerName);
    if (computerWithName && computerWithName.id !== computerId) {
      return new Response(`Another computer has the name "${computerName}". Choose another name.`, { status: takenComputerNameStatus });
    }

    this.ctx.storage.sql.exec(
      `INSERT INTO computers (id, name, last_seen_at_ms) VALUES (?, ?, ?)
       ON CONFLICT (id) DO UPDATE SET name = excluded.name, last_seen_at_ms = excluded.last_seen_at_ms`,
      computerId,
      computerName,
      Date.now(),
    );

    // The alarm creates or renames the Linear label of the computer.
    this.ctx.storage.setAlarm(Date.now());

    for (const oldBridgeSocket of this.ctx.getWebSockets(computerId)) {
      oldBridgeSocket.close(bridgeReplacedCloseCode, "A new bridge connection replaced this one.");
    }

    const [bridgeClientSocket, bridgeServerSocket] = Object.values(new WebSocketPair());
    this.ctx.acceptWebSocket(bridgeServerSocket, [computerId]);
    bridgeServerSocket.serializeAttachment({ computerId });

    for (const storedWebhook of this.pendingWebhooksOfComputer(computerId)) {
      sendToBridgeOrIgnore(bridgeServerSocket, relayedWebhookMessage(storedWebhook));
    }

    return new Response(null, { status: 101, webSocket: bridgeClientSocket });
  }

  // The bridge sends {"type":"ack","id":N} after it handled webhook N,
  // and {"type":"projects","projects":[{"linearProjectUuid":"...","githubRepository":"owner/name"}]} with the projects of its computer,
  // and {"type":"handover","issueUuid":"...","handoffDocument":"..."} after it stopped the work on an issue that moves away.
  async webSocketMessage(bridgeSocket, bridgeMessage) {
    let parsedBridgeMessage;
    try {
      parsedBridgeMessage = JSON.parse(bridgeMessage);
    } catch {
      return;
    }

    // A webhook stays until each of its computers confirmed it.
    if (parsedBridgeMessage?.type === "ack" && Number.isInteger(parsedBridgeMessage.id)) {
      this.ctx.storage.sql.exec(
        "DELETE FROM webhook_recipients WHERE webhook_id = ? AND computer_id = ?",
        parsedBridgeMessage.id,
        connectedComputerId(bridgeSocket),
      );
      this.deleteWebhooksWithoutRecipients();
    }

    if (parsedBridgeMessage?.type === "projects" && isListOfComputerProjects(parsedBridgeMessage.projects)) {
      const computerProjects = parsedBridgeMessage.projects.map((computerProject) => ({
        linearProjectUuid: computerProject.linearProjectUuid,
        githubRepository: computerProject.githubRepository,
      }));

      this.ctx.storage.sql.exec(
        "UPDATE computers SET projects_json = ?, last_seen_at_ms = ? WHERE id = ?",
        JSON.stringify(computerProjects),
        Date.now(),
        connectedComputerId(bridgeSocket),
      );
    }

    if (parsedBridgeMessage?.type === "handover" && typeof parsedBridgeMessage.issueUuid === "string") {
      const issueMove = this.queryFirstRow("SELECT from_computer_id FROM issue_moves WHERE issue_uuid = ?", parsedBridgeMessage.issueUuid);

      // A handover after the end of the move changes nothing.
      if (issueMove?.from_computer_id === connectedComputerId(bridgeSocket)) {
        const handoffDocument = typeof parsedBridgeMessage.handoffDocument === "string" ? parsedBridgeMessage.handoffDocument : "";
        await this.finishIssueMove(parsedBridgeMessage.issueUuid, handoffDocument);
      }
    }
  }

  // alarm checks the Computer labels of the changed issues, ends the moves that waited too long,
  // decides the owners of the waiting agent sessions, and then syncs the labels.
  // It throws the first failure. An issue or a session that failed stays waiting for the next run.
  async alarm() {
    const alarmFailures = [];
    const checkedIssues = this.ctx.storage.sql.exec("SELECT issue_uuid FROM issue_label_checks").toArray();

    for (const checkedIssue of checkedIssues) {
      try {
        await this.checkIssueComputerLabel(checkedIssue.issue_uuid);
        this.ctx.storage.sql.exec("DELETE FROM issue_label_checks WHERE issue_uuid = ?", checkedIssue.issue_uuid);
      } catch (err) {
        alarmFailures.push(err);
      }
    }

    const endedIssueMoves = this.ctx.storage.sql.exec("SELECT issue_uuid FROM issue_moves WHERE ends_at_ms <= ?", Date.now()).toArray();

    for (const endedIssueMove of endedIssueMoves) {
      try {
        await this.finishIssueMove(endedIssueMove.issue_uuid, "");
      } catch (err) {
        alarmFailures.push(err);
      }
    }

    // A new session of a moving issue waits for the end of the move.
    this.ctx.storage.sql.exec(
      "UPDATE agent_sessions SET state = ? WHERE state = ? AND issue_uuid IN (SELECT issue_uuid FROM issue_moves)",
      movingSessionState,
      decidingSessionState,
    );

    const waitingSessions = this.ctx.storage.sql.exec(
      `SELECT session_uuid, agent_kind, issue_uuid, state, answer_text FROM agent_sessions
       WHERE state = ? OR (state = ? AND answer_text IS NOT NULL) ORDER BY created_at_ms`,
      decidingSessionState,
      askedSessionState,
    ).toArray();

    for (const waitingSession of waitingSessions) {
      try {
        await this.decideSessionOwner(waitingSession);
      } catch (err) {
        alarmFailures.push(err);
      }
    }

    try {
      await this.syncComputerLabels();
    } catch (err) {
      alarmFailures.push(err);
    }

    const nextIssueMoveEndsAtMs = this.ctx.storage.sql.exec("SELECT MIN(ends_at_ms) AS ends_at_ms FROM issue_moves").one().ends_at_ms;
    if (nextIssueMoveEndsAtMs !== null) {
      this.ctx.storage.setAlarm(nextIssueMoveEndsAtMs);
    }

    for (const alarmFailure of alarmFailures) {
      console.error(alarmFailure);
    }

    if (alarmFailures.length > 0) {
      throw alarmFailures[0];
    }
  }

  // decideSessionOwner applies the owner rules: the Computer label of the issue, then the only computer with the project, then the question.
  async decideSessionOwner(waitingSession) {
    const computers = this.ctx.storage.sql.exec("SELECT id, name, projects_json, linear_label_uuid FROM computers ORDER BY name").toArray();

    if (waitingSession.state === askedSessionState) {
      const chosenName = waitingSession.answer_text.trim().toLowerCase();
      const chosenComputer = computers.find((computer) => computer.name === chosenName);

      if (!chosenComputer) {
        await this.askForOwner(waitingSession, computers, `No computer has the name "${waitingSession.answer_text.trim()}".`);
        return;
      }

      await this.setSessionOwner(waitingSession, chosenComputer, true);
      return;
    }

    const linearIssue = await this.requestLinear(
      waitingSession.agent_kind,
      `query($issueUuid: String!) { issue(id: $issueUuid) { project { id } labels { nodes { id } } } }`,
      { issueUuid: waitingSession.issue_uuid },
    );

    const labeledComputer = computerWithIssueLabel(computers, linearIssue.issue.labels.nodes);
    if (labeledComputer) {
      await this.setSessionOwner(waitingSession, labeledComputer, false);
      return;
    }

    const issueProjectUuid = linearIssue.issue.project?.id;
    const projectComputers = computers.filter((computer) =>
      JSON.parse(computer.projects_json).some((computerProject) => computerProject.linearProjectUuid === issueProjectUuid),
    );
    const candidateComputers = projectComputers.length > 0 ? projectComputers : computers;

    if (candidateComputers.length === 0) {
      await this.postAgentActivity(waitingSession, {
        content: { type: "error", body: "No computer runs Fidi with this relay. Start Fidi, and then mention the agent again." },
      });
      this.forgetWaitingSession(waitingSession.session_uuid);
      return;
    }

    if (candidateComputers.length === 1) {
      await this.setSessionOwner(waitingSession, candidateComputers[0], true);
      return;
    }

    await this.askForOwner(waitingSession, candidateComputers, "");
  }

  async askForOwner(waitingSession, candidateComputers, problemText) {
    await this.postAgentActivity(waitingSession, {
      content: { type: "elicitation", body: `${problemText} ${ownerQuestionText}`.trim() },
      signal: "select",
      signalMetadata: { options: candidateComputers.map((computer) => ({ label: computer.name, value: computer.name })) },
    });

    this.ctx.storage.sql.exec(
      "UPDATE agent_sessions SET state = ?, answer_text = NULL WHERE session_uuid = ?",
      askedSessionState,
      waitingSession.session_uuid,
    );
  }

  // setSessionOwner sends the waiting webhooks of the session to the owner, and then gives the issue the label of the owner.
  async setSessionOwner(waitingSession, ownerComputer, labelMustBeAdded) {
    this.storeIssueOwner(waitingSession.issue_uuid, ownerComputer.id);
    this.ctx.storage.sql.exec(
      "UPDATE agent_sessions SET state = ?, answer_text = NULL WHERE session_uuid = ?",
      ownedSessionState,
      waitingSession.session_uuid,
    );

    const waitingWebhooks = this.ctx.storage.sql.exec(
      "SELECT id, path, headers_json, body, received_at_ms FROM relayed_webhooks WHERE waiting_session_uuid = ? ORDER BY id",
      waitingSession.session_uuid,
    ).toArray();

    for (const waitingWebhook of waitingWebhooks) {
      this.ctx.storage.sql.exec("INSERT INTO webhook_recipients (webhook_id, computer_id) VALUES (?, ?)", waitingWebhook.id, ownerComputer.id);
      this.ctx.storage.sql.exec("UPDATE relayed_webhooks SET waiting_session_uuid = NULL WHERE id = ?", waitingWebhook.id);

      this.sendToConnectedBridges(ownerComputer.id, relayedWebhookMessage(waitingWebhook));
    }

    // A failure of these steps only goes to the log.
    try {
      if (this.ctx.getWebSockets(ownerComputer.id).length === 0) {
        await this.postAgentActivity(waitingSession, {
          content: { type: "thought", body: `Waiting for ${ownerComputer.name} to connect. The work starts then.` },
        });
      }

      if (labelMustBeAdded) {
        await this.giveIssueComputerLabel(waitingSession, ownerComputer);
      }
    } catch (err) {
      console.error(err);
    }
  }

  // giveIssueComputerLabel adds the label of the owner to the issue, and removes the other labels of the group.
  async giveIssueComputerLabel(waitingSession, ownerComputer) {
    let ownerLabelUuid = ownerComputer.linear_label_uuid;

    if (!ownerLabelUuid) {
      await this.syncComputerLabels();
      ownerLabelUuid = this.ctx.storage.sql.exec("SELECT linear_label_uuid FROM computers WHERE id = ?", ownerComputer.id).one().linear_label_uuid;
    }

    const linearIssue = await this.requestLinear(
      waitingSession.agent_kind,
      `query($issueUuid: String!) { issue(id: $issueUuid) { labels { nodes { id parent { name } } } } }`,
      { issueUuid: waitingSession.issue_uuid },
    );

    for (const issueLabel of linearIssue.issue.labels.nodes) {
      if (issueLabel.parent?.name === computerLabelGroupName && issueLabel.id !== ownerLabelUuid) {
        await this.requestLinear(
          waitingSession.agent_kind,
          `mutation($issueUuid: String!, $labelUuid: String!) { issueRemoveLabel(id: $issueUuid, labelId: $labelUuid) { success } }`,
          { issueUuid: waitingSession.issue_uuid, labelUuid: issueLabel.id },
        );
      }
    }

    if (!linearIssue.issue.labels.nodes.some((issueLabel) => issueLabel.id === ownerLabelUuid)) {
      await this.requestLinear(
        waitingSession.agent_kind,
        `mutation($issueUuid: String!, $labelUuid: String!) { issueAddLabel(id: $issueUuid, labelId: $labelUuid) { success } }`,
        { issueUuid: waitingSession.issue_uuid, labelUuid: ownerLabelUuid },
      );
    }
  }

  // checkIssueComputerLabel starts a move when the Computer label of the issue names another computer than its owner.
  // An issue with no owner or no Computer label does not change.
  async checkIssueComputerLabel(issueUuid) {
    const issueOwner = this.queryFirstRow("SELECT computer_id FROM issue_owners WHERE issue_uuid = ?", issueUuid);
    const labelAgentKind = this.labelAgentKind();
    if (!issueOwner || !labelAgentKind) {
      return;
    }

    const linearIssue = await this.requestLinear(
      labelAgentKind,
      `query($issueUuid: String!) { issue(id: $issueUuid) { labels { nodes { id } } } }`,
      { issueUuid },
    );

    const computers = this.ctx.storage.sql.exec("SELECT id, name, linear_label_uuid FROM computers").toArray();
    const labeledComputer = computerWithIssueLabel(computers, linearIssue.issue.labels.nodes);
    if (!labeledComputer) {
      return;
    }

    const issueMove = this.queryFirstRow("SELECT to_computer_id FROM issue_moves WHERE issue_uuid = ?", issueUuid);

    if (issueMove) {
      this.ctx.storage.sql.exec("UPDATE issue_moves SET to_computer_id = ? WHERE issue_uuid = ?", labeledComputer.id, issueUuid);
      return;
    }

    if (labeledComputer.id !== issueOwner.computer_id) {
      await this.startIssueMove(issueUuid, issueOwner.computer_id, labeledComputer);
    }
  }

  // startIssueMove asks the old computer to stop the work on the issue and to hand it over.
  // The webhooks of the issue wait until the move ends. An offline old computer gets the request when it connects.
  async startIssueMove(issueUuid, fromComputerId, toComputer) {
    this.ctx.storage.sql.exec(
      "INSERT INTO issue_moves (issue_uuid, from_computer_id, to_computer_id, ends_at_ms) VALUES (?, ?, ?, ?)",
      issueUuid,
      fromComputerId,
      toComputer.id,
      Date.now() + issueHandoverWaitMs,
    );
    this.ctx.storage.sql.exec(
      "UPDATE agent_sessions SET state = ? WHERE issue_uuid = ? AND state = ?",
      movingSessionState,
      issueUuid,
      ownedSessionState,
    );

    this.insertRelayedWebhook(relayMessageWebhook(issueHandoverRequestPath, { issue_uuid: issueUuid }), [fromComputerId]);

    const fromComputer = this.queryFirstRow("SELECT name FROM computers WHERE id = ?", fromComputerId);
    await this.postIssueActivityOrLogFailure(issueUuid, "thought", `This issue moves from ${fromComputer?.name ?? "a removed computer"} to ${toComputer.name}.`);

    if (this.ctx.getWebSockets(fromComputerId).length === 0) {
      await this.finishIssueMove(issueUuid, "");
    }
  }

  // finishIssueMove makes the new computer the owner. It gets the handoff first, then the webhooks that the old computer
  // did not confirm, and then the webhooks that waited for the move.
  async finishIssueMove(issueUuid, handoffDocument) {
    const issueMove = this.queryFirstRow("SELECT from_computer_id, to_computer_id FROM issue_moves WHERE issue_uuid = ?", issueUuid);
    if (!issueMove) {
      return;
    }

    this.ctx.storage.sql.exec("DELETE FROM issue_moves WHERE issue_uuid = ?", issueUuid);
    this.storeIssueOwner(issueUuid, issueMove.to_computer_id);

    const issueSessionUuids = this.ctx.storage.sql.exec("SELECT session_uuid FROM agent_sessions WHERE issue_uuid = ?", issueUuid)
      .toArray()
      .map((agentSession) => agentSession.session_uuid);
    const movedWebhooks = [];

    if (issueMove.to_computer_id !== issueMove.from_computer_id) {
      this.insertRelayedWebhook(relayMessageWebhook(issueHandoverPath, { issue_uuid: issueUuid, handoff_document: handoffDocument }), [issueMove.to_computer_id]);

      const unconfirmedWebhooks = this.pendingWebhooksOfComputer(issueMove.from_computer_id);

      for (const unconfirmedWebhook of unconfirmedWebhooks) {
        const linearWebhook = linearWebhookPathPattern.test(unconfirmedWebhook.path) ? parsedJsonOrNull(unconfirmedWebhook.body) : null;
        if (issueSessionUuids.includes(linearWebhook?.agentSession?.id)) {
          this.ctx.storage.sql.exec(
            "DELETE FROM webhook_recipients WHERE webhook_id = ? AND computer_id = ?",
            unconfirmedWebhook.id,
            issueMove.from_computer_id,
          );
          movedWebhooks.push(unconfirmedWebhook);
        }
      }
    }

    this.ctx.storage.sql.exec(
      "UPDATE agent_sessions SET state = ? WHERE issue_uuid = ? AND state = ?",
      ownedSessionState,
      issueUuid,
      movingSessionState,
    );

    const waitingWebhooks = this.ctx.storage.sql.exec(
      `SELECT id, path, headers_json, body, received_at_ms FROM relayed_webhooks
       WHERE waiting_session_uuid IN (SELECT session_uuid FROM agent_sessions WHERE issue_uuid = ? AND state = ?) ORDER BY id`,
      issueUuid,
      ownedSessionState,
    ).toArray();
    movedWebhooks.push(...waitingWebhooks);

    // Each moved webhook gets a new ID after the ID of the handoff.
    for (const movedWebhook of movedWebhooks) {
      this.insertRelayedWebhook({ ...movedWebhook, waiting_session_uuid: null }, [issueMove.to_computer_id]);
      this.ctx.storage.sql.exec("UPDATE relayed_webhooks SET waiting_session_uuid = NULL WHERE id = ?", movedWebhook.id);
    }

    this.deleteWebhooksWithoutRecipients();

    const toComputer = this.queryFirstRow("SELECT name FROM computers WHERE id = ?", issueMove.to_computer_id);
    const handoffText = handoffDocument ? "It starts from the handoff of the old computer." : "The old computer sent no handoff.";
    await this.postIssueActivityOrLogFailure(
      issueUuid,
      "response",
      `${toComputer?.name ?? "The new computer"} works on this issue now. ${handoffText} Write a message here to continue the work.`,
    );
  }

  // postIssueActivityOrLogFailure posts in the newest agent session of the issue, when the relay knows one.
  async postIssueActivityOrLogFailure(issueUuid, activityType, activityText) {
    const newestSession = this.queryFirstRow(
      "SELECT session_uuid, agent_kind FROM agent_sessions WHERE issue_uuid = ? ORDER BY created_at_ms DESC LIMIT 1",
      issueUuid,
    );
    if (!newestSession) {
      return;
    }

    try {
      await this.postAgentActivity(newestSession, { content: { type: activityType, body: activityText } });
    } catch (err) {
      console.error(err);
    }
  }

  // postAgentActivity posts in the agent session with the Linear app of its agent.
  async postAgentActivity(agentSession, agentActivity) {
    await this.requestLinear(
      agentSession.agent_kind,
      `mutation($input: AgentActivityCreateInput!) { agentActivityCreate(input: $input) { success } }`,
      { input: { agentSessionId: agentSession.session_uuid, ...agentActivity } },
    );
  }

  // syncComputerLabels gives each computer a label with its name in the label group "Computer" of Linear, and deletes the labels of removed computers.
  // It finds the group and the labels again each time. A label that a person deleted in Linear comes back.
  async syncComputerLabels() {
    const labelAgentKind = this.labelAgentKind();
    if (!labelAgentKind) {
      return;
    }

    const computerCount = this.storedComputerCount();
    const removedComputerLabels = this.ctx.storage.sql.exec("SELECT linear_label_uuid FROM removed_computer_labels").toArray();
    let computerLabelGroup = await this.findComputerLabelGroup(labelAgentKind);

    if (!computerLabelGroup && computerCount === 0) {
      this.ctx.storage.sql.exec("DELETE FROM removed_computer_labels");
      return;
    }

    if (!computerLabelGroup) {
      computerLabelGroup = await this.createComputerLabelGroup(labelAgentKind);
    }

    const computerLabels = computerLabelGroup.children.nodes;

    // A label that is no longer in the group needs no delete.
    for (const removedComputerLabel of removedComputerLabels) {
      if (computerLabels.some((computerLabel) => computerLabel.id === removedComputerLabel.linear_label_uuid)) {
        await this.deleteLinearLabel(labelAgentKind, removedComputerLabel.linear_label_uuid);
      }

      this.ctx.storage.sql.exec("DELETE FROM removed_computer_labels WHERE linear_label_uuid = ?", removedComputerLabel.linear_label_uuid);
    }

    const computers = this.ctx.storage.sql.exec("SELECT id, name, linear_label_uuid FROM computers ORDER BY name").toArray();

    for (const computer of computers) {
      const labelWithUuid = computerLabels.find((computerLabel) => computerLabel.id === computer.linear_label_uuid);
      const labelWithName = computerLabels.find((computerLabel) => computerLabel.name.toLowerCase() === computer.name);
      let computerLabelUuid = labelWithName?.id ?? labelWithUuid?.id;

      if (labelWithUuid && labelWithUuid.name !== computer.name && !labelWithName) {
        await this.requestLinear(
          labelAgentKind,
          `mutation($labelUuid: String!, $input: IssueLabelUpdateInput!) { issueLabelUpdate(id: $labelUuid, input: $input) { success } }`,
          { labelUuid: labelWithUuid.id, input: { name: computer.name } },
        );
      }

      if (!computerLabelUuid) {
        const createdLabel = await this.requestLinear(
          labelAgentKind,
          `mutation($input: IssueLabelCreateInput!) { issueLabelCreate(input: $input) { issueLabel { id } } }`,
          { input: { name: computer.name, parentId: computerLabelGroup.id } },
        );
        computerLabelUuid = createdLabel.issueLabelCreate.issueLabel.id;
      }

      this.ctx.storage.sql.exec("UPDATE computers SET linear_label_uuid = ? WHERE id = ?", computerLabelUuid, computer.id);
    }
  }

  // deleteComputerLabels deletes the label group "Computer" and its labels from Linear. It refuses while the relay has a computer.
  async deleteComputerLabels() {
    if (this.storedComputerCount() > 0) {
      return new Response("The relay still has computers. Remove them first.", { status: 409 });
    }

    const labelAgentKind = this.labelAgentKind();
    if (!labelAgentKind) {
      return new Response(null, { status: 204 });
    }

    try {
      const computerLabelGroup = await this.findComputerLabelGroup(labelAgentKind);

      for (const computerLabel of computerLabelGroup?.children.nodes ?? []) {
        await this.deleteLinearLabel(labelAgentKind, computerLabel.id);
      }

      if (computerLabelGroup) {
        await this.deleteLinearLabel(labelAgentKind, computerLabelGroup.id);
      }
    } catch (err) {
      return new Response(`Linear did not delete the labels: ${err.message}`, { status: 502 });
    }

    this.ctx.storage.sql.exec("DELETE FROM removed_computer_labels");

    return new Response(null, { status: 204 });
  }

  // deleteLinearLabel deletes a label or a label group, with its labels, from Linear.
  async deleteLinearLabel(labelAgentKind, labelUuid) {
    await this.requestLinear(
      labelAgentKind,
      `mutation($labelUuid: String!) { issueLabelDelete(id: $labelUuid) { success } }`,
      { labelUuid },
    );
  }

  // findComputerLabelGroup returns the label group "Computer" of the workspace with its labels, or null.
  async findComputerLabelGroup(labelAgentKind) {
    const foundLabels = await this.requestLinear(
      labelAgentKind,
      `query($groupName: String!) {
        issueLabels(filter: { name: { eqIgnoreCase: $groupName }, isGroup: { eq: true } }) {
          nodes { id team { id } children { nodes { id name } } }
        }
      }`,
      { groupName: computerLabelGroupName },
    );

    return foundLabels.issueLabels.nodes.find((foundLabel) => !foundLabel.team) ?? null;
  }

  async createComputerLabelGroup(labelAgentKind) {
    const createdLabelGroup = await this.requestLinear(
      labelAgentKind,
      `mutation($input: IssueLabelCreateInput!) { issueLabelCreate(input: $input) { issueLabel { id } } }`,
      { input: { name: computerLabelGroupName, description: computerLabelGroupDescription, isGroup: true, groupType: "singleSelect" } },
    );

    return { id: createdLabelGroup.issueLabelCreate.issueLabel.id, children: { nodes: [] } };
  }

  // labelAgentKind returns the agent whose Linear app writes the labels: Claude, or Codex when the Claude app is not set. The bridge uses the same order.
  labelAgentKind() {
    return linearAgentKinds.find((agentKind) => this.linearAppCredentials(agentKind)) ?? null;
  }

  linearAppCredentials(agentKind) {
    const agentSettingPrefix = `LINEAR_${agentKind.toUpperCase()}_`;
    const clientId = this.env?.[agentSettingPrefix + "CLIENT_ID"];
    const clientSecret = this.env?.[agentSettingPrefix + "CLIENT_SECRET"];

    return clientId && clientSecret ? { clientId, clientSecret } : null;
  }

  // requestLinear sends one GraphQL request with the token of the Linear app of agentKind, and returns its data.
  // After a 401 answer, it asks for a new token one time.
  async requestLinear(agentKind, graphqlQuery, graphqlVariables) {
    for (const tokenMustBeNew of [false, true]) {
      const linearResponse = await fetch(linearGraphqlURL, {
        method: "POST",
        headers: { Authorization: `Bearer ${await this.linearAccessToken(agentKind, tokenMustBeNew)}`, "Content-Type": "application/json" },
        body: JSON.stringify({ query: graphqlQuery, variables: graphqlVariables }),
        signal: AbortSignal.timeout(linearRequestTimeoutMs),
      });

      if (linearResponse.status === 401 && !tokenMustBeNew) {
        continue;
      }

      const linearAnswer = await linearResponse.json().catch(() => null);
      if (!linearResponse.ok || !linearAnswer?.data || linearAnswer.errors?.length) {
        throw new Error(`Linear refused the request (status ${linearResponse.status}): ${JSON.stringify(linearAnswer?.errors ?? null)}`);
      }

      return linearAnswer.data;
    }
  }

  async linearAccessToken(agentKind, tokenMustBeNew) {
    const storedToken = this.queryFirstRow("SELECT access_token, expires_at_ms FROM linear_access_tokens WHERE agent_kind = ?", agentKind);
    if (storedToken && !tokenMustBeNew && Date.now() < storedToken.expires_at_ms - linearAccessTokenRenewalMarginMs) {
      return storedToken.access_token;
    }

    const linearAppCredentials = this.linearAppCredentials(agentKind);
    if (!linearAppCredentials) {
      throw new Error(`The relay has no Linear app of ${agentKind}.`);
    }

    const tokenResponse = await fetch(linearTokenURL, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body: new URLSearchParams({
        grant_type: "client_credentials",
        client_id: linearAppCredentials.clientId,
        client_secret: linearAppCredentials.clientSecret,
        scope: linearClientCredentialsScope,
      }),
      signal: AbortSignal.timeout(linearRequestTimeoutMs),
    });

    const tokenAnswer = await tokenResponse.json().catch(() => null);
    if (!tokenResponse.ok || !tokenAnswer?.access_token) {
      throw new Error(`Linear refused the token request (status ${tokenResponse.status}).`);
    }

    this.ctx.storage.sql.exec(
      `INSERT INTO linear_access_tokens (agent_kind, access_token, expires_at_ms) VALUES (?, ?, ?)
       ON CONFLICT (agent_kind) DO UPDATE SET access_token = excluded.access_token, expires_at_ms = excluded.expires_at_ms`,
      agentKind,
      tokenAnswer.access_token,
      Date.now() + tokenAnswer.expires_in * 1000,
    );

    return tokenAnswer.access_token;
  }

  storeIssueOwner(issueUuid, ownerComputerId) {
    this.ctx.storage.sql.exec(
      `INSERT INTO issue_owners (issue_uuid, computer_id) VALUES (?, ?)
       ON CONFLICT (issue_uuid) DO UPDATE SET computer_id = excluded.computer_id`,
      issueUuid,
      ownerComputerId,
    );
  }

  // pendingWebhooksOfComputer returns the webhooks that the computer did not confirm yet, in the order of arrival.
  pendingWebhooksOfComputer(computerId) {
    return this.ctx.storage.sql.exec(
      `SELECT id, path, headers_json, body, received_at_ms FROM relayed_webhooks
       WHERE id IN (SELECT webhook_id FROM webhook_recipients WHERE computer_id = ?) ORDER BY id`,
      computerId,
    ).toArray();
  }

  // deleteWebhooksWithoutRecipients deletes each webhook that every computer confirmed and that waits for no owner.
  deleteWebhooksWithoutRecipients() {
    this.ctx.storage.sql.exec(
      `DELETE FROM relayed_webhooks
       WHERE waiting_session_uuid IS NULL AND NOT EXISTS (SELECT 1 FROM webhook_recipients WHERE webhook_id = relayed_webhooks.id)`,
    );
  }

  storedComputerCount() {
    return this.ctx.storage.sql.exec("SELECT COUNT(*) AS computer_count FROM computers").one().computer_count;
  }

  // queryFirstRow returns the first row of the query, or undefined when it has no row.
  queryFirstRow(sqlQuery, ...queryBindings) {
    return this.ctx.storage.sql.exec(sqlQuery, ...queryBindings).toArray()[0];
  }

  async webSocketClose(bridgeSocket, closeCode, closeReason) {
    this.ctx.storage.sql.exec("UPDATE computers SET last_seen_at_ms = ? WHERE id = ?", Date.now(), connectedComputerId(bridgeSocket));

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

  return textsAreEqualInConstantTime(request.headers.get("Authorization") ?? "", `Bearer ${relaySecret}`);
}

// linearSignatureIsValid checks the Linear-Signature header: the hex HMAC-SHA256 of the body, with the webhook secret as key.
async function linearSignatureIsValid(webhookSecret, receivedSignature, webhookBody) {
  const signingKey = await crypto.subtle.importKey("raw", new TextEncoder().encode(webhookSecret), { name: "HMAC", hash: "SHA-256" }, false, ["sign"]);
  const signatureBytes = new Uint8Array(await crypto.subtle.sign("HMAC", signingKey, webhookBody));
  const expectedSignature = Array.from(signatureBytes, (signatureByte) => signatureByte.toString(16).padStart(2, "0")).join("");

  return textsAreEqualInConstantTime(receivedSignature.toLowerCase(), expectedSignature);
}

function textsAreEqualInConstantTime(receivedText, expectedText) {
  const textEncoder = new TextEncoder();
  const receivedBytes = textEncoder.encode(receivedText);
  const expectedBytes = textEncoder.encode(expectedText);

  if (receivedBytes.length !== expectedBytes.length) {
    return false;
  }

  let differingBits = 0;
  for (let byteIndex = 0; byteIndex < expectedBytes.length; byteIndex++) {
    differingBits |= receivedBytes[byteIndex] ^ expectedBytes[byteIndex];
  }

  return differingBits === 0;
}

function connectedComputerId(bridgeSocket) {
  return bridgeSocket.deserializeAttachment()?.computerId ?? "";
}

function isListOfComputerProjects(computerProjects) {
  return (
    Array.isArray(computerProjects) &&
    computerProjects.every(
      (computerProject) => typeof computerProject?.linearProjectUuid === "string" && typeof computerProject?.githubRepository === "string",
    )
  );
}

// computerWithIssueLabel returns the computer whose Linear label the issue has, or undefined.
function computerWithIssueLabel(computers, issueLabels) {
  const issueLabelUuids = issueLabels.map((issueLabel) => issueLabel.id);

  return computers.find((computer) => computer.linear_label_uuid && issueLabelUuids.includes(computer.linear_label_uuid));
}

function parsedJsonOrNull(jsonBytes) {
  try {
    return JSON.parse(new TextDecoder().decode(jsonBytes));
  } catch {
    return null;
  }
}

// githubWebhookRepository returns the lowercase "owner/name" of a GitHub webhook, or "" when the body has none.
// isIssueFinished is true when the Issue webhook is for a move of the issue to a completed or canceled state.
function isIssueFinished(issueWebhook) {
  return (
    issueWebhook.action === "update" &&
    typeof issueWebhook.updatedFrom?.stateId === "string" &&
    finishedIssueStateTypes.includes(issueWebhook.data?.state?.type)
  );
}

function githubWebhookRepository(webhookBody) {
  return (parsedJsonOrNull(webhookBody)?.repository?.full_name ?? "").toLowerCase();
}

function keptWebhookHeaders(requestHeaders) {
  const webhookHeaders = {};

  for (const [headerName, headerValue] of requestHeaders) {
    const headerIsDropped = droppedHeaderNamesAndPrefixes.some((droppedHeaderNameOrPrefix) => headerName.startsWith(droppedHeaderNameOrPrefix));
    if (!headerIsDropped) {
      webhookHeaders[headerName] = headerValue;
    }
  }

  return webhookHeaders;
}

// relayMessageWebhook returns a message of the relay for the bridge, in the form of a stored webhook.
function relayMessageWebhook(messagePath, messageBody) {
  return {
    path: messagePath,
    headers_json: JSON.stringify({ "content-type": "application/json" }),
    body: new TextEncoder().encode(JSON.stringify(messageBody)).buffer,
    received_at_ms: Date.now(),
  };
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

function sendToBridgeOrIgnore(bridgeSocket, bridgeMessage) {
  try {
    bridgeSocket.send(bridgeMessage);
  } catch {
    // The webhook stays stored, and the bridge gets it at its next connection.
  }
}

function bytesToBase64(bodyBytes) {
  const bytesPerChunk = 0x8000;
  let binaryText = "";

  for (let chunkStart = 0; chunkStart < bodyBytes.length; chunkStart += bytesPerChunk) {
    binaryText += String.fromCharCode(...bodyBytes.subarray(chunkStart, chunkStart + bytesPerChunk));
  }

  return btoa(binaryText);
}
