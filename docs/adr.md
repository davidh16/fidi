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
- Status: accepted. ADR-043 replaces the part about when `.env` is loaded.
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
- Status: replaced by ADR-026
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
- Status: accepted. ADR-051 renames the command to `fidi`.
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

## ADR-025: The bridge replies in a Linear agent session as the app that owns the session

- Date: 2026-12-12
- Status: accepted
- Scope: `infra/`, `services/linear_webhook/`.
- Decision: The bridge has one Linear client for each agent app. A reply in a session uses the client of the session's agent. After it stores a new session, the bridge posts a "thought" activity. When it ignores a new session, it posts an "error" activity with the reason. A failed post is logged and does not fail the webhook.
- Why: Linear marks an agent as not responding when it gets no activity within 10 seconds after a session starts. A failed webhook would not help, because the retry finds the stored delivery and does no work.
- Effect: Each agent app that receives webhooks also needs its client ID and secret. The reply is posted inside the webhook request, so the Linear lookup and the reply share the 5-second limit.

## ADR-026: The newest agent session of an issue becomes its main session

- Date: 2026-12-12
- Status: accepted
- Scope: `services/linear_webhook/`.
- Decision: Each new agent session of an issue becomes the main session of the issue. Each new session starts an agent run.
- Why: When a person delegates an issue again, Linear creates a new session. The person watches that new session, so it must receive the work and the replies.
- Effect: An older session of the issue stops receiving prompts and comments. Step 4 also changes the main session at a handoff.

## ADR-027: Each issue has its own git worktree

- Date: 2026-12-12
- Status: accepted
- Scope: `services/agent_run/`, `infra/git_client.go`.
- Decision: Before the first run of an issue, the bridge fetches the clone of the project. It creates a worktree at `WORKTREES_PATH/<owner>/<name>/<identifier>`, on a branch named after the issue identifier in lowercase, from `origin/HEAD`, with no upstream branch. Later runs of the issue use the same worktree.
- Why: An agent must not change the person's own checkout. Two issues of one project must not share files. With `origin/main` as upstream, a plain `git push` would point at the default branch. The identifier in the branch name links the pull request to the issue (ADR-021).
- Effect: Before it creates a worktree, the bridge runs `git remote set-head origin --auto`, so `origin/HEAD` names the default branch also in a clone that `git clone` did not make. When the worktree folder is missing, the bridge creates it again, and it uses the existing branch when there is one.

## ADR-028: Agents run in the background with no permission checks

- Date: 2026-12-12
- Status: accepted. The error reply for an issue with an active run is replaced by ADR-031.
- Scope: `services/agent_run/`, `infra/agent_cli_client.go`.
- Decision: The bridge runs `claude -p` with `--dangerously-skip-permissions`, or `codex exec` with `--dangerously-bypass-approvals-and-sandbox`. The run starts after the webhook has answered. Each issue has at most one run at a time. A run stops after `AGENT_RUN_TIMEOUT`, which is 2 hours when it is empty. The bridge stops the whole process group with SIGTERM, and kills it after 10 seconds. The agent does not see the settings of the bridge.
- Why: No person watches the run, so a permission question would stop it. A hung agent must not run forever. The settings of the bridge hold its secrets.
- Effect: An agent can do on the Mac what the user can do. A message for an issue with an active run gets an error reply until step 3c adds a queue.

## ADR-029: The prompt of a run is Linear's issue context plus the bridge rules

- Date: 2026-12-12
- Status: accepted. The `gh` login in Effect is replaced by ADR-030. The rule to ask no questions is replaced by ADR-033.
- Scope: `services/agent_run/`, `services/linear_webhook/`.
- Decision: The prompt is the `promptContext` of the Linear webhook. The bridge rules tell the agent to work only in its worktree, to ask no questions, and to commit, push and open a pull request with `gh`. Claude gets the rules as an added system prompt. Codex gets them before the prompt. The last agent message goes to Linear as a "response". A failed run goes to Linear as an "error".
- Why: `promptContext` holds the issue, its comments and the guidance of the workspace for agents. The person reads the result in Linear.
- Effect: The Mac needs the `gh` CLI with a login. The bridge stores the session ID of the CLI, so a later step can resume the session.

## ADR-030: Each agent works on GitHub as its own GitHub App

- Date: 2026-12-12
- Status: accepted
- Scope: `services/agent_run/`, `infra/github_app_client.go`, `infra/agent_cli_client.go`.
- Decision: Claude and Codex each have a GitHub App. Before a run, the bridge creates an installation token of the agent's app. The token works only on the repository of the project, with write access to code and pull requests. The bridge writes the token into a `gh` settings folder that belongs to the run. `git` gets the same token through `gh auth git-credential`. The bot user of the app is the author and committer of new commits. The bridge renews the token 15 minutes before it expires, and deletes the folder when the run ends.
- Why: The work of an agent must not show as the work of a person. Pull requests and commits must show which agent made them. An installation token is valid for one hour, but a run can take longer. `gh` and `git` read the folder again at each command, so a renewed token takes effect at once. An environment variable cannot change while the agent runs.
- Effect: An agent with no GitHub App cannot run, and its run fails with an error in Linear. The settings are `GITHUB_<AGENT>_APP_ID` and `GITHUB_<AGENT>_APP_PRIVATE_KEY_PATH`. The bridge hides all `GITHUB_`, `GH_`, `GIT_CONFIG`, `GIT_AUTHOR_` and `GIT_COMMITTER_` entries from the agent. It also switches off the system git settings, so the keychain login of the person is not used. The Mac needs the `gh` CLI, but no `gh` login. The bridge still fetches the clone with the git login of the person.

## ADR-031: A message to the same agent on an issue continues its CLI session

- Date: 2026-12-12
- Status: accepted. The in-memory queue in Effect is replaced by ADR-035. The stop in Effect is replaced by ADR-036.
- Scope: `services/linear_webhook/`, `services/agent_run/`, `infra/agent_cli_client.go`.
- Decision: When a person writes in a Linear agent session, the bridge continues the CLI session of that agent session. It uses `claude -p --resume <id>` or `codex exec resume <id> -`, in the same worktree. When the agent session has no CLI session yet, the bridge starts a new one. A new agent session of an issue continues the CLI session of the newest earlier session of the same agent on that issue. A different agent starts a new CLI session. A run that comes while the issue has an active run waits in a queue for the issue. The bridge then posts a "thought" that says so. The runs of the queue start one after the other. The bridge ignores a prompt with the "stop" signal or with no text.
- Why: A follow-up must keep what the agent already knows about the issue. A person also writes to the agent with a new mention in a comment, and Linear makes a new agent session for each mention. Claude cannot continue a Codex session, and Codex cannot continue a Claude session. Two runs in one worktree would change the same files at the same time. A message must not get lost because the agent is busy.
- Effect: The queue is in memory, so a restart of the bridge loses it. The answer goes to the agent session in which the person wrote. Linear does not document the JSON path of the "stop" signal, so the bridge reads `agentActivity.signal`. A stop does not yet stop an active run.

## ADR-032: Pull request comments of allowed people go to the main session

- Date: 2026-12-12
- Status: accepted. The loss of waiting comments at a restart in Effect is replaced by ADR-035. ADR-052 lets the menu change the allowed logins.
- Scope: `services/github_webhook/`, `controllers/github_webhook/`.
- Decision: A comment, a line comment or a review on a pull request goes to the main agent session of the issue of the pull request. The bridge continues the CLI session of that agent session, through the queue of the issue. Only the logins in `GITHUB_ALLOWED_LOGINS` reach an agent. The bridge ignores comments of bots and comments with no text. The bridge waits 10 seconds after the last comment on a pull request. Then it sends all the comments of that time to the agent as one message. The agent answers a question on the pull request with `gh pr comment`, and its final message goes to Linear.
- Why: An agent runs with full permissions, so a stranger's comment on a public repository must not control it. Bot comments include the comments of the agents and of the Linear integration, and an agent must not answer itself. A review with line comments arrives as several webhooks, and the agent must see the whole review before it starts.
- Effect: An empty `GITHUB_ALLOWED_LOGINS` lets no comment reach an agent. The waiting comments are in memory, so a restart loses them. A review with no text, such as an approval, does not start a run.

## ADR-033: An agent can ask the person a question in Linear

- Date: 2026-12-12
- Status: accepted
- Scope: `services/agent_run/`.
- Decision: The bridge rules let an agent ask a question only when the issue or the spec is unclear or not planned, and the agent cannot choose a reasonable option itself. The agent then stops, and its final message starts with `QUESTION:`. The bridge removes the marker and posts the message as an "elicitation" activity. In all other cases, the agent chooses a reasonable option and explains it.
- Why: A guess on an unclear or unplanned point can waste a whole run. Linear shows an "elicitation" as a question that waits for an answer. A question on every small point would stop the work too often.
- Effect: The person answers in the agent session thread, or with a new mention of the same agent. Both continue the CLI session (ADR-031).

## ADR-034: Linear shows the steps of an agent while it works

- Date: 2026-12-12
- Status: accepted
- Scope: `infra/agent_cli_client.go`, `services/agent_run/`.
- Decision: The bridge reads each step from the JSON output of the CLI. A command, a file edit, a file read, a search or another tool call goes to Linear as an "action". A message of the agent between its actions goes to Linear as a "thought". The final message is not posted as a thought. A command keeps only its first line and at most 200 characters. Codex wraps each command in `<shell> -lc '...'`, and the bridge removes that wrapper. One goroutine for each run posts the steps in order, before the final message. At most 100 steps wait for Linear; the bridge drops later steps and logs that.
- Why: Without the steps, the person sees nothing between the start and the end of a run, which can take minutes. A slow Linear request must not stop the agent. Long commands, such as a heredoc, would fill the Linear session.
- Effect: A run posts one Linear activity for each step. Codex messages count as steps only when Codex marks them with the phase "commentary".

## ADR-035: The bridge stores each agent run until it ends, and continues stored runs after a restart

- Date: 2026-12-12
- Status: accepted
- Scope: `services/agent_run/`, `services/github_webhook/`, `main.go`, the table `pending_agent_runs`.
- Decision: Each agent run gets a row in `pending_agent_runs` before it starts or waits in the queue. The bridge deletes the row when the run ends with an answer or an error. When the run starts, the bridge sets `started_at`.
- Decision: At shutdown, the bridge stops the agents and posts "The bridge stopped" to each interrupted session. It sends the waiting pull request comments into the stored queue at once. It then waits at most 30 seconds for the runs before it closes the database. A run that arrives after the stop is only stored.
- Decision: At startup, before the server takes requests, the bridge starts the stored runs in the order in which they came. A run with `started_at` and a CLI session resumes that session with a prompt to check the worktree and continue. A run with no CLI session starts again with its first prompt.
- Why: A restart of the bridge must not lose the work that a person asked for. An agent stopped in the middle of a command can leave the worktree in an unknown state, so it must check the state first. The comments wait only 10 seconds, so the bridge hands them over at once instead of storing them separately.
- Effect: The memory queue now only decides the order of runs while the bridge runs. The database is the source of truth over a restart. A stopped run posts no error to Linear.

## ADR-036: A stop in Linear stops the runs of that agent session only

- Date: 2026-12-12
- Status: accepted
- Scope: `services/agent_run/`, `services/linear_webhook/`.
- Decision: When a person stops an agent session in Linear, the bridge stops the active run of that session. It also removes the waiting runs of that session from the queue and from `pending_agent_runs`.
- Decision: The bridge replies "I stopped the work" as the final message. When nothing ran or waited, it says that there was nothing to stop.
- Why: A person must be able to stop an agent that works in a wrong direction, without a stop of the bridge. Runs of other agent sessions on the same issue are other requests, so they continue.
- Effect: The worktree and the CLI session stay. A new message in the session continues the same CLI session. A stopped run posts no error to Linear. Linear sends the stop in `agentActivity.signal`, and the text of a message in `agentActivity.content.body`. The bridge reads `agentActivity.body` only when `content.body` is empty.


## ADR-037: A CLI session with a full context hands its work to a fresh CLI session

- Date: 2026-12-12
- Status: accepted. ADR-055 replaces the one setting `CONTEXT_HANDOFF_TOKENS` with one setting for each agent.
- Scope: `infra/agent_cli_client.go`, `services/agent_run/`.
- Decision: After each run, the bridge reads the context size of the CLI session. Claude reports the size in the `usage` of each message. Codex reports it only in its session log in `$CODEX_HOME/sessions`, so the bridge reads the last `token_count` there. The `--json` output of Codex has only the sum of all requests of a run, which is much larger than the context.
- Decision: When the size is `CONTEXT_HANDOFF_TOKENS` (default 250000) or more, the full CLI session writes a handoff document. The bridge then starts a fresh CLI session with the handoff. Every agent session that used the full CLI session then uses the fresh one.
- Why: A large context makes the agent slow and expensive, and the agent loses track of early details. The bridge acts only after a run, because a stop in the middle of a run can leave the work half done.
- Effect: The Linear agent session and the issue's main session stay the same. Linear shows a thought before the handoff, and a response after it. Linear shows a session as active until its last activity is a response. When the handoff fails, the agent session keeps the full CLI session. The bridge does not delete the log of the full CLI session; the CLI removes old logs itself. A handoff cannot be stopped from Linear, and it posts no steps.

## ADR-038: An agent near its usage limit writes a handoff, and an agent at its limit wakes itself up

- Date: 2026-12-12
- Status: accepted
- Scope: `infra/agent_cli_client.go`, `services/agent_run/`, `services/linear_webhook/`, the column `pending_agent_runs.not_before`, the columns `issues.handoff_document` and `issues.handoff_agent_kind`.
- Decision: The bridge reads the usage of the subscription of each agent. Claude reports it in a `rate_limit_event` line. Codex reports it in the `token_count` lines of its session log, under the limit ID "codex". The bridge uses the fullest window, such as the 5-hour window.
- Decision: When a run ends at 95% usage or more, the agent writes a handoff in the same CLI session. The bridge stores it on the issue and posts it in Linear.
- Decision: When a run stops at the usage limit, the bridge keeps the stored run. It sets `not_before` to the reset time plus one minute, and posts that time in Linear. When the CLI reports no reset time, the bridge waits 30 minutes. At that time, the agent continues its CLI session.
- Decision: When the issue's main session belongs to the other agent at the wake-up, the agent does not continue. A new session of the other agent gets the stored handoff in its first prompt. The bridge then clears the handoff.
- Why: At the limit, the CLI refuses every request, so the agent can write a handoff only before the limit. The person decides whether to wait or to delegate. The extra minute covers a reset time that is slightly early.
- Effect: A run at the limit posts no error. The person can stop a waiting run from Linear. While a run waits, new messages for the issue wait behind it. Claude's exact output at the limit is not verified with a real limit. The bridge treats a failed Claude run with a "rejected" usage window as a limit.

## ADR-039: A Cloudflare Worker keeps the webhooks until the bridge collects them

- Date: 2026-12-12
- Status: accepted. ADR-061 replaces the rule of one connection. ADR-062 gives the Worker the Linear secrets.
- Scope: `relay/`.
- Decision: Linear and GitHub send their webhooks to a Cloudflare Worker on a fixed `workers.dev` address. The Worker uses the same paths as the bridge.
- Decision: The Worker stores each webhook in one SQLite Durable Object. It keeps the exact body bytes, the headers and the time of arrival. Then it answers 200.
- Decision: The bridge connects out to `/relay/connect` over a WebSocket, with the relay secret as a bearer token. The Worker sends every stored webhook in the order of arrival. The bridge confirms each one with `{"type":"ack","id":N}`, and the Worker then deletes it.
- Decision: Only one bridge connection is open at a time. A new connection closes the old one with code 4000.
- Decision: The Worker refuses a body larger than 1,900,000 bytes with 413. It deletes webhooks older than 7 days.
- Why: Linear cannot change the webhook address of an app by API, so the address must never change. A free tunnel either changes its address, has a low monthly limit, or needs a paid domain. A `workers.dev` address is fixed and free. The Worker free plan allows 100,000 requests a day.
- Why: The Worker keeps webhooks while the Mac is asleep or offline. The bridge needs no public address.
- Why: The Worker does not check the webhook signatures. The bridge checks them, so the Worker needs no Linear or GitHub secrets.
- Why: A Durable Object SQLite row holds at most 2 MB. The body limit keeps room for the headers.
- Why: The 7-day limit stops unsigned junk requests from filling the storage.
- Effect: The bridge must check the age of a relayed Linear webhook against its time of arrival at the Worker, not against the current time.
- Effect: `relay/wrangler.toml` is only for local development. The bridge deploys the Worker through the Cloudflare API.

## ADR-040: The bridge collects the relayed webhooks over an outgoing WebSocket

- Date: 2026-12-12
- Status: accepted. ADR-041 replaces the settings part: the first decision and the last effect.
- Scope: `infra/webhook_relay_client.go`, `middlewares/webhook_signature_middleware.go`, `main.go`.
- Decision: When `WEBHOOK_RELAY_URL` and `WEBHOOK_RELAY_SECRET` are set, the bridge connects to the relay Worker of ADR-039. It uses the library `github.com/coder/websocket`. When both are empty, the bridge uses only its server.
- Decision: The bridge passes each relayed webhook to its router as a normal request, so all checks stay the same. It confirms the webhook unless the router answers with a server error (5xx). The relay keeps an unconfirmed webhook, and sends it again at the next connection.
- Decision: The bridge sends "ping" every 30 seconds. When no "pong" arrives for 60 seconds, it connects again. After a failure, it waits 1 second, and doubles the wait up to 1 minute.
- Decision: For a relayed Linear webhook, the age check uses the time at which the relay received it. The bridge puts that time in the request context, not in a header.
- Why: The bridge opens the connection, so the Mac needs no public address. A WebSocket delivers each webhook at once, and uses one Worker request for each connection, not one for each poll.
- Why: A refused webhook (4xx) fails again on each try, so the relay deletes it. A server error can pass on a later try.
- Why: Cloudflare and home routers close idle connections. The pings keep the connection open and find a dead one.
- Why: A request from the internet cannot set the request context. A header could be set by anyone who reaches the server.
- Effect: The server and the relay can both deliver webhooks. The bridge already drops a webhook with a delivery ID that it has seen.
- Effect: At shutdown, the bridge stops the relay first. The webhook in progress finishes, and its confirmation is sent.
- Effect: The agents do not see the `WEBHOOK_RELAY_` settings.

## ADR-041: The bridge sets up the relay Worker on Cloudflare by itself

- Date: 2026-12-12
- Status: accepted. ADR-048 replaces the wrangler login. ADR-051 renames the command to `fidi`. ADR-060 replaces the advice after a failed webhook in `project add`.
- Scope: `services/webhook_relay/`, `commands/webhook_relay/`, `commands/project/`, `infra/cloudflare_client.go`, `infra/wrangler_client.go`, `infra/github_app_client.go`, `relay/relay_worker_script.go`, the table `webhook_relays`, `main.go`.
- Decision: The command `coding-agent-bridge relay setup` deploys the relay Worker of ADR-039. It needs no clicks in the Cloudflare dashboard.
- Decision: The bridge logs in to Cloudflare through the Cloudflare CLI (wrangler 4), which it runs with npx. The login asks only for these scopes: `account:read`, `user:read`, `workers:write`, `workers_scripts:write`.
- Decision: The login uses the device flow of wrangler (`--device`). The bridge shows a link and a code. The person opens the link on any device and allows the access.
- Decision: The wrangler login of the bridge is in the bridge data folder, apart from the wrangler login of the person. The npm cache is in the data folder too. wrangler sends no metrics.
- Decision: The setup uses the first Cloudflare account of the login. When the account has no `workers.dev` subdomain, the setup makes one: `agent-bridge-` and 8 random hex characters.
- Decision: The Worker has the name `coding-agent-bridge-relay`. Its address is `https://coding-agent-bridge-relay.<subdomain>.workers.dev`.
- Decision: The setup makes a random relay secret of 32 bytes. A second setup keeps the stored secret.
- Decision: The bridge stores the account, the Worker address, the relay secret and the hash of the Worker code in the table `webhook_relays`. The settings `WEBHOOK_RELAY_URL` and `WEBHOOK_RELAY_SECRET` are removed.
- Decision: GitHub sends the webhooks through a repository webhook in each project repository, not through the webhook of a GitHub App.
- Decision: The setup sets the repository webhook of each project to the relay. It finds the webhook with the path `/api/v1/webhooks/github`, and changes its URL and secret. Its events stay the same. A repository with no such webhook gets a new one, with the events `pull_request`, `issue_comment`, `pull_request_review` and `pull_request_review_comment`.
- Decision: `project add` sets the repository webhook of the new project too, when a relay is set up. A failed webhook does not stop `project add`. The command tells the person to run `relay setup` again. ADR-060 replaces this last rule.
- Decision: The bridge changes a repository webhook with an installation token of a GitHub App. The token has only the permission `repository_hooks: write`. The bridge tries the GitHub App of Claude first, and then the GitHub App of Codex. One of the apps must have the repository permission "Webhooks: Read and write".
- Decision: A failed repository does not stop the setup. The command shows the cause, and tells the person to add the permission.
- Decision: The command shows the Linear webhook URL for each agent that has a Linear webhook secret. The person sets these URLs in Linear one time.
- Decision: At start, the bridge compares the stored hash with the hash of the Worker code in the binary. When they differ, it deploys the new code. When this deploy fails, the bridge logs a warning and uses the old Worker.
- Why: Both agents act on the same repository. With two GitHub App webhooks, GitHub would send each event two times, with different delivery IDs. The bridge would then handle the event two times. One repository webhook sends each event one time.
- Why: The GitHub App is a login that the bridge has already. The `gh` login of the person would need one more login step for a new person.
- Why: The person must not do the Cloudflare steps by hand. wrangler gives an OAuth login, so the person only clicks "Allow".
- Why: The normal login sends the browser back to a server on the Mac. That fails when the person uses a phone or a remote session. The device flow does not need that.
- Why: The login of the person can lack `workers_scripts:write`, and Cloudflare then refuses the subdomain request. A separate login has the correct scopes, and does not change the login of the person.
- Why: The subdomain name must be free in all of Cloudflare, so it has a random part.
- Why: The Linear API cannot change the webhook URL of an app that was made in the Linear UI. The Worker address does not change, so the person sets it one time.
- Why: The Worker code is part of the binary. A new bridge version must not run with an old Worker, and the person must not run the setup again for it.
- Why: The old Worker still keeps and relays the webhooks, so a failed update only delays the new code.
- Effect: The setup needs Node.js for npx. Without npx, the setup fails with a message to install Node.js.
- Effect: The Durable Object class is created once, with the migration tag `v1`. A Worker that has this tag gets no migration on the next upload.
- Effect: wrangler does not see the secrets of the bridge, as the agents do not.
- Effect: Without a stored relay, the bridge uses only its server.

## ADR-042: The bridge shows its state in the macOS menu bar

- Date: 2026-12-12
- Status: accepted. The symbol "⇄" is replaced by ADR-053.
- Scope: `menubar/`, `services/agent_run/`, `infra/webhook_relay_client.go`, `main.go`.
- Decision: The menu bar app is the bridge itself, written in Go. It uses the library `fyne.io/systray`.
- Decision: When `MENU_BAR` is `true`, the bridge gives the main thread to the menu, and runs the server and the relay beside it. When `MENU_BAR` is empty, the bridge runs without the menu.
- Decision: The menu shows the state of the relay, each run that works or waits, and the last usage of each agent. It reads this state every 5 seconds, and shows at most 10 runs.
- Decision: The menu bar shows the symbol "⇄", and the number of runs that work or wait for a usage limit.
- Decision: The menu item "Quit bridge" starts the same shutdown as a stop signal. Unfinished runs continue at the next start.
- Decision: The agent run service keeps the last usage of each agent in memory. A run at the usage limit counts as 100%, with the reset time.
- Why: The menu reads the services directly, so the bridge needs no status server and no second process.
- Why: macOS runs the menu bar only on the main thread of a program.
- Why: The menu of macOS does not scroll well, so a long list of runs is cut.
- Why: The bridge must run without a menu too, for example in a terminal or in the tests.
- Effect: The menu can show only text items and a quit item. It has no windows.
- Effect: The usage is not known after a start until a run of the agent ends.
- Effect: The build needs cgo on macOS, because `fyne.io/systray` uses the menu bar API of macOS.

## ADR-043: The bridge always loads .env when the file exists

- Date: 2026-12-12
- Status: accepted. ADR-045 adds a second place for `.env`.
- Scope: `main.go`, `.env.example`.
- Decision: At the start, `main.go` loads `.env` from the working directory when the file exists. A missing file is not an error.
- Decision: A setting that the shell sets wins over the same setting in `.env`.
- Decision: `ENVIRONMENT` now selects only the log format.
- Why: The bridge runs only on the Mac of its user, and its settings are in `.env`.
- Why: A program that macOS starts at login gets no `ENVIRONMENT` value from a shell.
- Why: The shell value wins, so a user can change one setting for one start, for example `MENU_BAR=true`.
- Effect: `go run .` works with no other setting.

## ADR-044: The menu bar manages the projects with macOS dialogs

- Date: 2026-12-12
- Status: accepted. ADR-056 replaces its `osascript` dialogs with native dialogs. ADR-060 moves "Remove…" into the project dialog.
- Scope: `menubar/project_menu.go`, `infra/mac_dialog_client.go`, `services/project/`, `commands/project/`.
- Decision: The menu has a Projects submenu. It lists the projects, and it adds and removes a project like `project add` and `project remove`.
- Decision: "Add project…" asks for the folder of the repository clone, then for the URL of the Linear project.
- Decision: The project service reads the GitHub repository from the `origin` remote of the folder when the input gives no repository. It accepts the SSH and HTTPS forms of a GitHub remote.
- Decision: The project service reads the slug ID from a Linear project URL. Before, only the command did this.
- Decision: "Remove…" asks for a confirmation before it deletes the project.
- Decision: The dialogs run through `osascript`. The text of the user goes to the script as arguments, never as script code.
- Decision: The submenu shows at most 20 projects. It reads the projects with the rest of the menu, every 5 seconds.
- Why: A clone of a GitHub repository already knows its repository, so the user does not type it.
- Why: The command and the menu use the same service, so both accept the same input.
- Why: `osascript` is part of macOS, so the bridge needs no window library.
- Why: A program in the menu bar is not the front program, so the script brings `osascript` to the front first. Without this, the dialog can open behind other windows.
- Effect: `--github-repository` of `project add` is optional now.
- Effect: The menu shows only one dialog at a time. A click during a dialog does nothing.

## ADR-045: The bridge installs as a menu bar app that starts at login

- Date: 2026-12-12
- Status: accepted. ADR-049 replaces the LaunchAgent. ADR-051 replaces the names of the app, the log and the data folder.
- Scope: `scripts/install_app.sh`, `scripts/uninstall_app.sh`, `Makefile`, `main.go`.
- Decision: `make install-app` builds `~/Applications/Coding Agent Bridge.app` and signs it ad hoc. The app has no Dock icon.
- Decision: The install writes a LaunchAgent. It starts the app at login with `MENU_BAR=true`, and writes the logs to `~/Library/Logs/coding-agent-bridge.log`.
- Decision: The LaunchAgent restarts the bridge after a crash, but not after "Quit bridge".
- Decision: The LaunchAgent gets the `PATH` of the shell that runs the install.
- Decision: When the working folder has no `.env`, the bridge loads `~/Library/Application Support/coding-agent-bridge/.env`. The install copies `.env` there once, and keeps a file that is there already.
- Decision: The server mode takes a lock on the file `<DATABASE_PATH>.lock`. A second bridge stops at the start.
- Decision: `make uninstall-app` removes the app and the LaunchAgent. The data and the settings stay.
- Why: macOS starts a LaunchAgent with a minimal `PATH`. Without the shell `PATH`, the bridge cannot find `claude`, `codex`, `git` and `npx`.
- Why: An app that macOS starts has no repository folder as its working folder.
- Why: "Quit bridge" ends with exit code 0. The user wants the bridge to stay stopped then.
- Why: Two bridges on one database start the same agent runs twice.
- Effect: The app uses its own copy of the settings. A change to `.env` in the repository does not reach the app.
- Effect: The bridge must be installed again after a code change.

## ADR-046: The paths and the server address have defaults

- Date: 2026-12-12
- Status: accepted. ADR-051 replaces the name of the data folder.
- Scope: `bridge_data/`, `databases/`, `infra/central_infra.go`, `services/agent_run/`, `main.go`, `.env.example`.
- Decision: The data folder of the bridge is `~/Library/Application Support/coding-agent-bridge`. The package `bridge_data` gives its path.
- Decision: An empty path setting means a default in the data folder. `DATABASE_PATH` means `bridge.db`, and `WORKTREES_PATH` means `worktrees`.
- Decision: An empty key path of a GitHub App means `github-apps/claude.pem` or `github-apps/codex.pem`.
- Decision: An empty `SERVER_BIND_ADDRESS` means `127.0.0.1`. An empty `SERVER_BIND_PORT` means `8080`.
- Decision: Wrangler keeps its login and cache in the data folder, also when `DATABASE_PATH` points to another folder.
- Why: A new user must not write paths. A path in `.env` must be a full path, so it contains the name of the user.
- Why: The relay brings the webhooks to the bridge on this Mac, so the server needs no other interface.
- Effect: A path in `.env` still wins over its default.
- Effect: Before, an empty `SERVER_BIND_ADDRESS` meant all interfaces.

## ADR-047: The menu creates the GitHub Apps with the manifest flow

- Date: 2026-12-12
- Status: accepted. ADR-049 replaces the restart through the LaunchAgent.
- Scope: `services/github_app_setup/`, `controllers/github_app_setup/`, `infra/github_app_manifest_client.go`, `menubar/setup_menu.go`, `bridge_data/`, `main.go`.
- Decision: The Setup submenu has "Set up GitHub app for Claude…" and "…for Codex…". An agent that has an app ID already shows "set up" instead.
- Decision: The item opens a local page in the browser. The page sends the manifest of the app to GitHub. The person creates the app on GitHub.
- Decision: GitHub sends the browser back to `/setup/github-app/callback` with a one-time code. The bridge gets the app ID and the private key with this code.
- Decision: The bridge writes the key to the default key path, with access for the user only. It writes the app ID to `settings.env` in the data folder.
- Decision: When `GITHUB_WEBHOOK_SECRET` is empty, the setup creates it and saves it in `settings.env`.
- Decision: The app is private. It asks for contents, pull requests and repository webhooks with write access. It has no app webhook.
- Decision: After the app is saved, the browser goes to the GitHub page that installs the app on repositories.
- Decision: Then the bridge stops. Under the LaunchAgent, it ends with exit code 75, and the LaunchAgent starts it again. In a terminal, the person starts it again.
- Decision: The LaunchAgent sets `BRIDGE_LAUNCH_AGENT=true`, so the bridge knows who starts it again.
- Decision: The bridge loads `settings.env` after `.env`. Only the bridge writes `settings.env`.
- Why: The manifest flow needs no copied ID and no downloaded key file.
- Why: The bridge reads its settings only at the start, so a new app needs a restart.
- Why: A restart needs a new process. When the bridge replaces its program in the same process, macOS does not show the menu icon again.
- Why: The setup does not replace an app, because an app ID in `.env` wins over the one in `settings.env`.
- Why: The repository webhooks deliver the GitHub events, so the app needs no webhook (see ADR-041).
- Why: Only one setup waits at a time, and an unguessable state ties the answer of GitHub to it. A state works once and for one hour, because the code of GitHub works for one hour.
- Why: The relay accepts only the webhook paths, so the setup pages are open only on this Mac.
- Effect: `services.NewRandomHex` replaces the copy in the webhook relay service.
- Effect: The GitHub clients share `githubAPIClient` for their requests.

## ADR-048: The relay setup uses a Cloudflare API token, and the bridge starts with no settings

- Date: 2026-12-12
- Status: accepted
- Scope: `services/webhook_relay/`, `commands/webhook_relay/`, `menubar/setup_menu.go`, `infra/mac_dialog_client.go`, `infra/linear_client.go`, `infra/central_infra.go`, `infra/agent_cli_client.go`, `middlewares/webhook_signature_middleware.go`.
- Decision: The relay setup takes a Cloudflare API token. The bridge does not run wrangler and does not need Node.js.
- Decision: The menu item "Set up webhook relay…" opens the Cloudflare token page. The page has the permissions "Workers Scripts: Edit" and "Account Settings: Read" filled in. The person creates the token and pastes it into a dialog that hides the text.
- Decision: The command `relay setup` reads the token from `CLOUDFLARE_API_TOKEN`. Without the token, it shows the address of the token page.
- Decision: After a successful deploy, the bridge stores the token as `CLOUDFLARE_API_TOKEN` in `settings.env`. At start, the bridge uses this token to deploy new Worker code. Without a token, it logs a warning and uses the old Worker.
- Decision: The agents do not see the settings that start with `CLOUDFLARE_`.
- Decision: The relay setup shows the Linear webhook URL of each agent, also of an agent with no Linear app yet.
- Decision: The menu item "Show setup details…" shows the stored relay addresses, and which GitHub and Linear apps are set up. It changes nothing.
- Decision: The bridge starts when no Linear app is set. Each Linear read then fails with "no Linear app is set up".
- Decision: The bridge starts when no webhook secret is set. A Linear webhook of an agent with no secret gets "not found". A GitHub webhook gets "unauthorized" when `GITHUB_WEBHOOK_SECRET` is empty.
- Why: The bridge must work on each Mac. Many Macs have no Node.js, and the person must not install it.
- Why: A token that the person creates has only the permissions that the relay needs.
- Why: The person enters the Linear webhook URL when they create the Linear app, so the URL must exist before the app.
- Why: The relay addresses do not change. The person must find them again without a new setup.
- Why: The bridge must deploy new Worker code without a new login, so it keeps the token.
- Why: A new person sets up the apps and the relay from the menu. The menu exists only when the bridge runs, so the bridge must start before the setup is done.
- Effect: The wrangler login of ADR-041 is removed. A relay that was set up with wrangler gets new Worker code only after the person sets up the relay again.

## ADR-049: The app opens like other Mac apps, and the person chooses "Open at Login"

- Date: 2026-12-12
- Status: accepted. ADR-051 replaces the name of the log.
- Scope: `main.go`, `bridge_data/bridge_data.go`, `infra/mac_login_item_client.go`, `menubar/login_item_menu.go`, `menubar/setup_menu.go`, `scripts/install_app.sh`, `scripts/uninstall_app.sh`.
- Decision: The install does not write a LaunchAgent. It removes the LaunchAgent of earlier versions, and opens the app.
- Decision: The person opens the app from Finder, Spotlight or Launchpad. When the bridge runs from an app, it always shows the menu, and writes its logs to `~/Library/Logs/coding-agent-bridge.log`.
- Decision: When the bridge runs from an app, it takes `PATH` from the login shell of the person. It runs the shell interactively, so the shell also reads `.zshrc`.
- Decision: A second copy of the app finds the lock of ADR-045, and stops without an error.
- Decision: The menu item "Open at Login" has a check mark. It registers the app with SMAppService of macOS. The app then also shows in System Settings > General > Login Items. When macOS asks for approval, the menu opens these settings.
- Decision: After a setup, the app opens a new copy of itself with `open -n`, and stops. The new copy waits up to 2 minutes for the lock, because the old copy stops its runs first.
- Decision: The app needs macOS 13 or later.
- Why: The person expects to start and stop the app like other Mac apps.
- Why: SMAppService is the macOS service for login items. The person sees the item in System Settings and can switch it off there too.
- Why: A program that macOS starts gets a short `PATH`. The agents need `claude`, `codex`, `git` and `gh`, which are often in folders that only the shell files add. A release app has no install shell that can give its `PATH`.
- Why: The old bridge holds the lock until it ends. Its runs can take up to 40 seconds to stop.
- Effect: macOS does not start the bridge again after a crash.
- Effect: A bridge that runs with `go run` has no "Open at Login", and stops at a restart. The person starts it again.

## ADR-050: The menu guides the person through the Linear app setup

- Date: 2026-12-13
- Status: accepted
- Scope: `services/linear_app_setup/`, `infra/linear_client.go`, `infra/mac_dialog_client.go`, `menubar/setup_menu.go`, `.env.example`.
- Decision: The Setup menu has "Set up Linear app for Claude…" and "Set up Linear app for Codex…". An agent with a Linear app shows "Linear app for <agent>: set up" instead.
- Decision: The setup needs the webhook relay. Without a relay, it tells the person to set up the relay first.
- Decision: The setup copies the Linear webhook URL of the agent to the clipboard. A dialog lists the settings of the app: the agent name, client credentials on, webhooks on with the URL, and "Agent session events". Then the menu opens the Linear page that creates an app.
- Decision: Dialogs then ask for the client ID, the client secret and the webhook signing secret. The secret dialogs hide the text.
- Decision: The bridge requests a Linear access token with the client ID and secret before it saves them. When Linear refuses, the bridge saves nothing, and tells the person to check the values and the client credentials switch.
- Decision: The bridge saves the three values in `settings.env`, and restarts.
- Decision: The setup refuses an agent whose client ID is set already.
- Decision: `.env.example` leaves the app settings and the webhook secrets empty.
- Why: Linear has no API that creates an app, so the person must create it on the Linear page.
- Why: A wrong value would show only when the first webhook arrives. The token request finds a wrong client ID or secret at once. It also installs the app in the workspace, as ADR-018 describes.
- Why: A value in `.env` wins over `settings.env`, so the bridge would not use a second app. A placeholder in `.env` would block the setup in the same way.
- Effect: Only a workspace admin can install the app with the token request.
- Effect: The bridge cannot check the webhook signing secret. A wrong secret shows as refused webhooks in the log.

## ADR-051: The app has the name Fidi

- Date: 2026-12-13
- Status: accepted
- Scope: the whole repo.
- Decision: The app has the name Fidi. Fidi is short for Fidipid, the Croatian name of Pheidippides. He ran from Marathon to Athens with a message.
- Decision: The Go module is `github.com/davidh16/fidi`. The command is `fidi`. The app is `~/Applications/Fidi.app`, with the bundle ID `com.github.davidh16.fidi`.
- Decision: The data folder is `~/Library/Application Support/fidi`. The log is `~/Library/Logs/fidi.log`.
- Decision: The menu, the dialogs, the messages in Linear and the description of new GitHub Apps say "Fidi".
- Decision: The install removes `Coding Agent Bridge.app`. It moves the old data folder and the old log to the new paths. A symbolic link at the old data path points to the new folder.
- Decision: The relay Worker keeps the name `coding-agent-bridge-relay`.
- Decision: The code keeps the word "bridge" in its names, for example `bridge_data` and `bridgeMenu`. The word tells what the program does.
- Why: A short name is easy to remember and to type.
- Why: The database and git store full paths into the data folder, for example the paths of the worktrees. The link keeps these paths working.
- Why: The Linear webhook URL of an app made on the Linear page cannot change. A new Worker name gives a new URL.
- Effect: macOS ties "Open at Login" to the bundle ID. After the rename, the person chooses "Open at Login" again.
- Effect: The GitHub repository must have the name `davidh16/fidi`, so that `go install` finds the module.

## ADR-052: The menu changes the allowed GitHub logins

- Date: 2026-12-13
- Status: accepted
- Scope: `services/github_webhook/`, `menubar/setup_menu.go`, `infra/mac_dialog_client.go`, `.env.example`.
- Decision: The Setup menu has "Allowed GitHub logins…". A dialog shows the current logins of ADR-032, and the person edits them.
- Decision: Commas or spaces separate the logins. The bridge stores them in lowercase, without duplicates, and in alphabetical order.
- Decision: The bridge refuses a login that GitHub does not allow: other characters than letters, digits and single hyphens, a hyphen at the start or the end, or more than 39 characters. Then it saves nothing.
- Decision: An empty list is allowed. The menu asks the person to confirm it first.
- Decision: The bridge saves the list in `settings.env` and uses it at once, with no restart.
- Decision: `.env.example` leaves `GITHUB_ALLOWED_LOGINS` empty.
- Why: The person must be able to add a teammate without a text editor.
- Why: A typing error in a login would let no comment of that person reach an agent, and nothing would show the error.
- Why: A restart stops the running agents for a while, and a change to the list does not need one.
- Why: A value in `.env` wins over `settings.env` at the next start, so a placeholder in `.env` would undo the change of the menu.
- Effect: When `.env` sets `GITHUB_ALLOWED_LOGINS`, the change of the menu works only until the next start.

## ADR-053: A runner with a crested helmet is the icon of Fidi

- Date: 2026-12-13
- Status: accepted
- Scope: `assets/`, `menubar/icons/`, `menubar/bridge_menu.go`, `menubar/bridge_menu_titles.go`, `scripts/install_app.sh`.
- Decision: The app icon is a navy runner with a red crested helmet, on a light background.
- Decision: The menu bar shows only the helmet, as a one-color template image. The number of active runs follows it, as before. With no active run, only the helmet shows.
- Decision: The SVG files in `assets/` are the source. The repo also holds the PNG and the `.icns` file made from them.
- Decision: `install_app.sh` copies `assets/Fidi.icns` into the app, and names it in `Info.plist`.
- Why: The runner is the meaning of the name Fidi. Pheidippides was the runner who carried the message from Marathon to Athens.
- Why: At the size of the menu bar, the arms and legs of the runner become too thin to see. The helmet stays clear.
- Why: macOS shows a template image in black or white to match the menu bar, as it does for its own icons.
- Why: With the made files in the repo, a build needs no drawing tool.
- Effect: A change to an icon needs a new PNG or `.icns` file, made from the changed SVG.

## ADR-054: A GitHub Release holds a universal app, and a curl script installs it

- Date: 2026-12-13
- Status: accepted
- Scope: `scripts/build_app.sh`, `scripts/install_app.sh`, `scripts/install.sh`, `.github/workflows/release.yml`.
- Decision: `build_app.sh` builds `Fidi.app` with one universal program for Apple Silicon and Intel Macs. Both `install_app.sh` and the release use it.
- Decision: The app has an ad-hoc signature. Apple does not notarize it.
- Decision: A tag that starts with `v`, such as `v0.1.0`, starts the release workflow. The workflow runs the tests on macOS, builds the app, and publishes `Fidi.zip` and its SHA-256 checksum as a GitHub Release.
- Decision: The version in `Info.plist` is the tag without the `v`. A local build has the version `0.0.0-dev`.
- Decision: `install.sh` downloads the latest release, checks the checksum, stops a running Fidi, and puts the app in `~/Applications`. Then it opens the app.
- Decision: `install.sh` warns when git, gh, claude or codex is missing. It does not install them.
- Decision: Only `install_app.sh` moves the data of the old name of ADR-051. `install.sh` does not.
- Why: The person must be able to install Fidi on any Mac without Go and without the repo.
- Why: The menu and SQLite use C code, so Go cannot build both chip types in one step. Each chip type gets its own build, and `lipo` joins them.
- Why: macOS on Apple Silicon runs no unsigned code. Notarization needs a paid Apple Developer account.
- Why: curl does not mark a downloaded file with the quarantine flag of macOS. So macOS opens the app without a warning, although Apple did not notarize it.
- Why: A damaged or changed download must not replace a working app.
- Why: Only the first installs had the old name, and those installs used `install_app.sh`.
- Effect: A download from a browser gets the quarantine flag. macOS then blocks the app until the person allows it in System Settings.
- Effect: The repo must be public, because `install.sh` downloads the release without a login.

## ADR-055: Each agent has its own context handoff limit, and the menu changes it

- Date: 2026-12-13
- Status: accepted
- Scope: `services/agent_run/`, `menubar/setup_menu.go`, `infra/agent_cli_client.go`, `.env.example`.
- Decision: `CONTEXT_HANDOFF_CLAUDE_TOKENS` and `CONTEXT_HANDOFF_CODEX_TOKENS` replace `CONTEXT_HANDOFF_TOKENS` of ADR-037. Empty means 250000.
- Decision: The Setup menu has "Context handoff limit for claude…" and "…for codex…". A dialog shows the current limit, and the person changes it.
- Decision: A limit is a number of tokens from 50000 to 1000000. Commas, underscores and spaces in the number are allowed.
- Decision: The bridge refuses a limit outside this range. At startup, such a setting stops the bridge with an error.
- Decision: The bridge saves the limit in `settings.env`, and uses it from the next run on, with no restart.
- Decision: The agents do not see the settings that start with `CONTEXT_HANDOFF_`.
- Why: Claude and Codex have different context sizes, so one limit cannot fit both.
- Why: The person must be able to change the limit without a text editor.
- Why: Below 50000 tokens, an agent would hand off after almost every run. Above 1000000 tokens, no current model can reach the limit.
- Why: The bridge checks the limit only after a run, so a new limit needs no restart.
- Effect: A value in `.env` wins over `settings.env` at the next start, as in ADR-052.

## ADR-056: Fidi shows its dialogs in its own native window

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/mac_dialog_client.go`, `menubar/`.
- Decision: Fidi shows each dialog in its own AppKit window. The folder dialog uses `NSOpenPanel`. This replaces the `osascript` dialogs of ADR-044.
- Decision: Each dialog shows the app icon and "Fidi", then a bold title. A success, warning or error dialog shows a green, orange or red symbol before the title.
- Decision: A dialog is a list of blocks: text, small notes, numbered steps, and sections. A section is a rounded card with a small heading and one row for each item.
- Decision: A status row shows a green checkmark or an empty circle. A copy row shows an address on one line, with a button that copies it.
- Decision: In the setup details, a part that is not set up has a "Set Up…" button. The button closes the details and starts that setup.
- Decision: Each dialog has a main button with a clear name, such as "Save" or "Open Linear". Return presses it, and Esc presses "Cancel". The main button of a dialog that deletes something is red.
- Decision: The context handoff limit uses a slider from 50000 to 1000000 tokens, in steps of 10000, and a number field. The field takes any whole number, and the service checks the range.
- Decision: The dialogs run on the main thread. A menu click calls them from its own goroutine, and waits until the dialog closes.
- Decision: Fidi adds a hidden Edit menu, so Cmd+C, Cmd+V, Cmd+X, Cmd+A and Cmd+Z work in the text fields.
- Decision: The Setup menu has one submenu for each agent. The submenu shows its Linear app and GitHub app, and the context handoff limit with its current value.
- Decision: A part that is set up shows a checkmark and cannot be clicked. A part that is not set up shows "Set up …".
- Why: `osascript` must bring itself to the front before each dialog, and this step takes about 2 seconds. Fidi is an app already, so it comes to the front at once.
- Why: A dialog through System Events also opens fast, but macOS then asks the person for permission to control System Events.
- Why: `display dialog` and `NSAlert` show only one block of text. Checkmarks, cards and short rows show the setup state at a glance.
- Why: A long address that wraps over several lines is hard to read and to copy. A copy button copies the full address in one click.
- Why: A slider shows the range and the current limit at a glance. The number field lets the person enter an exact value.
- Why: A menu bar app has no main menu. A text field gets the copy and paste keys only from the Edit menu, and the setup steps paste tokens.
- Why: A flat Setup menu repeats each setup item for each agent. A submenu for each agent keeps the menu short.
- Effect: A dialog opens in a fraction of a second.
- Effect: Only one dialog shows at a time, because all dialogs share the main thread.
- Effect: A dialog that is open stays open when the context of its caller ends.
- Effect: Saving a new context handoff limit shows no confirmation dialog. The menu item shows the saved value.
- Effect: The Setup menu shows the setup state of the start. A finished setup restarts Fidi, so the menu shows the new state.
- Effect: `MinContextHandoffTokens` and `MaxContextHandoffTokens` of `services/agent_run/` are exported, so the slider uses the same range as the service.

## ADR-057: Fidi runs on Linux with its tray menu

- Date: 2026-12-13
- Status: accepted. ADR-058 replaces the decisions on the tray icon and on the Linux dialogs.
- Scope: `bridge_data/`, `infra/`, `menubar/`, `main.go`, `scripts/install_linux_app.sh`.
- Decision: Fidi builds for macOS and Linux. Code for one system is in a file that ends with `_darwin.go` or `_linux.go`.
- Decision: The dialog client sends the same JSON description of a dialog to the window code of each system.
- Decision: On Linux, the data stays in `~/.config/fidi`, and the logs go to `~/.local/state/fidi/fidi.log`.
- Decision: The Linux desktop entry sets `FIDI_DESKTOP_APP=true`. Only then does the program show the menu and write its logs to a file.
- Decision: On Linux, "Open at Login" writes `fidi.desktop` in `~/.config/autostart`. A restart starts the program again in a new session.
- Decision: The Linux tray shows the app icon in color.
- Decision: Until the Linux dialogs are ready, each Linux dialog shows a desktop notification and acts as canceled.
- Why: Some people run the agents on a Linux desktop, and they want the same menu as on macOS.
- Why: A Linux program has no app bundle, so the desktop entry must tell the program that it runs as the app.
- Why: A Linux panel can be light or dark, and Linux has no template images. A color icon shows on both.
- Effect: The menu code and the dialog descriptions are the same on both systems.
- Effect: On GNOME, the tray icon shows only with the AppIndicator extension.
- Effect: Until the Linux dialogs are ready, the setup on Linux uses the `fidi` commands in a terminal.

## ADR-058: The Linux dialogs use GTK 4 and libadwaita

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/dialog_client_linux.go`, `menubar/menu_bar_icon_linux.go`, `infra/login_item_client_linux.go`, `scripts/install_linux_app.sh`.
- Decision: On Linux, the dialogs are GTK 4 windows with libadwaita widgets. They show the same blocks as the macOS dialogs.
- Decision: The C code reads the JSON description of the dialog with json-glib, and writes the result with json-glib.
- Decision: One thread runs all GTK calls. Fidi starts it at the first dialog.
- Decision: The Go code sends neutral icon names. Each system maps them to its own icons.
- Decision: The Linux tray shows the helmet in white.
- Decision: The desktop entries give the full path of a PNG icon, and set `StartupWMClass=fidi`.
- Why: GTK 4 and libadwaita are the toolkit of GNOME, the desktop of Ubuntu. The dialogs then look like the other apps of the desktop.
- Why: GTK must run all its calls on the thread that started it. Go can run a goroutine on one fixed thread.
- Why: macOS has SF Symbols, and Linux has icon themes. The names of one do not exist in the other.
- Why: The top bar of Ubuntu and GNOME is dark, so a white helmet shows well. A full color icon was too large for the bar.
- Why: The app grid did not show the icon when the entry gave only its name. A full path does not need the icon cache.
- Why: The dialog windows set the program name `fidi`. `StartupWMClass` connects them to the entry, so they show the Fidi icon.
- Effect: The Linux build needs cgo, and the headers of GTK 4, libadwaita and json-glib. The install script checks for them.
- Effect: Without a graphical desktop, a dialog returns an error.
- Effect: On a light top bar, the white helmet is hard to see.

## ADR-059: The releases contain Linux packages, and one install command works on both systems

- Date: 2026-12-13
- Status: accepted
- Scope: `.github/workflows/release.yml`, `scripts/install.sh`, `scripts/build_linux_package.sh`, `scripts/install_linux_files.sh`, `scripts/install_linux_app.sh`, `infra/dialog_client_linux.go`.
- Decision: Each release contains `fidi-linux-amd64.tar.gz` and `fidi-linux-arm64.tar.gz`, each with a `.sha256` file. A package holds the program, the icons and `install_linux_files.sh`.
- Decision: The release workflow builds the Linux packages on Ubuntu 24.04.
- Decision: `install.sh` installs the Mac app on macOS and the Linux package on Linux. On Linux, it first checks for the GTK 4, libadwaita and json-glib libraries.
- Decision: The install from a clone and the install from a release both use `install_linux_files.sh`.
- Decision: The dialog styles use the named colors of libadwaita, such as `@accent_bg_color`, not CSS variables.
- Why: Without a package, a Linux user had to install Go, gcc and the GTK headers before the first start.
- Why: A Linux program runs only on systems whose libraries are as new as those of the build system, or newer. Ubuntu 24.04 is the oldest supported Ubuntu LTS with GTK 4 and libadwaita.
- Why: The program does not include its own copies of GTK and libadwaita. Every GNOME desktop has them, and their versions must match the desktop.
- Why: GTK 4.14 on Ubuntu 24.04 does not read CSS variables. Newer GTK versions still read the named colors.
- Effect: The program needs the GTK 4, libadwaita and json-glib libraries of the system.
- Effect: A system older than Ubuntu 24.04 cannot run the release package. It can build Fidi from a clone.
- Effect: ADR-057 and ADR-058 stay valid. Only the place of the install steps changes.

## ADR-060: Fidi stores the webhook state of each project, and the project dialog finishes the setup

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/github_app_client.go`, `infra/dialog_client*.go`, `services/webhook_relay/`, `repos/project/`, the table `projects`, `menubar/project_menu.go`, `commands/project/project_command.go`.
- Decision: GitHub answers 404 when Fidi asks for the installation of an app on a repository. Fidi then returns the error `ErrGithubAppNotInstalled`.
- Decision: When no app of an agent is installed on the repository, the webhook relay service returns a business error with the category `GITHUB_APP_NOT_INSTALLED`.
- Decision: The column `projects.github_webhook_set` stores whether the repository webhook sends to the relay. Each attempt to set the webhook updates it: `project add`, `project connect`, the project dialog and `relay setup`.
- Decision: When a relay is set up, the Projects menu shows ⚠ before each project with no webhook.
- Decision: A click on a project opens the project dialog. The dialog shows the repository, the clone and the webhook state. It removes the project too.
- Decision: The project dialog shows for the GitHub App of each agent whether it is installed on the repository. A missing app has an Install button that opens its install page. Fidi asks GitHub each time the dialog opens, and does not store the answer.
- Decision: After an Install button, the dialog shows Check Again, which asks GitHub again. When the webhook is not set, the dialog shows Finish Setup, which sets the webhook again.
- Decision: After `project add` in the menu, the project dialog shows the added project. The menu shows ⚠ only for a missing webhook, not for a missing app.
- Decision: The command `fidi project connect --github-repository <owner/name>` sets the webhook again. `project add` and `project connect` print the install state of each app, and the install page of a missing app.
- Decision: The install page of an app is `https://github.com/apps/<slug>/installations/new`. Fidi reads the slug from `GET /app` one time.
- Decision: An error dialog does not show the general message of an internal error. It shows only the cause.
- Why: A new repository often does not have the apps yet. Without the apps, the agents cannot push code, and the webhook is not set. The person must know which apps to install, and where.
- Why: The person must be able to finish the setup later, without removing the project. The stored state shows which projects need it, with no GitHub request each time the menu opens.
- Why: The webhook needs only one app. An agent needs its own app to push code, so the person must see each app. A project can use only one agent on purpose, so a missing app is not a warning.
- Why: The person can install or remove an app on GitHub at any time. A stored install state would become wrong.
- Why: `relay setup` needs a Cloudflare API token. A person who added a project from the menu often does not have this token.
- Why: The general message "The server failed to process the request." does not help the person of a desktop app.
- Effect: A project that existed before this change starts with no stored webhook. It shows ⚠ until Finish Setup, `project connect` or `relay setup` sets its webhook.
- Effect: This entry replaces the rule of ADR-041 that `project add` tells the person to run `relay setup` again.
- Effect: A project in the menu has no submenu. Its Remove item moved into the project dialog.
- Effect: `GithubAppClientInterface` has the methods `GetAppInstallPageURL` and `IsAppInstalledOnRepository`. `ChooseAction` can show a Cancel button. A row button of a dialog can be red.

## ADR-061: The relay keeps a registry of the computers that run Fidi

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`, `infra/webhook_relay_client.go`, `bridge_data/computer_identity.go`, `main.go`, `menubar/bridge_menu*.go`.
- Decision: Each computer has a random computer ID and a computer name. Fidi makes them at the first start and stores them in `settings.env` as `FIDI_COMPUTER_ID` and `FIDI_COMPUTER_NAME`.
- Decision: The default computer name comes from the hostname. It has only lowercase letters, digits and single dashes, and at most 40 characters.
- Decision: Fidi sends the ID and the name in the headers `X-Fidi-Computer-Id` and `X-Fidi-Computer-Name` when it connects to the relay.
- Decision: The relay stores each computer in the table `computers`. A new connection of a computer closes only the old connection of the same computer.
- Decision: The relay refuses a connection with no valid ID or name (400), a removed computer (403), and a name that another ID has (409). The table `removed_computers` holds the removed IDs.
- Decision: After a refusal, Fidi stops reconnecting. The menu shows the text of the relay.
- Decision: After each connect, Fidi sends `{"type":"projects","projects":[...]}`. Each project has its Linear project ID and its GitHub repository. Fidi reads its projects every 30 seconds, and sends the list again when it changed.
- Why: The person wants to run Fidi on more than one computer, with the same Linear and GitHub apps. The relay must know which computers exist and which projects each has. Issue #2 describes the full design.
- Why: The ID identifies a computer. It is random, so two computers cannot get the same ID. An export of the settings must not copy it.
- Why: The computer name becomes the name of a Linear label in a later step. Two computers with one name would give one label for two owners.
- Why: A refused connection gets the same answer again. More attempts only fill the log.
- Why: The command `fidi project add` runs in a separate process. The periodic read also sees the projects that it adds.
- Effect: A Fidi version without a computer ID cannot connect to this relay.
- Effect: ADR-063 says which computers get each webhook.

## ADR-062: The relay writes the Computer labels to Linear with the client of an agent app

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`, `services/webhook_relay/`, the column `webhook_relays.worker_deploy_hash`.
- Decision: Fidi uploads the client ID, the client secret and the webhook secret of each Linear agent app as Worker secrets. The secrets have the names of the settings, for example `LINEAR_CLAUDE_CLIENT_ID`. Fidi uploads only the settings that have a value.
- Decision: The column `worker_deploy_hash` holds the SHA-256 of the Worker code and of each Worker secret. At each start, Fidi deploys the Worker again when the hash changed.
- Decision: The relay gets a Linear token with the `client_credentials` grant. It uses the Claude app, or the Codex app when the Claude app is not set. It asks for the same scopes as Fidi.
- Decision: The relay stores the token in the Durable Object. It asks for a new token one hour before the token expires, and after a 401 answer.
- Decision: The relay keeps a workspace label group "Computer" of the type `singleSelect`. The group has one label for each computer, with the name of the computer.
- Decision: Each connection of a computer starts a Durable Object alarm. The alarm finds the group and its labels again, and creates or renames the missing labels. It stores the label ID of each computer.
- Decision: When a label with the name of the computer exists, the relay uses it. A label that a person deleted comes back at the next connection.
- Why: In the next steps, the relay writes to Linear itself. It asks which computer owns an issue, also when no computer is on. Linear requires an activity within 10 seconds after a new agent session.
- Why: The relay needs the webhook secrets to check that a Linear webhook is real before it acts on it.
- Why: Linear keeps several tokens of an app valid when they have the same scopes. A token with other scopes replaces the tokens of the app, so the token of Fidi would stop working.
- Why: A token is valid for 30 days, and Linear keeps at most 1,000 tokens of an app. A new token for each request would push out the token of Fidi, and would add time.
- Why: A `singleSelect` group allows one label of the group on an issue. So an issue has at most one owner computer.
- Why: Cloudflare runs a failed alarm again. A slow or failed Linear request does not block the connection of the computer.
- Why: A setting change takes effect at the next start. The hash makes the next start upload the new secrets.
- Effect: The first start after this change deploys the Worker again, because the stored hash covers only the code. This needs the stored Cloudflare API token.
- Effect: Fidi stores a hash of the secrets, and not the secrets, in this column.

## ADR-063: The relay sends each webhook only to the computers that need it

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: When a webhook arrives, the relay writes its recipient computers into the table `webhook_recipients`. It sends the webhook only to these computers.
- Decision: A GitHub webhook goes to each computer that has a project with the repository of the webhook. The comparison ignores case.
- Decision: A Linear webhook goes to each registered computer when the relay has no webhook secret for its agent. ADR-064 routes the signed Linear webhooks.
- Decision: The relay does not store a webhook with no recipient. It still answers 200.
- Decision: An ack removes only the computer that sent it. The relay deletes the webhook when no recipient is left.
- Decision: A computer that connects gets only the stored webhooks that it did not confirm yet.
- Why: Each computer must get the webhooks of its own work, also when it was offline. One ack must not delete a webhook that another computer still needs.
- Why: Fidi ignores a pull request whose branch names no issue that it knows. So a computer that has the repository, but not the agent run, does nothing with the webhook.
- Why: A webhook with no recipient would stay for 7 days, and no computer would collect it.
- Effect: A webhook that arrives before the first computer registered is lost.

## ADR-064: The relay decides the owner computer of each issue, and sends its agent sessions only to the owner

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: The relay checks the `Linear-Signature` header of each Linear webhook with the webhook secret of the agent. It refuses a wrong signature with 401.
- Decision: When an agent session is created, the relay stores the webhook, and answers 200. A Durable Object alarm then decides the owner computer of the issue.
- Decision: The owner rules are in this order. First, the computer whose label the issue has. Second, the only computer that has the project of the issue. Third, the answer of the person to a question in the agent session.
- Decision: When no computer has the project, every computer is a candidate.
- Decision: The question is an elicitation with the signal `select`. It has one option for each candidate computer. The next message of the person is the answer. No computer gets that message.
- Decision: An answer that names no computer gets the question again. A stop before the answer deletes the waiting session and its webhooks.
- Decision: The relay stores the owner of each issue in the table `issue_owners`. All later webhooks of the session go only to the owner.
- Decision: The relay sends the waiting webhooks to the owner first. Then it adds the label of the owner to the issue, and removes the other labels of the group.
- Decision: When the owner is offline, the relay posts a thought: "Waiting for <computer> to connect. The work starts then."
- Decision: The relay posts in a session with the Linear app of the agent of that session. It keeps one token for each app in the table `linear_access_tokens`.
- Decision: A session that started before this change has no row in `agent_sessions`. Its webhooks go to every computer.
- Why: Several computers can have the same project. Exactly one computer must work on an issue.
- Why: A label is visible in Linear, and the person can change it. The answer to the question sets the label, so the relay asks only one time for each issue.
- Why: Linear refuses an activity in a session from another app. So the relay needs the token of each agent app.
- Why: The relay acts on the body of a webhook. Without the signature check, anybody who knows the address could start work on a computer.
- Why: The owner must post an activity within 10 seconds after a new session. So the webhooks go to the owner before the slower label requests.
- Effect: When the label request fails after the owner is stored, the relay only logs the failure. The next session of the issue then uses the rules again.
- Effect: The relay keeps a row for each owned session. A row of a session that waits for its owner is deleted after 7 days.


## ADR-065: A new Computer label moves the issue to another computer, with a handoff

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: The relay reads Issue webhooks from both Linear apps. It sends them to no computer. Each one puts the issue in the table `issue_label_checks`.
- Decision: The alarm reads the labels of each checked issue from Linear. When the Computer label names another computer than the owner, the move starts.
- Decision: An issue with no owner or with no Computer label does not change.
- Decision: At the start of a move, the relay stores a request for the old computer on the path `/api/v1/relay/issue-handover-request`. The sessions of the issue get the state `moving`. Their webhooks wait, also a stop.
- Decision: The old computer stops the work, and answers with a `handover` message that holds a handoff document. Only an answer from the old computer counts.
- Decision: The move ends at the answer, after 10 minutes, or at once when the old computer is offline. The relay then stores the new owner.
- Decision: At the end, the new computer gets the handoff on the path `/api/v1/relay/issue-handover`. Then it gets the webhooks of the issue that the old computer did not confirm, and then the waiting webhooks. Each of these webhooks gets a new ID after the ID of the handoff.
- Decision: When the label changes again during a move, only the new computer of the move changes.
- Decision: The relay posts a thought at the start of a move, and a response at the end. It posts them in the newest session of the issue.
- Why: The person moves an issue with the label, because the label is visible in Linear.
- Why: Linear shows a session as active after a thought, and as complete after a response. The new computer does no work until the person writes again.
- Why: Linear sends an Issue webhook for each change of an issue. Some of these webhooks arrive before the relay adds its own label. So an issue without a label keeps its owner.
- Why: The relay reads the labels from Linear, because the documentation of Linear does not list the fields of an Issue webhook.
- Why: The new computer must continue from the work of the old computer. The handoff and the pushed branch hold that work.
- Why: A computer that is offline cannot answer. It gets the request when it connects, so it does not continue a run of an issue that moved away.
- Why: The bridge handles the webhooks in the order of their IDs, also after a new connection. The new IDs put the handoff first.
- Effect: Linear must send Issue webhooks. The person turns on the category "Issues" in the webhook settings of one Linear app.
- Effect: The bridge handles the two relay paths. ADR-066 tells how.

## ADR-066: The bridge stops a moving issue, sends a handoff, and continues a moved issue

- Date: 2026-12-13
- Status: accepted
- Scope: `services/issue_move/`, `services/agent_run/`, `services/linear_webhook/`, `controllers/relay_message/`, `middlewares/relay_message_origin_middleware.go`, `infra/webhook_relay_outbox.go`.
- Decision: The paths `/api/v1/relay/issue-handover-request` and `/api/v1/relay/issue-handover` accept only the requests that the relay client hands to the router. Other requests get "not found".
- Decision: At a handover request, the bridge answers at once. The hand-over continues in the background.
- Decision: The hand-over stops the active run of the issue, and removes its waiting runs. The stopped session gets the reply "I stopped the work, because this issue moves to another computer."
- Decision: Then the agent of the main session continues its CLI session. It commits all changes as work in progress, pushes the branch, and writes a handoff document. It has 8 minutes for this.
- Decision: The bridge sends the handoff to the relay in a `handover` message. An issue that this computer does not know gets an empty handoff at once. A failed hand-over also sends an empty handoff.
- Decision: The messages for the relay wait in an outbox of at most 64 messages. The relay client sends them while it has a connection. A failed send puts the message back.
- Decision: On the new computer, a handoff goes into the table `received_issue_handoffs`, one row for each Linear issue. The next session of the issue gets it in its prompt once, and then the row is deleted.
- Decision: When the issue has a local branch, the new computer fetches origin and moves that branch to the pushed branch. It does only a fast-forward. A failure is logged, and the move continues.
- Decision: A new worktree starts from `origin/<branch>` when that branch exists, and else from the default branch.
- Decision: A message in an agent session that this computer does not know registers that session, when it has an issue and a text. A stop in such a session does nothing.
- Why: Only the relay can tell that an issue moves. A request from the internet must not stop work or add a handoff.
- Why: The relay client handles one message at a time, and it must keep reading pings. A hand-over can take minutes.
- Why: The agent pushes with the credentials of its GitHub app. The bridge itself has no credentials for the repository, so the agent must push.
- Why: The relay waits 10 minutes for the handoff. 8 minutes leave time to send it.
- Why: The relay ends a move without a handoff only after 10 minutes. An empty handoff ends the move at once when there is no work to hand over.
- Why: The outbox keeps a handoff while the connection is down. The limit stops a slow relay from filling the memory.
- Why: The handoff can arrive before the next session of the issue starts. The table keeps it also across a restart.
- Why: A fast-forward never removes work. When the branches have split, a person must decide.
- Why: The sessions of a moved issue were made on the old computer. The person writes in them, and the new computer must answer.
- Effect: The relay finishes a move as soon as the old computer sends the handoff.
- Effect: The person sees the stop reply in Linear on the old computer, and the thoughts of the relay about the move.

## ADR-067: The relay lists the computers, and removes a computer on request

- Date: 2026-12-14
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: `GET /relay/computers` returns each computer with its name, its projects, whether it is connected, and when the relay last heard from it.
- Decision: `DELETE /relay/computers/<id>` removes a computer. Both paths need the relay secret.
- Decision: The relay closes the connection of a removed computer, and refuses its ID from then on.
- Decision: The alarm deletes the Linear label of a removed computer.
- Decision: The relay drops the webhooks that the removed computer did not confirm.
- Decision: The issues of a removed computer have no owner. At the next webhook of an issue, the relay decides a new owner with the usual rules.
- Decision: A move from a removed computer ends at once, with no handoff. A move to a removed computer goes back to the old computer.
- Why: A person removes a computer before they delete Fidi from it, or when the computer is lost. The other computers must not wait for it.
- Why: The bridge needs an answer for each request, so the paths use HTTP and not the WebSocket.
- Why: Only a person who has the relay secret runs Fidi with this relay. So the relay secret is enough to remove a computer.
- Why: A removed computer cannot do the work of its webhooks. The next webhook of an issue reaches the new owner.
- Effect: The Computers dialog of the bridge uses these paths.
- Effect: A removed computer joins again only with a new computer ID.

## ADR-068: Setup > Computers… shows the computers of the relay, and removes one

- Date: 2026-12-14
- Status: accepted
- Scope: `menubar/computer_menu.go`, `services/webhook_relay/`, `infra/webhook_relay_computers_client.go`.
- Decision: The menu item Setup > Computers… shows when a relay is set up. Its dialog shows each computer with its connection state and its projects. It marks this computer.
- Decision: Each computer has a Remove button. Fidi asks for a confirmation, and then calls the relay with the stored relay URL and secret.
- Decision: The person can also remove this computer. Then the relay refuses it, and the menu shows the refusal of the relay.
- Decision: A request to the relay has a timeout of 15 seconds.
- Why: The person must see which computers share the relay, and must remove a computer that is deleted or lost.
- Why: The dialog removes this computer too, so the person can leave the relay before they delete Fidi.
- Effect: A removed computer cannot join again with its old computer ID.

## ADR-069: Fidi deletes the relay when no computer uses it

- Date: 2026-12-14
- Status: accepted
- Scope: `menubar/computer_menu.go`, `services/webhook_relay/`, `infra/`, `relay/src/webhook_relay.js`.
- Decision: When the relay has no computer, Setup > Computers… shows a Delete button. Fidi then deletes the Worker from Cloudflare and the stored relay, and restarts.
- Decision: The person can also delete the GitHub webhooks and the Linear labels. This choice is optional.
- Decision: Fidi deletes the Linear labels through the relay, before it deletes the Worker. The relay deletes the label group "Computer" and its labels.
- Decision: The relay refuses to delete the labels while it has a computer.
- Decision: Fidi deletes the relay webhook of each project on this computer. It deletes only a webhook whose address is the relay address.
- Decision: A failed delete of the labels or of a webhook does not stop the delete. Fidi lists the items that it did not delete.
- Decision: A failed delete of the Worker stops the delete. Fidi keeps the stored relay, so the person can try again.
- Decision: When Fidi has no Cloudflare API token, it deletes the stored relay and lists the Worker as not deleted.
- Decision: The relay does not create the label group again when it has no computer.
- Why: A person who stops using Fidi must be able to remove all that it made. A person who sets up a new relay can keep the webhooks and labels.
- Why: Only the relay has the Linear tokens. After the Worker is deleted, Fidi cannot delete the labels.
- Why: Fidi does not know the projects of computers that were removed earlier.
- Effect: The webhooks of the projects of removed computers stay in GitHub. The person deletes them by hand.

## ADR-070: Fidi uninstalls itself from the menu or with one command

- Date: 2026-12-14
- Status: accepted
- Scope: `services/uninstall/`, `commands/uninstall/`, `menubar/uninstall_menu.go`, `main.go`, `bridge_data/`, `scripts/`.
- Decision: Setup > Uninstall Fidi… and the command `fidi uninstall` do the same steps. Both use the uninstall service.
- Decision: The uninstall removes this computer from the relay first. When no other computer uses the relay, the person keeps it, deletes it, or deletes it with the GitHub webhooks and the Linear labels.
- Decision: Then Fidi stops, and deletes the app, its menu entries, the logs and the data folder. It also stops the start at login.
- Decision: The uninstall deletes only paths inside the home folder. It does not delete a path that a setting moves out of the data folder.
- Decision: The uninstall keeps the project repositories, the logins of the agent tools, and the GitHub and Linear apps.
- Decision: When the relay does not answer, the uninstall continues. This computer then stays in the relay.
- Decision: When the remove from the relay fails, the uninstall stops and deletes nothing.
- Decision: The menu deletes the files after the bridge stopped, in the same way as a restart.
- Decision: The command stops the running bridge first. The bridge writes its process ID into its lock file, and the command sends it SIGTERM.
- Decision: On Linux, the desktop entry has the action "Uninstall Fidi". It starts Fidi with `FIDI_UNINSTALL=true`. That Fidi stops the running Fidi and opens the uninstall dialog.
- Why: A person must remove Fidi from a computer in one step, without a clone of the repository.
- Why: On macOS, a dialog needs the main thread of the menu app. So the command asks its questions in the terminal.
- Why: The repositories, the agent logins and the apps belong to the person, or other computers use them.
- Effect: `make uninstall-app` runs `fidi uninstall` of the installed app. It now also deletes the data.

## ADR-071: Fidi copies the shared settings to another computer in a file that a password encrypts

- Date: 2026-12-14
- Status: accepted
- Scope: `services/settings_transfer/`, `commands/settings_transfer/`, `menubar/settings_transfer_menu.go`, `infra/password_seal.go`, `infra/dialog_client*.go`, `bridge_data/`.
- Decision: Setup > Export settings… and `fidi settings export <file>` write one file. Setup > Import settings… and `fidi settings import <file>` read it.
- Decision: The file holds the settings that all computers of one setup share: the Linear apps, the GitHub apps, the GitHub app keys, the relay, the Cloudflare token, the allowed GitHub logins and the context handoff limits.
- Decision: The file does not hold the projects, the issues, the paths, or the ID and name of the computer.
- Decision: The import accepts only the shared setting names. It ignores other names in the file.
- Decision: Argon2id makes the key from the password. AES-256-GCM encrypts the file. The header, the salt and the nonce are also authenticated.
- Decision: The export makes a random password, and shows it once. Fidi does not save it. The export file has mode 600.
- Decision: The password has 20 characters of Crockford base32 in groups of 4, so it holds 100 random bits. The import ignores case, dashes and spaces.
- Decision: A wrong password, a changed file, or another file gives one error. The import then writes nothing.
- Decision: The import replaces the relay that this computer has. It removes the imported names from the `.env` file of the data folder.
- Decision: The import clears the ID of this computer. Fidi then makes a new ID at the next start. The name of the computer stays.
- Decision: The menu restarts Fidi after an import. The command stops the running Fidi before an import.
- Why: A second computer needs the same apps and the same relay. A new setup on it would make new apps and a new relay.
- Why: The file holds all the secrets of Fidi, and a person copies it by mail, chat or USB. So a password must protect it.
- Why: A password that a person chooses is often weak. A random password of 100 bits cannot be guessed.
- Why: Argon2id makes each password guess slow and expensive in memory. GCM detects a changed file.
- Why: A value in the `.env` file of the data folder wins over `settings.env`. An old value there would hide the imported value.
- Why: The relay refuses a computer ID that a person removed. A new ID lets a removed computer join again.
- Effect: The dialog client has `ChooseFileToOpen` and `ChooseFileToSave`. On macOS they use NSOpenPanel and NSSavePanel. On Linux they use GtkFileDialog.
- Effect: The import does not remove this computer from a relay that it used before.
