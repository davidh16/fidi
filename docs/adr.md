# Decision record

## ADR-001: The bridge follows the personal Go backend guide, with stated changes

- Date: 2026-12-12
- Status: accepted
- Scope: the whole repo.
- Decision: The code uses the layers `controllers`, `services`, `repos`, `models`, `middlewares`, `router` and `infra`. Each layer groups its code by feature. `main.go` builds each layer through its `Central*` collection.
- Why: One known structure makes the code easy to read and extend. Later, a macOS menu bar app will start the same assembly. A thin `main.go` makes that reuse easy.
- Effect: A controller calls a service. A service calls a repo or an infrastructure client. A controller never calls a repo.

## ADR-002: The module uses Go 1.26

- Date: 2026-12-12
- Status: accepted
- Scope: `go.mod`.
- Decision: `go.mod` sets `go 1.26.0`. An older local Go downloads the 1.26 toolchain automatically.
- Why: Echo v4.16 and go-playground/validator v10.30 need Go 1.26 or later.
- Effect: A build with `GOTOOLCHAIN=local` and an older Go fails.

## ADR-003: Webhook routes are under /api/v1/webhooks

- Date: 2026-12-12
- Status: accepted
- Scope: `router/`.
- Decision: Linear sends to `POST /api/v1/webhooks/linear/:agent_kind`. GitHub sends to `POST /api/v1/webhooks/github`. The bridge has no Swagger document.
- Why: The guide puts every application route under `/api/v1`. Linear and GitHub fix the webhook contracts, and no client reads an API document. So Swagger adds no value here.
- Effect: The webhook URL in each Linear agent app and in the GitHub App must contain the `/api/v1/webhooks` prefix.

## ADR-004: Each agent has its own Linear agent app

- Date: 2026-12-12
- Status: accepted
- Scope: `middlewares/webhook_signature_middleware.go`, `models/agent_session/`.
- Decision: Claude and Codex each have one Linear agent app. The `:agent_kind` path value tells which app sent the webhook. Each app has its own signing secret.
- Why: In Linear, a user assigns, delegates or mentions an agent app. Thus the webhook already names the agent that must do the work.
- Effect: An empty secret switches that agent off. Its path then answers 404. At least one Linear secret is necessary, because the bridge has no work without one.

## ADR-005: One GitHub endpoint receives the events of all agents

- Date: 2026-12-12
- Status: accepted
- Scope: `middlewares/webhook_signature_middleware.go`, `controllers/github_webhook/`.
- Decision: The bridge has one GitHub endpoint with one secret. The secret is necessary for startup.
- Why: Issues come from Linear. On GitHub, agents only push branches and open pull requests. The bridge finds the session of a pull request comment from its own records, not from the sender.
- Effect: The bridge must record which session opened each pull request. This record comes in a later step.

## ADR-006: Middleware checks the webhook signature on the raw body

- Date: 2026-12-12
- Status: accepted
- Scope: `middlewares/webhook_signature_middleware.go`.
- Decision: Middleware reads the raw body and checks its HMAC-SHA256 signature. Then it puts the body back for binding. The compare uses constant time.
- Why: Linear and GitHub sign the exact bytes that they send. Binding can change the body, so the check must run before binding. A constant-time compare does not show how much of a signature is correct.
- Effect: A request with a missing or wrong signature gets 401 with the category `INVALID_WEBHOOK_SIGNATURE`.

## ADR-007: The bridge refuses a Linear webhook that is older than one minute

- Date: 2026-12-12
- Status: accepted
- Scope: `middlewares/webhook_signature_middleware.go`.
- Decision: The middleware compares the `webhookTimestamp` of a Linear webhook with the current time. A difference of more than one minute gets 401 with the category `EXPIRED_WEBHOOK`.
- Why: Linear recommends this check against replayed webhooks. GitHub webhooks have no signed timestamp, so they do not get this check.
- Effect: The clock of the Mac must be correct to within one minute.

## ADR-008: A webhook body can be at most 25 MB

- Date: 2026-12-12
- Status: accepted
- Scope: `middlewares/central_middleware.go`.
- Decision: The webhook routes refuse a body larger than 25 MB with 413.
- Why: GitHub sends webhook payloads of at most 25 MB. Linear payloads are much smaller.
- Effect: The signature middleware never reads more than 25 MB into memory.

## ADR-009: Services return business errors, and one Echo error handler writes the answer

- Date: 2026-12-12
- Status: accepted
- Scope: `services/errors.go`, `services/sentinel_errors/`, `controllers/controller_errors/`, `middlewares/request_logging_middleware.go`.
- Decision: Middleware, controllers and services return a `BusinessError`. `controller_errors.HandleErrorResponse` is the Echo error handler. It writes every failed answer as `error` and `error_category`. The request logging middleware logs each failure once.
- Why: One place for the error answer keeps all failures in one shape. One log line for each request prevents duplicate logs of the same failure.
- Effect: An unknown error gets 500 with the category `INTERNAL_ERROR`. Its text never goes to the caller.

## ADR-010: Components receive the logger through their constructors

- Date: 2026-12-12
- Status: accepted
- Scope: `logger/`, all constructors that log.
- Decision: `main.go` creates one logger. Each constructor that logs receives it as a parameter.
- Why: The guide keeps one shared logger in the `logger` package. A parameter shows each dependency in the constructor and lets tests supply their own logger.
- Effect: The `logger` package has no package-level logger.

## ADR-011: Each component reads its own settings from the environment

- Date: 2026-12-12
- Status: accepted
- Scope: `main.go`, `logger/`, `middlewares/`, `.env.example`.
- Decision: The component that uses a setting reads it from the environment. `main.go` loads `.env` only when `ENVIRONMENT=local` is already set. `make run` exports `.env` before it starts the bridge.
- Why: The guide keeps a setting next to its user and has no global configuration object.
- Effect: `.env.example` lists every setting. `.env` stays out of git.

## ADR-012: The agent kind is a string enum

- Date: 2026-12-12
- Status: accepted
- Scope: `models/agent_session/agent_session_enums.go`.
- Decision: `AgentKindEnum` has the values `claude` and `codex`, and the empty `None` value.
- Why: The value is part of the webhook URL. Text values keep the URL, the logs and the stored rows easy to read.
- Effect: Parsing refuses every other value. Service inputs check the value again with `oneof`.

## ADR-013: Webhook DTOs keep the JSON keys of the provider

- Date: 2026-12-12
- Status: accepted
- Scope: `controllers/linear_webhook/dto.go`, `controllers/github_webhook/dto.go`.
- Decision: The Linear DTO uses camelCase keys such as `agentSession`. The GitHub DTO uses snake_case keys.
- Why: Linear and GitHub fix their payload formats. The guide's snake_case rule applies to the bridge's own JSON.
- Effect: The bridge's own answers still use snake_case.

## ADR-014: Shutdown waits at most 10 seconds for open requests

- Date: 2026-12-12
- Status: accepted
- Scope: `main.go`.
- Decision: On SIGINT or SIGTERM, the server stops new requests. It waits at most 10 seconds for open requests.
- Why: The webhook handlers only check, read and log a request. They end in milliseconds, so 10 seconds is a safe upper limit.
- Effect: A slower handler in a later step must move its work to the background, or this limit must change.

## ADR-015: The bridge stores its state in SQLite with embedded migrations

- Date: 2026-12-12
- Status: accepted
- Scope: `databases/`, `migrations/`, `models/`, `repos/`.
- Decision: The bridge keeps its state in one SQLite file at `DATABASE_PATH`. It uses GORM with the `mattn/go-sqlite3` driver. golang-migrate applies the SQL files in `migrations/` at startup. The SQL files are embedded in the binary.
- Why: The bridge runs on one Mac for one user, so one local file is enough. The build needs CGO, because the pure Go GORM driver and the golang-migrate driver both register the name "sqlite" and panic together.
- Effect: The build needs a C compiler. A schema change is a new numbered migration file.

## ADR-016: The database has one open connection, foreign keys on and WAL

- Date: 2026-12-12
- Status: accepted
- Scope: `databases/sqlite.go`.
- Decision: The connection pool holds one connection. Each connection turns on foreign keys, WAL journal mode and a busy timeout of 5 seconds.
- Why: SQLite accepts one writer at a time. One connection prevents "database is locked" errors. SQLite turns foreign keys off by default, and the cascade deletes need them.
- Effect: All queries wait in one line. This is fast enough for the small number of webhooks.

## ADR-017: A project links one Linear project to one GitHub repository and one local clone

- Date: 2026-12-12
- Status: accepted
- Scope: `services/project/`, `models/project/`, `migrations/`.
- Decision: A project holds a Linear project, a GitHub repository as owner/name, and the path of the clone on this Mac. Each Linear project and each repository is in at most one project. The repository match ignores case.
- Why: The user works on many projects with one bridge. Linear groups issues by project, and each project has one repository. GitHub repository names ignore case.
- Effect: The bridge ignores a Linear issue that is in no project or in a project that is not set up. Deleting a project also deletes its issues, agent sessions and pull requests.

## ADR-018: The bridge reads Linear with the client credentials of one agent app

- Date: 2026-12-12
- Status: accepted
- Scope: `infra/`.
- Decision: The bridge gets a Linear token with the `client_credentials` grant. The scopes are `read`, `write`, `app:assignable` and `app:mentionable`. It uses the Claude app when its client ID and secret are set, and the Codex app otherwise. It gets a new token one hour before the old one expires, and after a 401 answer. Each Linear request has a timeout of 3 seconds.
- Why: The agent session webhook does not tell the project of the issue, so the bridge must ask Linear. The bridge runs with no person present, so it cannot use a browser login. Linear needs the webhook answer within 5 seconds, and the lookup runs inside that request.
- Effect: Each Linear app must have "Client credentials" turned on. A token request installs the app in the workspace with these scopes. With `app:assignable` and `app:mentionable`, a person can delegate an issue to the app and mention it.

## ADR-019: Each webhook delivery is processed once

- Date: 2026-12-12
- Status: accepted
- Scope: `services/linear_webhook/`, `services/github_webhook/`, `models/webhook_delivery/`.
- Decision: The bridge stores the delivery ID of each processed webhook, with the provider. A registration stores the delivery in the same transaction as its records. A routing stores the delivery before it routes. A repeated delivery gets 200 with no work.
- Why: Linear retries a webhook that fails or is slow. GitHub lets a person send a delivery again.
- Effect: The bridge does not store the delivery of a webhook that it ignores.

## ADR-020: The first agent session of an issue becomes its main session

- Date: 2026-12-12
- Status: accepted
- Scope: `services/linear_webhook/`.
- Decision: When an issue gets its first agent session, that session becomes the main session of the issue. A later session does not replace it.
- Why: Each issue needs one session that receives its prompts and comments. Only a handoff changes the main session.
- Effect: Step 4 changes the main session when a session hands off its work.

## ADR-021: A pull request belongs to the issue whose identifier is in its branch name

- Date: 2026-12-12
- Status: accepted
- Scope: `services/github_webhook/`.
- Decision: When a pull request opens, the bridge finds each text like "ENG-123" in the branch name. The first one that is an issue of the project wins. The pull request records the main session of the issue at that time.
- Why: GitHub does not know the Linear issue. The branch names that Linear suggests contain the issue identifier, and the agents use them.
- Effect: The bridge ignores a pull request whose branch names no known issue. A later comment on that pull request is ignored too.

## ADR-022: The controllers choose the service operation by event and action

- Date: 2026-12-12
- Status: accepted
- Scope: `controllers/linear_webhook/`, `controllers/github_webhook/`.
- Decision: A Linear `created` agent session event registers a session. A `prompted` event routes a prompt. A GitHub `pull_request` `opened` event registers a pull request. A new comment, a review comment or a submitted review on a pull request routes a comment. Other events get 200 with no work.
- Why: The providers send many events to one URL. An error answer to an unused event makes the provider retry it.
- Effect: Routing only logs the main session in step 2. Step 3 sends the message to the agent.

## ADR-023: A command line manages the projects

- Date: 2026-12-12
- Status: accepted
- Scope: `commands/`, `main.go`.
- Decision: `coding-agent-bridge project add|list|remove` manages the projects. The commands are a second transport layer beside the controllers, and they call the same services. With no arguments, the binary starts the server.
- Why: The user must set up projects before the menu bar UI exists. The webhook server is reachable from the internet, so it has no admin routes.
- Effect: A business error prints its message and its cause, and the command exits with code 1.

## ADR-024: Write repositories join a transaction through WithTx

- Date: 2026-12-12
- Status: accepted
- Scope: `repos/`.
- Decision: A unit of work runs a function in a transaction. Each write repository has `WithTx`, which returns its interface bound to that transaction.
- Why: A registration writes several tables, and they must succeed or fail together. Returning the interface lets the services use mocks in tests.
- Effect: Read repositories have no `WithTx`. A service reads before it opens a transaction.
