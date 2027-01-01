# Decision record

## ADR-001: The bridge uses fixed layers, each grouped by feature

- Date: 2026-12-12
- Status: accepted
- Scope: the whole repo.
- Decision: The code uses the layers `controllers`, `services`, `repos`, `models`, `middlewares`, `router` and `infra`. Each layer groups its code by feature.
- Why: One known structure makes the code easy to read and extend. Later, a macOS menu bar app will start the same assembly. A thin `main.go` makes that reuse easy.
- Effect: `main.go` builds each layer through its `Central*` collection. A controller calls a service. A service calls a repo or an infrastructure client. A controller never calls a repo.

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
- Decision: Linear sends to `POST /api/v1/webhooks/linear/:agent_kind`. GitHub sends to `POST /api/v1/webhooks/github`.
- Why: Every application route is under `/api/v1`. Linear and GitHub fix the webhook contracts, and no client reads an API document. So Swagger adds no value here.
- Effect: The bridge has no Swagger document. The webhook URL in each Linear agent app and in the GitHub App must contain the `/api/v1/webhooks` prefix.

## ADR-004: Each agent has its own Linear agent app

- Date: 2026-12-12
- Status: accepted
- Scope: `middlewares/webhook_signature_middleware.go`, `models/agent_session/`.
- Decision: Claude and Codex each have one Linear agent app. The `:agent_kind` path value tells which app sent the webhook.
- Why: In Linear, a user assigns, delegates or mentions an agent app. Thus the webhook already names the agent that must do the work.
- Effect: Each app has its own signing secret. An empty secret switches that agent off. Its path then answers 404. At least one Linear secret is necessary, because the bridge has no work without one.

## ADR-005: One GitHub endpoint receives the events of all agents

- Date: 2026-12-12
- Status: accepted
- Scope: `middlewares/webhook_signature_middleware.go`, `controllers/github_webhook/`.
- Decision: The bridge has one GitHub endpoint with one secret. The secret is necessary for startup.
- Why: Issues come from Linear. On GitHub, agents only push branches and open pull requests. The bridge finds the session of a pull request comment from its own records, not from the sender.
- Effect: The bridge must record which session opened each pull request.

## ADR-006: Middleware checks the webhook signature on the raw body

- Date: 2026-12-12
- Status: accepted
- Scope: `middlewares/webhook_signature_middleware.go`.
- Decision: Middleware reads the raw body and checks its HMAC-SHA256 signature. Then it puts the body back for binding.
- Why: Linear and GitHub sign the exact bytes that they send. Binding can change the body, so the check must run before binding. A constant-time compare does not show how much of a signature is correct.
- Effect: The compare uses constant time. A request with a missing or wrong signature gets 401 with the category `INVALID_WEBHOOK_SIGNATURE`.

## ADR-007: The bridge refuses a Linear webhook that is older than one minute

- Date: 2026-12-12
- Status: accepted
- Scope: `middlewares/webhook_signature_middleware.go`.
- Decision: The middleware compares the `webhookTimestamp` of a Linear webhook with the current time. A difference of more than one minute gets 401 with the category `EXPIRED_WEBHOOK`.
- Why: Linear recommends this check against replayed webhooks. GitHub webhooks have no signed timestamp, so they do not get this check. Fidi cannot check the age of a timestamp that does not parse, so it refuses that webhook.
- Effect: The clock of the computer must be correct to within one minute. A timestamp that does not parse also gets `EXPIRED_WEBHOOK`.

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
- Decision: Middleware, controllers and services return a `BusinessError`. `controller_errors.HandleErrorResponse` is the Echo error handler.
- Why: One place for the error answer keeps all failures in one shape. One log line for each request prevents duplicate logs of the same failure.
- Effect: The error handler writes every failed answer as `error` and `error_category`. The request logging middleware logs each failure once. An unknown error gets 500 with the category `INTERNAL_ERROR`. Its text never goes to the caller. A failed handoff of a moving issue has the category `ISSUE_HANDOFF_FAILED`. Agent runs that do not stop in time at shutdown give `AGENT_RUNS_STOP_TIMED_OUT`. A relay delete with a wrong input gives `INVALID_WEBHOOK_RELAY_DELETE_INPUT`.

## ADR-010: Components receive the logger through their constructors

- Date: 2026-12-12
- Status: accepted
- Scope: `logger/`, all constructors that log.
- Decision: `main.go` creates one logger. Each constructor that logs receives it as a parameter.
- Why: The `logger` package builds the logger. A parameter shows each dependency in the constructor and lets tests supply their own logger.
- Effect: The `logger` package has no package-level logger.

## ADR-011: Each component reads its own settings from the environment

- Date: 2026-12-12
- Status: accepted
- Scope: `main.go`, `logger/`, `middlewares/`, `.env.example`.
- Decision: The component that uses a setting reads it from the environment. `main.go` loads `.env` only when `ENVIRONMENT=local` is already set.
- Why: A setting stays next to the code that reads it. The bridge has no global configuration object.
- Effect: `make run` exports `.env` before it starts the bridge. `.env.example` lists every setting. `.env` stays out of git.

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
- Why: Linear and GitHub fix their payload formats. The snake_case rule applies only to the bridge's own JSON.
- Effect: The bridge's own answers still use snake_case.

## ADR-014: Shutdown waits at most 10 seconds for open requests

- Date: 2026-12-12
- Status: accepted
- Scope: `main.go`.
- Decision: On SIGINT or SIGTERM, the server stops new requests. It waits at most 10 seconds for open requests.
- Why: The webhook handlers check a request, store records and post short replies to Linear. The agent runs and the hand-overs run in the background (ADR-028, ADR-153). So a handler ends within seconds, and 10 seconds is a safe upper limit.
- Effect: A slower handler must move its work to the background, or this limit must change.

## ADR-015: The bridge stores its state in SQLite with embedded migrations

- Date: 2026-12-12
- Status: accepted
- Scope: `databases/`, `migrations/`, `models/`, `repos/`.
- Decision: The bridge keeps its state in one SQLite file at `DATABASE_PATH`. It uses GORM with the `mattn/go-sqlite3` driver.
- Why: The bridge runs on one computer for one user, so one local file is enough. The build needs CGO for this reason. The pure Go GORM driver and the golang-migrate driver both register the name "sqlite". Together they panic.
- Effect: golang-migrate applies the SQL files in `migrations/` at startup. The SQL files are embedded in the binary. The build needs a C compiler. A schema change is a new numbered migration file.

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
- Decision: A project holds a Linear project, a GitHub repository as owner/name, and the path of the clone on this computer. Each Linear project and each repository is in at most one project.
- Why: The user works on many projects with one bridge. Linear groups issues by project, and each project has one repository. GitHub repository names ignore case. The project also stores the name of the Linear project, because the menu shows it.
- Effect: The repository match ignores case. The repository column has `COLLATE NOCASE`, so SQLite compares it without case. The bridge ignores a Linear issue that is in no project or in a project that is not set up. Deleting a project also deletes its issues, agent sessions and pull requests.

## ADR-018: The bridge reads Linear with the client credentials of one agent app

- Date: 2026-12-12
- Status: accepted
- Scope: `infra/`.
- Decision: The bridge gets a Linear token with the `client_credentials` grant. The scopes are `read`, `write`, `app:assignable` and `app:mentionable`.
- Why: The agent session webhook does not tell the project of the issue, so the bridge must ask Linear. The bridge runs with no person present, so it cannot use a browser login. Linear needs the webhook answer within 5 seconds, and the lookup runs inside that request.
- Effect: The bridge uses the Claude app when its client ID and secret are set, and the Codex app otherwise. It gets a new token one hour before the old one expires, and after a 401 answer. Each Linear request has a timeout of 3 seconds. Each Linear app must have "Client credentials" turned on. A token request installs the app in the workspace with these scopes. With `app:assignable` and `app:mentionable`, a person can delegate an issue to the app and mention it.

## ADR-019: Each webhook delivery is processed once

- Date: 2026-12-12
- Status: accepted
- Scope: `services/linear_webhook/`, `services/github_webhook/`, `models/webhook_delivery/`.
- Decision: The bridge stores the delivery ID of each processed webhook, with the provider. A registration stores the delivery in the same transaction as its records.
- Why: Linear retries a webhook that fails or is slow. GitHub lets a person send a delivery again.
- Effect: A routing stores the delivery before it routes. A repeated delivery gets 200 with no work. A Linear routing stores the delivery also when it then ignores the webhook. A GitHub comment of a bot, of a login that is not allowed, or with no text stores nothing. An ignored registration stores nothing.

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
- Decision: When a pull request opens, the bridge finds each text like "ENG-123" in the branch name. The first one that is an issue of the project wins.
- Why: GitHub does not know the Linear issue. The branch names that Linear suggests contain the issue identifier, and the agents use them.
- Effect: The pull request records the main session of the issue at that time. The bridge ignores a pull request whose branch names no known issue. A later comment on that pull request is ignored too.

## ADR-022: The controllers choose the service operation by event and action

- Date: 2026-12-12
- Status: accepted
- Scope: `controllers/linear_webhook/`, `controllers/github_webhook/`.
- Decision: A Linear `created` agent session event registers a session. A `prompted` event routes a prompt.
- Why: The providers send many events to one URL. An error answer to an unused event makes the provider retry it.
- Effect: A GitHub `pull_request` `opened` event registers a pull request. A new comment, a review comment or a submitted review on a pull request routes a comment. Other events get 200 with no work. A routed message goes to the main agent session of the issue.

## ADR-023: A command line manages the projects

- Date: 2026-12-12
- Status: accepted
- Scope: `commands/`, `main.go`.
- Decision: `coding-agent-bridge project add|list|remove` manages the projects. The commands are a second transport layer beside the controllers, and they call the same services.
- Why: The user must set up projects before the menu bar UI exists. The webhook server is reachable from the internet, so it has no admin routes.
- Effect: With no arguments, the binary starts the server. A business error prints its message and its cause, and the command exits with code 1.

## ADR-024: Write repositories join a transaction through WithTx

- Date: 2026-12-12
- Status: accepted
- Scope: `repos/`.
- Decision: A unit of work runs a function in a transaction. A write repository that a transaction uses has `WithTx`, which returns its interface bound to that transaction.
- Why: A registration writes several tables, and they must succeed or fail together. Returning the interface lets the services use mocks in tests.
- Effect: The write repositories of agent sessions, issues, pull requests and webhook deliveries have `WithTx`. The write repositories of pending agent runs, projects, received issue handoffs and webhook relays have none. Read repositories have no `WithTx`. A service reads before it opens a transaction. A read that may find no row uses `optional_row.FindOptionalRow`, which returns nil when no row matches.

## ADR-025: The bridge replies in a Linear agent session as the app that owns the session

- Date: 2026-12-12
- Status: accepted
- Scope: `infra/`, `services/linear_webhook/`.
- Decision: The bridge has one Linear client for each agent app. A reply in a session uses the client of the session's agent.
- Why: Linear marks an agent as not responding when it gets no activity within 10 seconds after a session starts. A failed webhook would not help, because the retry finds the stored delivery and does no work.
- Effect: After it stores a new session, the bridge posts a "thought" activity. When it ignores a new session, it posts an "error" activity with the reason. A failed post is logged and does not fail the webhook. Each agent app that receives webhooks also needs its client ID and secret. The reply is posted inside the webhook request, so the Linear lookup and the reply share the 5-second limit.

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
- Scope: `services/agent_run/`, `services/github_webhook/`, `infra/git_client.go`.
- Decision: Before the first run of an issue, the bridge fetches the clone of the project. It creates a worktree at `WORKTREES_PATH/<owner>/<name>/<identifier>`, from `origin/HEAD`.
- Why: An agent must not change the person's own checkout. Two issues of one project must not share files. With `origin/main` as upstream, a plain `git push` would point at the default branch. The identifier in the branch name links the pull request to the issue (ADR-021).
- Effect: The branch has the issue identifier in lowercase as its name, and no upstream branch. Later runs of the issue use the same worktree. Before it creates a worktree, the bridge runs `git remote set-head origin --auto`. Then `origin/HEAD` names the default branch, also in a clone that `git clone` did not make. When the worktree folder is missing, the bridge creates it again. It uses the existing branch when there is one.

## ADR-028: Agents run in the background with no permission checks

- Date: 2026-12-12
- Status: accepted
- Scope: `services/agent_run/`, `infra/agent_cli_client.go`.
- Decision: The bridge runs `claude -p` with `--dangerously-skip-permissions`, or `codex exec` with `--dangerously-bypass-approvals-and-sandbox`. The run starts after the webhook has answered.
- Why: No person watches the run, so a permission question would stop it. A hung agent must not run forever. The agent must not see a secret or a login of Fidi. The `FIDI_*` settings hold no secret, so they stay.
- Effect: Each issue has at most one run at a time. A run stops after `AGENT_RUN_TIMEOUT`, which is 2 hours when it is empty. The bridge stops the whole process group with SIGTERM, and kills it after 10 seconds. The agent does not see the settings of the bridge. An agent can do on the computer what the user can do. The agent does not see the `LINEAR_` settings, but it sees the `FIDI_*` settings. A message for an issue with an active run gets an error reply until step 3c adds a queue.

## ADR-029: The prompt of a run is Linear's issue context plus the bridge rules

- Date: 2026-12-12
- Status: accepted
- Scope: `services/agent_run/`, `services/linear_webhook/`.
- Decision: The prompt is the `promptContext` of the Linear webhook. The bridge rules tell the agent to work only in its worktree, and to ask no questions.
- Why: `promptContext` holds the issue, its comments and the guidance of the workspace for agents. The person reads the result in Linear.
- Effect: The bridge rules also tell the agent to commit, push and open a pull request with `gh`. Claude gets the rules as an added system prompt. Codex gets them before the prompt. The last agent message goes to Linear as a "response". A failed run goes to Linear as an "error". The computer needs the `gh` CLI with a login. The bridge stores the session ID of the CLI, so a later step can resume the session.

## ADR-030: Each agent works on GitHub as its own GitHub App

- Date: 2026-12-12
- Status: accepted
- Scope: `services/agent_run/`, `infra/github_app_client.go`, `infra/agent_github_login_client.go`, `infra/agent_cli_client.go`.
- Decision: Claude and Codex each have a GitHub App. Before a run, the bridge creates an installation token of the agent's app.
- Why: The work of an agent must not show as the work of a person. Pull requests and commits must show which agent made them. An installation token is valid for one hour, but a run can take longer. `gh` and `git` read the folder again at each command, so a renewed token takes effect at once. An environment variable cannot change while the agent runs. After a failed renewal, the bridge must try again soon, but not in a tight loop.
- Effect: The token works only on the repository of the project, with write access to code and pull requests. The bridge writes the token into a `gh` settings folder that belongs to the run. `git` gets the same token through `gh auth git-credential`. The bot user of the app is the author and committer of new commits. The bridge renews the token 15 minutes before it expires, and deletes the folder when the run ends. An agent with no GitHub App cannot run, and its run fails with an error in Linear. The settings are `GITHUB_<AGENT>_APP_ID` and `GITHUB_<AGENT>_APP_PRIVATE_KEY_PATH`. The bridge hides all `GITHUB_`, `GH_`, `GIT_CONFIG`, `GIT_AUTHOR_` and `GIT_COMMITTER_` entries from the agent. It also switches off the system git settings, so the keychain login of the person is not used. After a failed renewal, the bridge tries again after 1 minute. The computer needs the `gh` CLI, but no `gh` login. The bridge still fetches the clone with the git login of the person. It replaces the `gh` login in the Effect of ADR-029.

## ADR-031: A message to the same agent on an issue continues its CLI session

- Date: 2026-12-12
- Status: accepted
- Scope: `services/linear_webhook/`, `services/agent_run/`, `infra/agent_cli_client.go`.
- Decision: When a person writes in a Linear agent session, the bridge continues the CLI session of that agent session. It uses `claude -p --resume <id>` or `codex exec resume <id> -`, in the same worktree.
- Why: A follow-up must keep what the agent already knows about the issue. A person also writes to the agent with a new mention in a comment. Linear makes a new agent session for each mention. Claude cannot continue a Codex session, and Codex cannot continue a Claude session. Two runs in one worktree would change the same files at the same time. A message must not get lost because the agent is busy.
- Effect: When the agent session has no CLI session yet, the bridge starts a new one. A new agent session of an issue continues a CLI session of the same agent on that issue. It uses the CLI session of the newest earlier agent session. A different agent starts a new CLI session. A run that comes while the issue has an active run waits in a queue for the issue. The bridge then posts a "thought" that says so. The runs of the queue start one after the other. The bridge ignores a prompt with the "stop" signal or with no text. The queue is in memory, so a restart of the bridge loses it. The answer goes to the agent session in which the person wrote. A resumed Codex session gets only the prompt, because it holds the bridge rules from its first prompt. Linear does not document the JSON path of the "stop" signal, so the bridge reads `agentActivity.signal`. A stop does not yet stop an active run. It replaces the error reply of ADR-028 for an issue with an active run.

## ADR-032: Pull request comments of allowed people go to the main session

- Date: 2026-12-12
- Status: accepted
- Scope: `services/github_webhook/`, `controllers/github_webhook/`.
- Decision: A comment, a line comment or a review on a pull request goes to one agent session. This is the main agent session of the issue of the pull request.
- Why: An agent runs with full permissions, so a stranger's comment on a public repository must not control it. Bot comments include the comments of the agents and of the Linear integration, and an agent must not answer itself. A review with line comments arrives as several webhooks, and the agent must see the whole review before it starts.
- Effect: The bridge continues the CLI session of that agent session, through the queue of the issue. Only the logins in `GITHUB_ALLOWED_LOGINS` reach an agent. The bridge ignores comments of bots and comments with no text. The bridge waits 10 seconds after the last comment on a pull request. Then it sends all the comments of that time to the agent as one message. The agent answers a question on the pull request with `gh pr comment`, and its final message goes to Linear. An empty `GITHUB_ALLOWED_LOGINS` lets no comment reach an agent. A comment webhook with no sender login gets 400, so the relay does not send it again (ADR-076). The waiting comments are in memory, so a restart loses them. A review with no text, such as an approval, does not start a run.

## ADR-033: An agent can ask the person a question in Linear

- Date: 2026-12-12
- Status: accepted
- Scope: `services/agent_run/`.
- Decision: The bridge rules let an agent ask only about an unclear or unplanned point of the issue or spec. Also, the agent must be unable to choose a reasonable option itself.
- Why: A guess on an unclear or unplanned point can waste a whole run. Linear shows an "elicitation" as a question that waits for an answer. A question on every small point would stop the work too often.
- Effect: The agent then stops, and its final message starts with `QUESTION:`. The bridge removes the marker and posts the message as an "elicitation" activity. In all other cases, the agent chooses a reasonable option and explains it. The person answers in the agent session thread, or with a new mention of the same agent. Both continue the CLI session (ADR-031). It replaces the rule of ADR-029 to ask no questions.

## ADR-034: Linear shows the steps of an agent while it works

- Date: 2026-12-12
- Status: accepted
- Scope: `infra/agent_cli_client.go`, `services/agent_run/`.
- Decision: The bridge reads each step from the JSON output of the CLI. A command, a file edit, a file read, a search or another tool call goes to Linear as an "action".
- Why: Without the steps, the person sees nothing between the start and the end of a run, which can take minutes. A slow Linear request must not stop the agent. Long commands, such as a heredoc, would fill the Linear session.
- Effect: A message of the agent between its actions goes to Linear as a "thought". The final message is not posted as a thought. A command keeps only its first line and at most 200 characters. Codex wraps each command in `<shell> -lc '...'`, and the bridge removes that wrapper. One goroutine for each run posts the steps in order, before the final message. At most 100 steps wait for Linear; the bridge drops later steps and logs that. A run posts one Linear activity for each step. Codex messages count as steps only when Codex marks them with the phase "commentary".

## ADR-035: The bridge stores each agent run until it ends, and continues stored runs after a restart

- Date: 2026-12-12
- Status: accepted
- Scope: `services/agent_run/`, `main.go`, the table `pending_agent_runs`.
- Decision: Each agent run gets a row in `pending_agent_runs` before it starts or waits in the queue. At startup, before the server takes requests, the bridge starts the stored runs in the order in which they came.
- Why: A restart of the bridge must not lose the work that a person asked for. An agent stopped in the middle of a command can leave the worktree in an unknown state. So a resumed agent must check the state first. The row stores the prompt, because a waiting run starts later with the same text.
- Effect: The bridge deletes the row when the run ends with an answer or an error. When the run starts, the bridge sets `started_at`. A run with `started_at` and a CLI session resumes that session with a prompt to check the worktree and continue. A run with no CLI session starts again with its first prompt. The memory queue now only decides the order of runs while the bridge runs. The database is the source of truth over a restart. It replaces the in-memory queue in the Effect of ADR-031.

## ADR-036: A stop in Linear stops the runs of that agent session only

- Date: 2026-12-12
- Status: accepted
- Scope: `services/agent_run/`, `services/linear_webhook/`.
- Decision: When a person stops an agent session in Linear, the bridge stops the active run of that session. It also removes the waiting runs of that session from the queue and from `pending_agent_runs`.
- Why: A person must be able to stop an agent that works in a wrong direction. The bridge must keep running. Runs of other agent sessions on the same issue are other requests, so they continue.
- Effect: The bridge replies "I stopped the work" as the final message. When nothing ran or waited, it says that there was nothing to stop. The worktree and the CLI session stay. A new message in the session continues the same CLI session. A stopped run posts no error to Linear. Linear sends the stop in `agentActivity.signal`, and the text of a message in `agentActivity.content.body`. The bridge reads `agentActivity.body` only when `content.body` is empty. It replaces the stop in the Decision and the Effect of ADR-031.

## ADR-037: A CLI session with a full context hands its work to a fresh CLI session

- Date: 2026-12-12
- Status: accepted
- Scope: `infra/agent_cli_client.go`, `services/agent_run/`.
- Decision: After each run, the bridge reads the context size of the CLI session. When the size is `CONTEXT_HANDOFF_TOKENS` (default 250000) or more, the full CLI session writes a handoff document.
- Why: A large context makes the agent slow and expensive. The agent also loses track of early details. The bridge acts only after a run. A stop in the middle of a run can leave the work half done. The `--json` output of Codex has only the sum of all requests of a run. This sum is much larger than the context.
- Effect: A fresh CLI session then continues with it. Claude reports the size in the `usage` of each message. Codex reports it only in its session log in `$CODEX_HOME/sessions`, so the bridge reads the last `token_count` there. Every agent session that used the full CLI session then uses the fresh one. The Linear agent session and the issue's main session stay the same. Linear shows a thought before the handoff, and a response after it. Linear shows a session as active until its last activity is a response. When the handoff fails, the agent session keeps the full CLI session. The bridge does not delete the log of the full CLI session. The CLI removes old logs itself. A handoff cannot be stopped from Linear, and it posts no steps.

## ADR-038: An agent near its usage limit writes a handoff for the other agent

- Date: 2026-12-12
- Status: accepted
- Scope: `infra/agent_cli_client.go`, `services/agent_run/`, `services/linear_webhook/`, the columns `issues.handoff_document` and `issues.handoff_agent_kind`.
- Decision: When a run ends at 95% usage or more, the agent writes a handoff in the same CLI session. The bridge stores it on the issue and posts it in Linear.
- Why: At the limit, the CLI refuses every request. So the agent can write a handoff only before the limit. The person decides whether to wait or to delegate.
- Effect: The bridge reads the usage of the subscription of each agent. Claude reports it in a `rate_limit_event` line. Codex reports it in the `token_count` lines of its session log, under the limit ID "codex". The bridge uses the fullest window, such as the 5-hour window. When the issue's main session belongs to the other agent at the wake-up, the waiting agent does not continue. A new session of the other agent gets the stored handoff in its first prompt. The bridge then clears the handoff.

## ADR-039: A Cloudflare Worker keeps the webhooks until the bridge collects them

- Date: 2026-12-12
- Status: accepted
- Scope: `relay/`.
- Decision: Linear and GitHub send their webhooks to a Cloudflare Worker on a fixed `workers.dev` address. The Worker stores each webhook in one SQLite Durable Object, and then answers 200.
- Why: Linear cannot change the webhook address of an app by API, so the address must never change. A free tunnel changes its address, has a low monthly limit, or needs a paid domain. A `workers.dev` address is fixed and free. The Worker free plan allows 100,000 requests a day. The Worker keeps webhooks while the computer is asleep or offline. The bridge needs no public address. The Worker does not check the webhook signatures. The bridge checks them, so the Worker needs no Linear or GitHub secrets.
- Effect: The Worker uses the same paths as the bridge. It keeps the exact body bytes, the headers and the time of arrival. The bridge connects out to `/relay/connect` over a WebSocket, with the relay secret as a bearer token. The Worker sends every stored webhook in the order of arrival. The bridge confirms each one with `{"type":"ack","id":N}`, and the Worker then deletes it. Only one bridge connection is open at a time. A new connection closes the old one with code 4000. The relay drops some headers before it sends a webhook to the bridge. The `cf-`, `x-forwarded-` and `x-real-ip` headers belong to Cloudflare. The `host`, `content-length`, `connection` and `accept-encoding` headers describe the first HTTP connection, not the webhook. The local server of the bridge sets its own values for them. The bridge must check the age of a relayed Linear webhook against its time of arrival at the Worker. `relay/wrangler.toml` is only for local development. The bridge deploys the Worker through the Cloudflare API.

## ADR-040: The bridge collects the relayed webhooks over an outgoing WebSocket

- Date: 2026-12-12
- Status: accepted
- Scope: `infra/webhook_relay_client.go`, `main.go`.
- Decision: When `WEBHOOK_RELAY_URL` and `WEBHOOK_RELAY_SECRET` are set, the bridge connects to the relay Worker of ADR-039. It uses the library `github.com/coder/websocket`.
- Why: The bridge opens the connection, so the computer needs no public address. A WebSocket delivers each webhook at once. It uses one Worker request for each connection, not one for each poll.
- Effect: When both settings are empty, the bridge uses only its server. The server and the relay can both deliver webhooks. The bridge already drops a webhook with a delivery ID that it has seen. At shutdown, the bridge stops the relay first. The webhook in progress finishes, and its confirmation is sent. The agents do not see the `WEBHOOK_RELAY_` settings.

## ADR-041: The bridge sets up the relay Worker on Cloudflare by itself

- Date: 2026-12-12
- Status: accepted
- Scope: `services/webhook_relay/`, `commands/webhook_relay/`, `infra/cloudflare_client.go`, `relay/relay_worker_script.go`, the table `webhook_relays`, `main.go`.
- Decision: The command `coding-agent-bridge relay setup` deploys the relay Worker of ADR-039, with no clicks in the Cloudflare dashboard. The bridge stores the relay in the table `webhook_relays`.
- Why: The person must not do the Cloudflare steps by hand. A second setup keeps the stored secret, so a running bridge stays connected.
- Effect: The Worker has the name `coding-agent-bridge-relay`. Its address is `https://coding-agent-bridge-relay.<subdomain>.workers.dev`. The setup makes a random relay secret of 32 bytes. A second setup keeps the stored secret. The table holds the account, the Worker address, the relay secret and the hash of the Worker code. The settings `WEBHOOK_RELAY_URL` and `WEBHOOK_RELAY_SECRET` are removed. Without a stored relay, the bridge uses only its server. The Durable Object class is created once, with the migration tag `v1`. A Worker that has this tag gets no migration on the next upload. It replaces the settings part of ADR-040, which is the settings and the effect on the agents.

## ADR-042: The bridge shows its state in the menu bar

- Date: 2026-12-12
- Status: accepted
- Scope: `menubar/`, `services/agent_run/`, `infra/webhook_relay_client.go`, `main.go`.
- Decision: The menu bar app is the bridge itself, written in Go with the library `fyne.io/systray`. The menu shows the relay state, the runs that work or wait, and the last usage of the agents.
- Why: The menu reads the services directly, so the bridge needs no status server and no second process. The menu of macOS does not scroll well, so a long list of runs is cut.
- Effect: The menu reads the state every 5 seconds, and shows at most 10 runs. The menu bar shows the symbol "⇄", and the number of runs that work or wait for a usage limit. The agent run service keeps the last usage of each agent in memory. A run at the usage limit counts as 100%, with the reset time. The menu item "Quit bridge" starts the same shutdown as a stop signal. Unfinished runs continue at the next start. The usage is not known after a start until a run of the agent ends. The menu can show only text items and a quit item. It has no windows. The build needs cgo on macOS, because `fyne.io/systray` uses the menu bar API of macOS.

## ADR-043: The bridge always loads .env when the file exists

- Date: 2026-12-12
- Status: accepted
- Scope: `main.go`, `.env.example`.
- Decision: At the start, `main.go` loads `.env` from the working directory when the file exists. `ENVIRONMENT` now selects only the log format.
- Why: The bridge runs only on the computer of its user, and its settings are in `.env`. A program that macOS starts at login gets no `ENVIRONMENT` value from a shell.
- Effect: A missing file is not an error. `go run .` works with no other setting. It replaces the part of ADR-011 about when `.env` is loaded.

## ADR-044: The menu bar manages the projects with dialogs

- Date: 2026-12-12
- Status: accepted
- Scope: `menubar/project_menu.go`, `infra/dialog_client*.go`, `services/project/`, `commands/project/`.
- Decision: The menu has a Projects submenu. It lists the projects, and it adds and removes a project like `project add` and `project remove`.
- Why: The command and the menu use the same service, so both accept the same input. A program in the menu bar is not the front program. Without a step to the front, a dialog can open behind other windows.
- Effect: "Add project…" asks for the folder of the repository clone, then for the URL of the Linear project. "Remove…" asks for a confirmation before it deletes the project. The submenu shows at most 20 projects. It reads the projects with the rest of the menu, every 5 seconds. The menu shows only one dialog at a time. A click during a dialog does nothing. It adds submenus and dialogs to the menu of ADR-042.

## ADR-045: The bridge installs as a menu bar app that starts at login

- Date: 2026-12-12
- Status: accepted
- Scope: `scripts/install_app.sh`, `scripts/uninstall_app.sh`, `Makefile`, `main.go`.
- Decision: `make install-app` builds `~/Applications/Coding Agent Bridge.app` and signs it ad hoc. The install writes a LaunchAgent that starts the app at login with `MENU_BAR=true`.
- Why: macOS starts a LaunchAgent with a minimal `PATH`. Without the shell `PATH`, the bridge cannot find `claude`, `codex`, `git` and `npx`. "Quit bridge" ends with exit code 0. The user wants the bridge to stay stopped then.
- Effect: The app has no Dock icon. The LaunchAgent writes the logs to `~/Library/Logs/coding-agent-bridge.log`. It restarts the bridge after a crash, but not after "Quit bridge". It gets the `PATH` of the shell that runs the install. `make uninstall-app` removes the app and the LaunchAgent. The data and the settings stay. The bridge must be installed again after a code change. It adds a second place for the `.env` of ADR-043.

## ADR-046: The paths have defaults in the data folder

- Date: 2026-12-12
- Status: accepted
- Scope: `bridge_data/`, `databases/`, `infra/central_infra.go`, `services/agent_run/`, `main.go`, `.env.example`.
- Decision: The data folder of the bridge is `~/Library/Application Support/coding-agent-bridge`. An empty path setting means a default in the data folder.
- Why: A new user must not write paths. A path in `.env` must be a full path, so it contains the name of the user.
- Effect: The package `bridge_data` gives the path of the data folder. `DATABASE_PATH` means `bridge.db`, and `WORKTREES_PATH` means `worktrees`. An empty key path of a GitHub App means `github-apps/claude.pem` or `github-apps/codex.pem`. Wrangler keeps its login and cache in the data folder, also when `DATABASE_PATH` points to another folder. A path in `.env` still wins over its default.

## ADR-047: The menu creates the GitHub Apps with the manifest flow

- Date: 2026-12-12
- Status: accepted
- Scope: `services/github_app_setup/`, `controllers/github_app_setup/`, `infra/github_app_manifest_client.go`, `infra/bridge_settings_client.go`, `menubar/setup_menu.go`, `bridge_data/`, `main.go`, `scripts/copy_repo_settings.sh`.
- Decision: The Setup submenu has "Set up GitHub app for Claude…" and "…for Codex…". The item opens a local page that sends the manifest of the app to GitHub.
- Why: The manifest flow needs no copied ID and no downloaded key file. The one-time code of GitHub is the credential, so the manifest client needs no login. A GitHub App name must be unique on GitHub, so the name gets a random part. The setup does not replace an app, because an app ID in `.env` wins over the one in `settings.env`. The repository webhooks deliver the GitHub events, so the app needs no webhook (ADR-081). Only one setup waits at a time. An unguessable state ties the answer of GitHub to it. A state works once and for one hour, because the code of GitHub works for one hour. The relay accepts only the webhook paths, so the setup pages are open only on this computer.
- Effect: The person creates the app there. An agent that has an app ID already shows "set up" instead. GitHub sends the browser back to `/setup/github-app/callback` with a one-time code. The bridge gets the app ID and the private key with this code. It writes the key to the default key path, with access for the user only. It writes the app ID to `settings.env` in the data folder. When `GITHUB_WEBHOOK_SECRET` is empty, the setup creates it and saves it in `settings.env`. The app is private. It asks for contents, pull requests and repository webhooks with write access. It has no app webhook. After the app is saved, the browser goes to the GitHub page that installs the app on repositories. `services.NewRandomHex` replaces the copy in the webhook relay service. The GitHub clients share `githubApiClient` for their requests.

## ADR-048: The relay setup uses a Cloudflare API token

- Date: 2026-12-12
- Status: accepted
- Scope: `services/webhook_relay/`, `commands/webhook_relay/`, `menubar/setup_menu.go`, `infra/dialog_client*.go`, `infra/linear_client.go`, `infra/linear_app_credentials_checker.go`, `infra/central_infra.go`, `infra/agent_cli_client.go`, `middlewares/webhook_signature_middleware.go`.
- Decision: The relay setup takes a Cloudflare API token. The bridge does not run wrangler and does not need Node.js.
- Why: The bridge must work on each computer. Many computers have no Node.js, and the person must not install it. A token that the person creates has only the permissions that the relay needs. The bridge must deploy new Worker code without a new login, so it keeps the token. The command reads the token from the environment, so the token does not stay in the shell history. The person enters the Linear webhook URL when they create the Linear app. So the URL must exist before the app.
- Effect: The menu item "Set up webhook relay…" opens the Cloudflare token page. The page has the permissions "Workers Scripts: Edit" and "Account Settings: Read" filled in. The person creates the token and pastes it into a dialog that hides the text. The command `relay setup` reads the token from `CLOUDFLARE_API_TOKEN`. Without the token, it shows the address of the token page. After a successful deploy, the bridge stores the token as `CLOUDFLARE_API_TOKEN` in `settings.env`. At start, the bridge uses this token to deploy new Worker code. Without a token, it logs a warning and uses the old Worker. The agents do not see the settings that start with `CLOUDFLARE_`. The relay setup shows the Linear webhook URL of each agent, also of an agent with no Linear app yet. The wrangler login of ADR-079 is removed. A relay that was set up with wrangler gets new Worker code only after a new relay setup. It removes the wrangler of ADR-046. It shows the URL of ADR-083 also for an agent with no Linear app. It deploys the Worker of ADR-084 with the stored Cloudflare token.

## ADR-049: The app opens like other apps, and the person chooses "Open at Login"

- Date: 2026-12-12
- Status: accepted
- Scope: `main.go`, `bridge_data/bridge_data.go`, `infra/login_item_client*.go`, `menubar/login_item_menu.go`, `menubar/setup_menu.go`, `scripts/install_app.sh`, `scripts/uninstall_app.sh`.
- Decision: The install does not write a LaunchAgent. The person opens the app from Finder, Spotlight or Launchpad.
- Why: The person expects to start and stop the app like other apps.
- Effect: The install removes the LaunchAgent of earlier versions, and opens the app. A second copy of the app finds the lock of ADR-090, and stops without an error. macOS does not start the bridge again after a crash. It replaces the LaunchAgent of ADR-045.

## ADR-050: The menu guides the person through the Linear app setup

- Date: 2026-12-13
- Status: accepted
- Scope: `services/linear_app_setup/`, `infra/linear_client.go`, `infra/linear_app_credentials_checker.go`, `infra/dialog_client*.go`, `menubar/setup_menu.go`.
- Decision: The Setup menu has "Set up Linear app for Claude…" and "Set up Linear app for Codex…". The setup lists the settings of the app, and opens the Linear page that creates an app.
- Why: Linear has no API that creates an app, so the person must create it on the Linear page. The person enters the webhook URL when they create the app. An app with a missing value cannot work.
- Effect: The setup then asks for the values. An agent with a Linear app shows "Linear app for <agent>: set up" instead. The menu shows "set up" only when the client ID, the client secret and the webhook secret all exist. The setup needs the webhook relay. Without a relay, it tells the person to set up the relay first. The setup copies the Linear webhook URL of the agent to the clipboard. A dialog lists the settings of the app. These are the agent name, client credentials on, webhooks on with the URL, and "Agent session events". Dialogs then ask for the client ID, the client secret and the webhook signing secret. The secret dialogs hide the text. The bridge saves the three values in `settings.env`, and restarts. The bridge cannot check the webhook signing secret. A wrong secret shows as refused webhooks in the log.

## ADR-051: The app has the name Fidi

- Date: 2026-12-13
- Status: accepted
- Scope: the whole repo.
- Decision: The app has the name Fidi. The command is `fidi`, and the app is `~/Applications/Fidi.app`.
- Why: A short name is easy to remember and to type. Fidi is short for Fidipid, the Croatian name of Pheidippides. He ran from Marathon to Athens with a message.
- Effect: The Go module is `github.com/davidh16/fidi`. The bundle ID is `com.github.davidh16.fidi`. The data folder is `~/Library/Application Support/fidi`. The log is `~/Library/Logs/fidi.log`. The menu, the dialogs, the messages in Linear and the description of new GitHub Apps say "Fidi". macOS ties "Open at Login" to the bundle ID. After the rename, the person chooses "Open at Login" again. The GitHub repository must have the name `davidh16/fidi`, so that `go install` finds the module. It renames the command of ADR-023 and ADR-041 to `fidi`. It renames the quit item of ADR-042. It replaces the names of the app, the log and the data folder of ADR-045. It also replaces the name of the data folder in ADR-046 and ADR-089. It also replaces the name of the log in ADR-049 and ADR-096.

## ADR-052: The menu changes the allowed GitHub logins

- Date: 2026-12-13
- Status: accepted
- Scope: `services/github_webhook/`, `menubar/setup_menu.go`, `infra/dialog_client*.go`, `.env.example`.
- Decision: The Setup menu has "Allowed GitHub logins…". A dialog shows the current logins of ADR-032, and the person edits them.
- Why: The person must be able to add a teammate without a text editor.
- Effect: An empty list is allowed. The menu asks the person to confirm it first. It lets the menu change the allowed logins of ADR-032.

## ADR-053: A runner with a crested helmet is the icon of Fidi

- Date: 2026-12-13
- Status: accepted
- Scope: `assets/`, `menubar/icons/`, `menubar/bridge_menu.go`, `menubar/bridge_menu_titles.go`, `menubar/menu_bar_icon_darwin.go`, `menubar/menu_bar_icon_linux.go`, `scripts/install_app.sh`.
- Decision: The app icon is a navy runner with a red crested helmet, on a light background.
- Why: The runner is the meaning of the name Fidi. Pheidippides was the runner who carried the message from Marathon to Athens.
- Effect: `install_app.sh` copies `assets/Fidi.icns` into the app, and names it in `Info.plist`. It replaces the symbol "⇄" of ADR-042.

## ADR-054: A GitHub Release holds the app, and a curl script installs it

- Date: 2026-12-13
- Status: accepted
- Scope: `scripts/build_app.sh`, `scripts/install_app.sh`, `scripts/install.sh`, `.github/workflows/release.yml`.
- Decision: A tag that starts with `v`, such as `v0.1.0`, starts the release workflow. The workflow publishes `Fidi.zip` and its SHA-256 checksum as a GitHub Release, and `install.sh` installs it.
- Why: The person must be able to install Fidi on any Mac without Go and without the repo.
- Effect: The workflow runs the tests on macOS before it builds the app. The version in `Info.plist` is the tag without the `v`. A local build has the version `0.0.0-dev`. `install.sh` warns when git, gh, claude or codex is missing. It does not install them. The repo must be public, because `install.sh` downloads the release without a login.

## ADR-055: Each agent has its own context handoff limit, and the menu changes it

- Date: 2026-12-13
- Status: accepted
- Scope: `services/agent_run/`, `menubar/setup_menu.go`, `infra/agent_cli_client.go`, `.env.example`.
- Decision: `CONTEXT_HANDOFF_CLAUDE_TOKENS` and `CONTEXT_HANDOFF_CODEX_TOKENS` replace `CONTEXT_HANDOFF_TOKENS` of ADR-037. The Setup menu has "Context handoff limit for claude…" and "…for codex…".
- Why: Claude and Codex have different context sizes, so one limit cannot fit both. The person must be able to change the limit without a text editor.
- Effect: An empty setting means 250000. A dialog shows the current limit, and the person changes it. The agents do not see the settings that start with `CONTEXT_HANDOFF_`. It replaces the one setting `CONTEXT_HANDOFF_TOKENS` of ADR-037 with one setting for each agent.

## ADR-056: Fidi shows its dialogs in its own native window

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/dialog_client*.go`, `menubar/`.
- Decision: Fidi shows each dialog in its own AppKit window. This replaces the `osascript` dialogs of ADR-088.
- Why: `osascript` must bring itself to the front before each dialog, and this step takes about 2 seconds. Fidi is an app already, so it comes to the front at once. A dialog through System Events also opens fast. But macOS then asks the person for permission to control System Events. `display dialog` and `NSAlert` show only one block of text. Checkmarks, cards and short rows show the setup state at a glance.
- Effect: The folder dialog uses `NSOpenPanel`. Each dialog shows the app icon and "Fidi", then a bold title. A success, warning or error dialog shows a green, orange or red symbol before the title. A dialog is a list of blocks: text, small notes, numbered steps, and sections. A section is a rounded card with a small heading and one row for each item. A status row shows a green checkmark or an empty circle. In the setup details, a part that is not set up has a "Set Up…" button. The button closes the details and starts that setup. Each dialog has a main button with a clear name, such as "Save" or "Open Linear". Return presses it, and Esc presses "Cancel". The main button of a dialog that deletes something is red. The dialogs run on the main thread. A menu click calls them from its own goroutine, and waits until the dialog closes. Only one dialog shows at a time, because all dialogs share the main thread. A dialog that is open stays open when the context of its caller ends. A dialog opens in a fraction of a second. It adds submenus and dialogs to the menu of ADR-042.

## ADR-057: Fidi runs on Linux with its tray menu

- Date: 2026-12-13
- Status: accepted
- Scope: `bridge_data/`, `infra/`, `menubar/`, `main.go`, `scripts/install_linux_app.sh`, `scripts/copy_repo_settings.sh`.
- Decision: Fidi builds for macOS and Linux. Code for one system is in a file that ends with `_darwin.go` or `_linux.go`.
- Why: Some people run the agents on a Linux desktop, and they want the same menu as on macOS. A Linux panel can be light or dark, and Linux has no template images. A color icon shows on both.
- Effect: The dialog client sends the same JSON description of a dialog to the window code of each system. The menu code and the dialog descriptions are the same on both systems. The Linux tray shows the app icon in color. Until the Linux dialogs are ready, each Linux dialog shows a desktop notification and acts as canceled. Until then, the setup on Linux uses the `fidi` commands in a terminal. On GNOME, the tray icon shows only with the AppIndicator extension.

## ADR-058: The Linux dialogs use GTK 4 and libadwaita

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/dialog_client_linux.go`, `menubar/menu_bar_icon_linux.go`, `infra/login_item_client_linux.go`, `scripts/install_linux_app.sh`.
- Decision: On Linux, the dialogs are GTK 4 windows with libadwaita widgets. They show the same blocks as the macOS dialogs.
- Why: GTK 4 and libadwaita are the toolkit of GNOME, the desktop of Ubuntu. The dialogs then look like the other apps of the desktop. libadwaita adds a wider padding, so the Linux dialogs are 440 wide, and the macOS dialogs 420. Linux has no app bundle, so the dialogs embed the app icon for their header.
- Effect: The C code reads the JSON description of the dialog with json-glib, and writes the result with json-glib. The Linux build needs cgo, and the headers of GTK 4, libadwaita and json-glib. The install script checks for them. Without a graphical desktop, a dialog returns an error. It replaces the decision of ADR-057 on the Linux dialogs.

## ADR-059: The releases contain Linux packages, and one install command works on both systems

- Date: 2026-12-13
- Status: accepted
- Scope: `.github/workflows/release.yml`, `scripts/install.sh`, `scripts/build_linux_package.sh`, `scripts/install_linux_files.sh`, `scripts/install_linux_app.sh`.
- Decision: Each release contains `fidi-linux-amd64.tar.gz` and `fidi-linux-arm64.tar.gz`, each with a `.sha256` file. `install.sh` installs the Mac app on macOS and the Linux package on Linux.
- Why: Without a package, a Linux user had to install Go, gcc and the GTK headers before the first start.
- Effect: A package holds the program, the icons and `install_linux_files.sh`. On Linux, `install.sh` first checks for the GTK 4, libadwaita and json-glib libraries. The install from a clone and the install from a release both use `install_linux_files.sh`. ADR-057 and ADR-058 stay valid. Only the place of the install steps changes.

## ADR-060: Fidi stores the webhook state of each project

- Date: 2026-12-13
- Status: accepted
- Scope: `services/webhook_relay/`, `repos/project/`, the table `projects`, `menubar/project_menu.go`, `menubar/menu_dialogs.go`, `commands/project/project_command.go`.
- Decision: The column `projects.github_webhook_set` stores whether the repository webhook sends to the relay. When a relay is set up, the Projects menu shows ⚠ before each project with no webhook.
- Why: The person must be able to finish the setup later, without removing the project. The stored state shows which projects need it, with no GitHub request each time the menu opens.
- Effect: Each attempt to set the webhook updates the column: `project add`, `project connect`, the project dialog and `relay setup`. A project that existed before this change starts with no stored webhook. It shows ⚠ until Finish Setup, `project connect` or `relay setup` sets its webhook. This entry replaces the rule of ADR-081 that `project add` tells the person to run `relay setup` again. It replaces the advice of ADR-081 after a failed webhook in `project add`.

## ADR-061: The relay keeps a registry of the computers that run Fidi

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`, `infra/webhook_relay_client.go`, `main.go`, `menubar/bridge_menu*.go`.
- Decision: The relay stores each computer in the table `computers`. A new connection of a computer closes only the old connection of the same computer.
- Why: The person wants to run Fidi on more than one computer, with the same Linear and GitHub apps. The relay must know which computers exist and which projects each has. Issue #2 describes the full design.
- Effect: Fidi sends the ID and the name in the headers `X-Fidi-Computer-Id` and `X-Fidi-Computer-Name` when it connects to the relay. A Fidi version without a computer ID cannot connect to this relay. ADR-063 says which computers get each webhook. It replaces the rule of one connection of ADR-039.

## ADR-062: The relay writes the Computer labels to Linear with the client of an agent app

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: The relay keeps a workspace label group "Computer" of the type `singleSelect`. The group has one label for each computer, with the name of the computer.
- Why: In the next steps, the relay writes to Linear itself. It asks which computer owns an issue, also when no computer is on. Linear requires an activity within 10 seconds after a new agent session. A `singleSelect` group allows one label of the group on an issue. So an issue has at most one owner computer.
- Effect: The relay writes the labels with the client of the Claude app. When the Claude app is not set, it uses the Codex app.

## ADR-063: The relay sends each webhook only to the computers that need it

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: When a webhook arrives, the relay writes its recipient computers into the table `webhook_recipients`. It sends the webhook only to these computers.
- Why: Each computer must get the webhooks of its own work, also when it was offline. One ack must not delete a webhook that another computer still needs.
- Effect: A Linear webhook goes to each registered computer when the relay has no webhook secret for its agent. ADR-064 routes the signed Linear webhooks. An ack removes only the computer that sent it. The relay deletes the webhook when no recipient is left. Each ack and each move runs one delete of all webhooks with no recipient left. This delete reads the whole table. A computer that connects gets only the stored webhooks that it did not confirm yet. A webhook that arrives before the first computer registered is lost.

## ADR-064: The relay decides the owner computer of each issue, and sends its agent sessions only to the owner

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: The owner rules are in this order. First, the computer whose label the issue has.
- Why: Several computers can have the same project. Exactly one computer must work on an issue. A label is visible in Linear, and the person can change it.
- Effect: Second, the only computer that has the project of the issue. Third, the answer of the person to a question in the agent session. When an agent session is created, the relay stores the webhook, and answers 200. A Durable Object alarm then decides the owner computer of the issue. When no computer has the project, every computer is a candidate. The relay stores the owner of each issue in the table `issue_owners`. All later webhooks of the session go only to the owner. When the owner is offline, the relay posts a thought: "Waiting for <computer> to connect. The work starts then." A session that started before this change has no row in `agent_sessions`. Its webhooks go to every computer. The relay keeps a row for each owned session. A row of a session that waits for its owner is deleted after 7 days.

## ADR-065: A new Computer label moves the issue to another computer, with a handoff

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: When the Computer label of an issue names another computer than the owner, the move starts. The relay asks the old computer for a handoff, and gives it to the new computer.
- Why: The person moves an issue with the label, because the label is visible in Linear. The new computer must continue from the work of the old computer. The handoff and the pushed branch hold that work.
- Effect: At the start of a move, the relay stores a request for the old computer on the path `/api/v1/relay/issue-handover-request`. The sessions of the issue get the state `moving`. Their webhooks wait, also a stop. The old computer stops the work. It answers with a `handover` message that holds a handoff document. Only an answer from the old computer counts. When the label changes again during a move, only the new computer of the move changes. The bridge handles the two relay paths. ADR-066 tells how.

## ADR-066: The bridge stops a moving issue, and its agent writes a handoff

- Date: 2026-12-13
- Status: accepted
- Scope: `services/issue_move/`, `services/agent_run/`, `services/linear_webhook/`, `services/github_webhook/`.
- Decision: The hand-over stops the active run of the issue, and removes its waiting runs. Then the agent of the main session continues its CLI session.
- Why: The agent pushes with the credentials of its GitHub app. The bridge itself has no credentials for the repository, so the agent must push. The relay waits 10 minutes for the handoff. 8 minutes leave time to send it.
- Effect: Within 8 minutes, it pushes the work and writes a handoff document. The stopped session gets a reply. The reply is "I stopped the work, because this issue moves to another computer." The agent commits all changes as work in progress, and pushes the branch. On the new computer, a new worktree starts from `origin/<branch>` when that branch exists, and else from the default branch. In Linear, the person sees the stop reply of the old computer. The person also sees the thoughts of the relay.

## ADR-067: The relay lists the computers, and removes a computer on request

- Date: 2026-12-14
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: `GET /relay/computers` returns each computer with its name, its projects and its connection state. It also tells when the relay last heard from it.
- Why: A person removes a computer before they delete Fidi from it, or when the computer is lost. The bridge needs an answer for each request, so the paths use HTTP and not the WebSocket. Only a person who has the relay secret runs Fidi with this relay. So the relay secret is enough to remove a computer.
- Effect: `DELETE /relay/computers/<id>` removes a computer. Both paths need the relay secret. The relay closes the connection of a removed computer with code 4001, and refuses its ID from then on. The bridge then connects again, gets 403, and stops the reconnect. The alarm deletes the Linear label of a removed computer. The Computers dialog of the bridge uses these paths. A removed computer joins again only with a new computer ID.

## ADR-068: Setup > Computers… shows the computers of the relay, and removes one

- Date: 2026-12-14
- Status: accepted
- Scope: `menubar/computer_menu.go`, `services/webhook_relay/`, `infra/webhook_relay_computers_client.go`.
- Decision: The menu item Setup > Computers… shows when a relay is set up. Its dialog shows each computer with its connection state and its projects, and a Remove button for each computer.
- Why: The person must see which computers share the relay. The person must remove a computer that is deleted or lost.
- Effect: The dialog marks this computer. Fidi asks for a confirmation before a remove. It then calls the relay with the stored relay URL and secret. A request to the relay has a timeout of 15 seconds. A removed computer cannot join again with its old computer ID.

## ADR-069: Fidi deletes the relay when no computer uses it

- Date: 2026-12-14
- Status: accepted
- Scope: `menubar/computer_menu.go`, `services/webhook_relay/`, `infra/cloudflare_client.go`, `relay/src/webhook_relay.js`.
- Decision: When the relay has no computer, Setup > Computers… shows a Delete button. Fidi then deletes the Worker from Cloudflare and the stored relay, and restarts.
- Why: A person who stops using Fidi must be able to remove all that it made. A deleted relay has no use for its data.
- Effect: The delete of the Worker uses `?force=true`, so Cloudflare also deletes the stored webhooks of the Worker.

## ADR-070: Fidi uninstalls itself from the menu or with one command

- Date: 2026-12-14
- Status: accepted
- Scope: `services/uninstall/`, `commands/uninstall/`, `commands/bridge_process/`, `menubar/uninstall_menu.go`, `infra/bridge_settings_client.go`, `main.go`, `bridge_data/`, `scripts/`.
- Decision: Setup > Uninstall Fidi… and the command `fidi uninstall` do the same steps through the uninstall service. Fidi stops, and deletes the app, its menu entries, the logs and the data folder.
- Why: A person must remove Fidi from a computer in one step, without a clone of the repository. The repositories, the agent logins and the apps belong to the person, or other computers use them. On macOS, a dialog needs the main thread of the menu app. So the command asks its questions in the terminal.
- Effect: The uninstall service reads the computer identity itself. The uninstall also stops the start at login. It keeps the project repositories, the logins of the agent tools, and the GitHub and Linear apps. The uninstall deletes only paths inside the home folder. It does not delete a path that a setting moves out of the data folder. The menu deletes the files after the bridge stopped, in the same way as a restart. The command stops the running bridge first. The bridge writes its process ID into its lock file, and the command sends it SIGTERM. On Linux, the desktop entry has the action "Uninstall Fidi". It starts Fidi with `FIDI_UNINSTALL=true`. That Fidi stops the running Fidi and opens the uninstall dialog. `make uninstall-app` runs `fidi uninstall` of the installed app. It now also deletes the data.

## ADR-071: Fidi copies the shared settings to another computer in a file that a password encrypts

- Date: 2026-12-14
- Status: accepted
- Scope: `services/settings_transfer/`, `commands/settings_transfer/`, `menubar/settings_transfer_menu.go`, `infra/password_seal_client.go`, `infra/dialog_client*.go`, `infra/bridge_settings_client.go`, `bridge_data/`.
- Decision: Setup > Export settings… and `fidi settings export <file>` write one file. Setup > Import settings… and `fidi settings import <file>` read it.
- Why: A second computer needs the same apps and the same relay. A new setup on it would make new apps and a new relay. A newer file format must fail with a clear error.
- Effect: The file holds the settings that all computers of one setup share. These are the Linear apps, the GitHub apps and their keys, and the relay. They are also the Cloudflare token, the allowed GitHub logins and the context handoff limits. The file does not hold the projects, the issues, the paths, or the ID and name of the computer. The import accepts only the shared setting names. It ignores other names in the file. The file has a format version. The import refuses a file with another version. The menu restarts Fidi after an import. The command stops the running Fidi before an import. The dialog client has `ChooseFileToOpen` and `ChooseFileToSave`. On macOS they use NSOpenPanel and NSSavePanel. On Linux they use GtkFileDialog. The import does not remove this computer from a relay that it used before.

## ADR-072: The code has fixed layers, and imports point down

- Date: 2026-12-14
- Status: accepted
- Scope: the whole repo.
- Decision: The code has these layers, from top to bottom: the transports, the services, the repos and infra, and the models. An import points only to a lower layer.
- Why: ADR-001 gives the reason for the layers: one known structure is easy to read and extend. ADR-001 names only the server layers, so this entry names all of them.
- Effect: Each layer has these packages:
  - Transports: `router`, `middlewares` and `controllers` for HTTP, `commands/` for the command line, and `menubar/` for the menu. They call the services. The transport packages share `commands/bridge_process`.
  - Services: one package in `services/` for each purpose. A service returns business errors (ADR-009).
  - Repos: `repos/` reads and writes the database. `repos/optional_row` holds `FindOptionalRow` for a read that may find no row. `databases/` opens SQLite and applies `migrations/`.
  - Infra: `infra/` holds the clients of the outside systems. `NewCentralInfra` builds them. The files of the bridge and the environment are outside systems too (ADR-169).
  - Models: `models/` holds the state and its rules, with no I/O.
  - `bridge_data/` gives the paths of the data folder, the settings files and the desktop app. It tells if the bridge runs as the desktop app. It also holds the `ComputerIdentity` type and the rules of the computer name. It imports only `models/agent_session` of the project. It holds `GithubAppSettingsByAgentKind`, `EnvFileName` and `LocalServerBaseUrl`. It starts no process (ADR-173). The services and the menu do not import `bridge_data`.
  - `validator/` and `logger/` import no package of the project.
  - `relay/` holds the code of the Worker. Its Go file gives the Worker script to the webhook relay service.
  - `main.go` builds all layers.
  - The tests share the business-error checks in `tests/infrastructure/business_error_assertions.go`.
  - These exceptions exist in the code:
  - It records the full layering that ADR-001 starts.
    - The menu uses the dialog client and the login item client of `infra` directly.
    - `infra/dialog_client.go` shows the native dialogs of the menu. A dialog is not an outside system, but the client stays in `infra`. Like the other clients, it holds the platform code behind an interface.

## ADR-073: At shutdown, the bridge stops the agents and waits at most 30 seconds

- Date: 2026-12-12
- Status: accepted
- Scope: `services/agent_run/`, `services/github_webhook/`, `main.go`.
- Decision: At shutdown, the bridge stops the agents and posts "Fidi stopped" to each interrupted session. It then waits at most 30 seconds for the runs before it closes the database.
- Why: The CLI gets 10 seconds to stop. Linear then gets 10 seconds for the last reply of each run. The pull request comments wait only 10 seconds, so the bridge hands them over at once. It does not store them separately. The server and the relay stop first, so no new comment can arrive after the hand-over.
- Effect: The bridge sends the waiting pull request comments into the stored queue at once. A run that arrives after the stop is only stored. A stopped run posts no error to Linear. It replaces the loss of waiting comments at a restart in the Effect of ADR-032. It holds the shutdown steps of ADR-035.

## ADR-074: An agent at its usage limit wakes itself up after the reset

- Date: 2026-12-12
- Status: accepted
- Scope: `infra/agent_cli_client.go`, `services/agent_run/`, the column `pending_agent_runs.not_before`.
- Decision: When a run stops at the usage limit, the bridge keeps the stored run. It sets `not_before` to the reset time plus one minute, and the agent then continues its CLI session.
- Why: The person decides whether to wait or to delegate. The extra minute covers a reset time that is slightly early. Codex shows the text "hit your usage limit" at its limit, and Fidi has no other signal. The Codex log can miss the last usage, so this error text also counts.
- Effect: The bridge posts the wake-up time in Linear. When the CLI reports no reset time, the bridge waits 30 minutes. A run at the limit posts no error. The person can stop a waiting run from Linear. While a run waits, new messages for the issue wait behind it. Claude's exact output at the limit is not verified with a real limit. The bridge treats a failed Claude run with a "rejected" usage window as a limit. It holds the wake-up at the limit of ADR-038.

## ADR-075: The Worker limits the size and the age of the stored webhooks

- Date: 2026-12-12
- Status: accepted
- Scope: `relay/`.
- Decision: The Worker refuses a body larger than 1,900,000 bytes with 413. It deletes webhooks older than 7 days.
- Why: A Durable Object SQLite row holds at most 2 MB. The body limit keeps room for the headers. The 7-day limit stops unsigned junk requests from filling the storage.
- Effect: A webhook that waits for more than 7 days is lost. It was a part of the first version of ADR-039.

## ADR-076: The bridge passes each relayed webhook through its router, and confirms it unless the router fails

- Date: 2026-12-12
- Status: accepted
- Scope: `infra/webhook_relay_client.go`.
- Decision: The bridge passes each relayed webhook to its router as a normal request, so all checks stay the same. It confirms the webhook unless the router answers with a server error (5xx).
- Why: A refused webhook (4xx) fails again on each try, so the relay deletes it. A server error can pass on a later try. The relay answered Linear or GitHub already, so the bridge keeps only the status code of the answer.
- Effect: The relay keeps an unconfirmed webhook, and sends it again at the next connection. It was a part of the first version of ADR-040.

## ADR-077: The relay connection sends pings, and connects again after a failure

- Date: 2026-12-12
- Status: accepted
- Scope: `infra/webhook_relay_client.go`.
- Decision: The bridge sends "ping" every 30 seconds. When no "pong" arrives for 60 seconds, it connects again.
- Why: Cloudflare and home routers close idle connections. The pings keep the connection open and find a dead one.
- Effect: After a failure, the bridge waits 1 second, and doubles the wait up to 1 minute. It was a part of the first version of ADR-040.

## ADR-078: The age check of a relayed Linear webhook uses the time of arrival at the relay

- Date: 2026-12-12
- Status: accepted
- Scope: `infra/webhook_relay_client.go`, `middlewares/webhook_signature_middleware.go`.
- Decision: For a relayed Linear webhook, the age check of ADR-007 uses the time at which the relay received it. The bridge puts that time in the request context, not in a header.
- Why: A relayed webhook can wait in the relay while the computer sleeps. A request from the internet cannot set the request context. A header could be set by anyone who reaches the server.
- Effect: The age of a relayed webhook counts only until it reached the relay. It was a part of the first version of ADR-040.

## ADR-079: The bridge logs in to Cloudflare with wrangler and the device flow

- Date: 2026-12-12
- Status: replaced by ADR-048
- Scope: `services/webhook_relay/`.
- Decision: The bridge logs in to Cloudflare through the Cloudflare CLI (wrangler 4), which it runs with npx. The login uses the device flow of wrangler (`--device`), with its own login in the bridge data folder.
- Why: wrangler gives an OAuth login, so the person only clicks "Allow". The normal login sends the browser back to a server on the computer. That fails when the person uses a phone or a remote session. The device flow does not need that. The login of the person can lack `workers_scripts:write`. Cloudflare then refuses the subdomain request. A separate login has the correct scopes, and does not change the login of the person.
- Effect: The login asks only for these scopes: `account:read`, `user:read`, `workers:write`, `workers_scripts:write`. The bridge shows a link and a code. The person opens the link on any device and allows the access. The npm cache is in the data folder too. wrangler sends no metrics. wrangler does not see the secrets of the bridge, as the agents do not. The setup needs Node.js for npx. Without npx, the setup fails with a message to install Node.js. It was a part of the first version of ADR-041.

## ADR-080: The relay setup keeps one Cloudflare account, and makes a workers.dev subdomain when it is missing

- Date: 2026-12-12
- Status: accepted
- Scope: `services/webhook_relay/`, `infra/cloudflare_client.go`.
- Decision: The first setup uses the first Cloudflare account of the token. A later setup keeps the stored account, and refuses a token without access to it.
- Why: The subdomain name must be free in all of Cloudflare, so it has a random part.
- Effect: When the account has no `workers.dev` subdomain, the setup makes one. Its name is `agent-bridge-` and 8 random hex characters. It was a part of the first version of ADR-041.

## ADR-081: GitHub sends its webhooks through a repository webhook in each project repository

- Date: 2026-12-12
- Status: accepted
- Scope: `services/webhook_relay/`, `commands/project/`, `infra/github_app_client.go`.
- Decision: GitHub sends the webhooks through a repository webhook in each project repository, not through the webhook of a GitHub App. The relay setup and `project add` set this webhook to the relay.
- Why: Both agents act on the same repository. With two GitHub App webhooks, GitHub would send each event two times, with different delivery IDs. The bridge would then handle the event two times. One repository webhook sends each event one time.
- Effect: The setup finds the webhook with the path `/api/v1/webhooks/github`, and changes its URL and secret. Its events stay the same. A repository with no such webhook gets a new one. It has the events `pull_request`, `issue_comment`, `pull_request_review` and `pull_request_review_comment`. `project add` sets the webhook only when a relay is set up. A failed webhook does not stop `project add`. The command tells the person to run `relay setup` again. It was a part of the first version of ADR-041.

## ADR-082: The bridge changes a repository webhook with the token of a GitHub App

- Date: 2026-12-12
- Status: accepted
- Scope: `services/webhook_relay/`, `infra/github_app_client.go`.
- Decision: The bridge changes a repository webhook with an installation token of a GitHub App. The token has only the permission `repository_hooks: write`.
- Why: The GitHub App is a login that the bridge has already. The `gh` login of the person would need one more login step for a new person. Only one app needs the webhook permission, so the bridge tries the apps in a fixed order. A failed repository keeps its old webhook, and the other repositories still work.
- Effect: The bridge tries the GitHub Apps in the alphabetical order of their agent: Claude, then Codex. One of the apps must have the repository permission "Webhooks: Read and write". A failed repository does not stop the setup. The command shows the cause, and tells the person to add the permission. It was a part of the first version of ADR-041.

## ADR-083: The relay setup shows the Linear webhook URLs

- Date: 2026-12-12
- Status: accepted
- Scope: `services/webhook_relay/`, `commands/webhook_relay/`.
- Decision: The command shows the Linear webhook URL for each agent that has a Linear webhook secret. The person sets these URLs in Linear one time.
- Why: The Linear API cannot change the webhook URL of an app that was made in the Linear UI. The Worker address does not change, so the person sets it one time.
- Effect: The person copies each URL into the settings of the Linear app. It was a part of the first version of ADR-041.

## ADR-084: At start, the bridge deploys new Worker code when the code changed

- Date: 2026-12-12
- Status: accepted
- Scope: `services/webhook_relay/`, `relay/relay_worker_script.go`, `main.go`.
- Decision: At start, the bridge compares the stored hash with the hash of the Worker code in the binary. When they differ, it deploys the new code.
- Why: The Worker code is part of the binary. A new bridge version must not run with an old Worker. The person must not run the setup again for it. The old Worker still keeps and relays the webhooks, so a failed update only delays the new code.
- Effect: When this deploy fails, the bridge logs a warning and uses the old Worker. It was a part of the first version of ADR-041.

## ADR-085: The menu runs on the main thread, and the bridge also runs without a menu

- Date: 2026-12-12
- Status: accepted
- Scope: `main.go`, `menubar/`.
- Decision: When `MENU_BAR` is `true`, the bridge gives the main thread to the menu. It runs the server and the relay beside it.
- Why: macOS runs the menu bar only on the main thread of a program. The bridge must run without a menu too, for example in a terminal or in the tests.
- Effect: When `MENU_BAR` is empty, the bridge runs without the menu. `systray.Run` takes the main thread. It was a part of the first version of ADR-042.

## ADR-086: A setting from the shell wins over the same setting in .env

- Date: 2026-12-12
- Status: accepted
- Scope: `main.go`.
- Decision: A setting that the shell sets wins over the same setting in `.env`.
- Why: A user can then change one setting for one start, for example `MENU_BAR=true`.
- Effect: `.env` sets only the settings that the shell leaves empty. It holds the order of the shell and the `.env` of ADR-043.

## ADR-087: The project service reads the repository from the clone, and the slug ID from the Linear URL

- Date: 2026-12-12
- Status: accepted
- Scope: `services/project/`, `commands/project/`.
- Decision: The project service reads the GitHub repository from the `origin` remote of the folder when the input gives no repository. It reads the slug ID from a Linear project URL.
- Why: A clone of a GitHub repository already knows its repository, so the user does not type it. The command and the menu use the same service, so both accept the same input.
- Effect: The service accepts the SSH and HTTPS forms of a GitHub remote. Before, only the command read the slug ID. `--github-repository` of `project add` is optional now. It was a part of the first version of ADR-044.

## ADR-088: The menu dialogs run through osascript

- Date: 2026-12-12
- Status: replaced by ADR-056
- Scope: `infra/dialog_client*.go`.
- Decision: The dialogs run through `osascript`. The text of the user goes to the script as arguments, never as script code.
- Why: `osascript` is part of macOS, so the bridge needs no window library.
- Effect: The script brings `osascript` to the front first. It was a part of the first version of ADR-044.

## ADR-089: The app loads .env from its data folder

- Date: 2026-12-12
- Status: accepted
- Scope: `main.go`, `scripts/install_app.sh`, `scripts/copy_repo_settings.sh`.
- Decision: When the working folder has no `.env`, the bridge loads `.env` from its data folder. The install copies `.env` there once, and keeps a file that is there already.
- Why: An app that macOS starts has no repository folder as its working folder.
- Effect: `scripts/copy_repo_settings.sh` copies the file, for the install on macOS and on Linux. The app uses its own copy of the settings. A change to `.env` in the repository does not reach the app. It was a part of the first version of ADR-045.

## ADR-090: Only one bridge runs on one database

- Date: 2026-12-12
- Status: accepted
- Scope: `main.go`.
- Decision: The server mode takes a lock on the file `<DATABASE_PATH>.lock`. A second bridge stops at the start.
- Why: Two bridges on one database start the same agent runs twice.
- Effect: The lock is released when the process ends, also after a crash. It was a part of the first version of ADR-045.

## ADR-091: The server listens only on this computer by default

- Date: 2026-12-12
- Status: accepted
- Scope: `main.go`, `.env.example`.
- Decision: An empty `SERVER_BIND_ADDRESS` means `127.0.0.1`. An empty `SERVER_BIND_PORT` means `8080`.
- Why: The relay brings the webhooks to the bridge on this computer, so the server needs no other interface.
- Effect: Before, an empty `SERVER_BIND_ADDRESS` meant all interfaces. It holds the server address of ADR-046.

## ADR-092: The bridge writes its own settings to settings.env

- Date: 2026-12-12
- Status: accepted
- Scope: `bridge_data/bridge_data.go`, `infra/bridge_settings_client.go`, `main.go`.
- Decision: The bridge writes the settings that it makes to `settings.env` in the data folder. It loads `settings.env` after `.env`, and only the bridge writes it.
- Why: The files hold secrets, so only the user can read them. A crash must not leave half a file.
- Effect: `settings.env` has the mode 600, and the data folder has the mode 700. The new file replaces the old one in one step. A value in `.env` wins over the same value in `settings.env`. It was a part of the first version of ADR-047.

## ADR-093: The bridge stops after a setup, and the LaunchAgent starts it again

- Date: 2026-12-12
- Status: replaced by ADR-099
- Scope: `main.go`.
- Decision: After a setup, the bridge stops. Under the LaunchAgent, it ends with exit code 75, and the LaunchAgent starts it again.
- Why: The bridge reads its settings only at the start, so a new app needs a restart. A restart needs a new process. When the bridge replaces its program in the same process, macOS does not show the menu icon again.
- Effect: The LaunchAgent sets `BRIDGE_LAUNCH_AGENT=true`, so the bridge knows who starts it again. In a terminal, the person starts it again. It was a part of the first version of ADR-047.

## ADR-094: The menu shows the setup details

- Date: 2026-12-12
- Status: accepted
- Scope: `menubar/setup_menu.go`.
- Decision: The menu item "Show setup details…" shows the stored relay addresses, and which GitHub and Linear apps are set up. It changes nothing.
- Why: The relay addresses do not change. The person must find them again without a new setup.
- Effect: The dialog shows each address in a copy row of ADR-115. It was a part of the first version of ADR-048.

## ADR-095: The bridge starts with no app and no webhook secret

- Date: 2026-12-12
- Status: accepted
- Scope: `infra/linear_client.go`, `infra/central_infra.go`, `middlewares/webhook_signature_middleware.go`.
- Decision: The bridge starts when no Linear app is set. It also starts when no webhook secret is set.
- Why: A new person sets up the apps and the relay from the menu. The menu exists only when the bridge runs, so the bridge must start before the setup is done. With no secret, the agent has no Linear app yet, or no GitHub App is set up yet.
- Effect: Each Linear read then fails with "no Linear app is set up". A Linear webhook of an agent with no secret gets "not found". A GitHub webhook gets "unauthorized" when `GITHUB_WEBHOOK_SECRET` is empty. It makes the secrets of ADR-004 and ADR-005 optional. It was a part of the first version of ADR-048.

## ADR-096: The app always shows the menu, and writes its logs to a file

- Date: 2026-12-12
- Status: accepted
- Scope: `main.go`, `bridge_data/`.
- Decision: When the bridge runs from an app, it always shows the menu. It writes its logs to `~/Library/Logs/coding-agent-bridge.log`.
- Why: A desktop app has no terminal, so its logs go to a file.
- Effect: The app sets `MENU_BAR=true` for itself. It changes ADR-085, and shows the menu always when the bridge runs as an app. It was a part of the first version of ADR-049.

## ADR-097: The app takes PATH from the login shell of the person

- Date: 2026-12-12
- Status: accepted
- Scope: `bridge_data/bridge_data.go`, `main.go`.
- Decision: When the bridge runs from an app, it takes `PATH` from the login shell of the person. It runs the shell interactively, so the shell also reads `.zshrc`.
- Why: A program that macOS starts gets a short `PATH`. The agents need `claude`, `codex`, `git` and `gh`, which are often in folders that only the shell files add. A release app has no install shell that can give its `PATH`. A broken shell profile must not stop Fidi from starting.
- Effect: The shell gets at most 10 seconds. It was a part of the first version of ADR-049.

## ADR-098: The person chooses "Open at Login" in the menu

- Date: 2026-12-12
- Status: accepted
- Scope: `infra/login_item_client*.go`, `menubar/login_item_menu.go`, `scripts/build_app.sh`.
- Decision: The menu item "Open at Login" has a check mark. It registers the app with SMAppService of macOS.
- Why: SMAppService is the macOS service for login items. The person sees the item in System Settings and can switch it off there too.
- Effect: The app also shows in System Settings > General > Login Items. When macOS asks for approval, the menu opens these settings. The app needs macOS 13 or later. `scripts/build_app.sh` sets this version in `minimum_macos_version`. A bridge that runs with `go run` has no "Open at Login". It was a part of the first version of ADR-049.

## ADR-099: After a setup, the app opens a new copy of itself

- Date: 2026-12-12
- Status: accepted
- Scope: `main.go`, `bridge_data/desktop_app_darwin.go`.
- Decision: After a setup, the app opens a new copy of itself with `open -n`, and stops. The new copy waits up to 2 minutes for the lock.
- Why: The old copy runs until it ends, so `open` needs `-n`. The old bridge holds the lock until it ends. Its runs can take up to 40 seconds to stop. A restarted Fidi waits for the lock of the old Fidi, and does not fail.
- Effect: The new copy gets `BRIDGE_RESTARTED=true`, and waits for the lock. A bridge that runs with `go run` stops at a restart. The person starts it again. It was a part of the first version of ADR-049.

## ADR-100: The Linear app setup checks the client ID and secret before it saves them

- Date: 2026-12-13
- Status: accepted
- Scope: `services/linear_app_setup/`, `infra/linear_app_credentials_checker.go`.
- Decision: The bridge requests a Linear access token with the client ID and secret before it saves them. When Linear refuses, the bridge saves nothing.
- Why: A wrong value would show only when the first webhook arrives. The token request finds a wrong client ID or secret at once. It also installs the app in the workspace, as ADR-018 describes.
- Effect: The bridge tells the person to check the values and the client credentials switch. Only a workspace admin can install the app with the token request. It was a part of the first version of ADR-050.

## ADR-101: The Linear app setup does not replace an app

- Date: 2026-12-13
- Status: accepted
- Scope: `services/linear_app_setup/`, `.env.example`.
- Decision: The setup refuses an agent whose client ID is set already. `.env.example` leaves the app settings and the webhook secrets empty.
- Why: A value in `.env` wins over `settings.env`, so the bridge would not use a second app. A placeholder in `.env` would block the setup in the same way.
- Effect: A second setup of the same agent fails. It was a part of the first version of ADR-050.

## ADR-102: The install moves the data of the old name

- Date: 2026-12-13
- Status: accepted
- Scope: `scripts/install_app.sh`.
- Decision: The install removes `Coding Agent Bridge.app`. It moves the old data folder and the old log to the new paths.
- Why: The database and git store full paths into the data folder, for example the paths of the worktrees. The link keeps these paths working.
- Effect: A symbolic link at the old data path points to the new folder. The old paths still work after the rename. It was a part of the first version of ADR-051.

## ADR-103: The relay Worker keeps its old name

- Date: 2026-12-13
- Status: accepted
- Scope: `services/webhook_relay/`.
- Decision: The relay Worker keeps the name `coding-agent-bridge-relay`.
- Why: The Linear webhook URL of an app made on the Linear page cannot change. A new Worker name gives a new URL.
- Effect: The Worker address does not say "Fidi". It was a part of the first version of ADR-051.

## ADR-104: The code keeps the word "bridge" in its names

- Date: 2026-12-13
- Status: accepted
- Scope: the whole repo.
- Decision: The code keeps the word "bridge" in its names, for example `bridge_data` and `bridgeMenu`.
- Why: The word tells what the program does.
- Effect: The names in the code differ from the name of the app. It was a part of the first version of ADR-051.

## ADR-105: The bridge checks and orders the allowed GitHub logins

- Date: 2026-12-13
- Status: accepted
- Scope: `services/github_webhook/`.
- Decision: Commas or spaces separate the logins. The bridge refuses a login that GitHub does not allow, and then saves nothing.
- Why: A typing error in a login would let no comment of that person reach an agent. Nothing would show the error.
- Effect: GitHub allows only letters, digits and single hyphens, with no hyphen at the start or the end. A login has at most 39 characters. The bridge stores the logins in lowercase, without duplicates, and in alphabetical order. It was a part of the first version of ADR-052.

## ADR-106: A change of the allowed logins works at once

- Date: 2026-12-13
- Status: accepted
- Scope: `services/github_webhook/`, `.env.example`.
- Decision: The bridge saves the list in `settings.env` and uses it at once, with no restart. `.env.example` leaves `GITHUB_ALLOWED_LOGINS` empty.
- Why: A restart stops the running agents for a while, and a change to the list does not need one. A value in `.env` wins over `settings.env` at the next start. So a placeholder in `.env` would undo the change of the menu.
- Effect: When `.env` sets `GITHUB_ALLOWED_LOGINS`, the change of the menu works only until the next start. It was a part of the first version of ADR-052.

## ADR-107: The menu bar shows only the helmet

- Date: 2026-12-13
- Status: accepted
- Scope: `menubar/menu_bar_icon_darwin.go`, `menubar/icons/`.
- Decision: The menu bar shows only the helmet, as a one-color template image. The number of active runs follows it, as before.
- Why: At the size of the menu bar, the arms and legs of the runner become too thin to see. The helmet stays clear. macOS shows a template image in black or white to match the menu bar. It does the same for its own icons.
- Effect: With no active run, only the helmet shows. It was a part of the first version of ADR-053.

## ADR-108: The SVG files are the source of the icons, and the repo also holds the made files

- Date: 2026-12-13
- Status: accepted
- Scope: `assets/`, `menubar/icons/`.
- Decision: The SVG files in `assets/` are the source. The repo also holds the PNG and the `.icns` file made from them.
- Why: With the made files in the repo, a build needs no drawing tool.
- Effect: A change to an icon needs a new PNG or `.icns` file, made from the changed SVG. It was a part of the first version of ADR-053.

## ADR-109: The Mac app holds one universal program

- Date: 2026-12-13
- Status: accepted
- Scope: `scripts/build_app.sh`, `scripts/install_app.sh`.
- Decision: `build_app.sh` builds `Fidi.app` with one universal program for Apple Silicon and Intel Macs. Both `install_app.sh` and the release use it.
- Why: The menu and SQLite use C code, so Go cannot build both chip types in one step. Each chip type gets its own build, and `lipo` joins them.
- Effect: The build needs clang for both chip types. It was a part of the first version of ADR-054.

## ADR-110: The app has an ad-hoc signature, and Apple does not notarize it

- Date: 2026-12-13
- Status: accepted
- Scope: `scripts/build_app.sh`.
- Decision: The app has an ad-hoc signature. Apple does not notarize it.
- Why: macOS on Apple Silicon runs no unsigned code. Notarization needs a paid Apple Developer account.
- Effect: A download from a browser gets the quarantine flag. macOS then blocks the app until the person allows it in System Settings. It was a part of the first version of ADR-054.

## ADR-111: install.sh downloads the release with curl and checks its checksum

- Date: 2026-12-13
- Status: accepted
- Scope: `scripts/install.sh`.
- Decision: `install.sh` downloads the latest release with curl, and checks the checksum. Then it stops a running Fidi, puts the app in `~/Applications`, and opens it.
- Why: curl does not mark a downloaded file with the quarantine flag of macOS. So macOS opens the app without a warning, although Apple did not notarize it. A damaged or changed download must not replace a working app.
- Effect: A download with a wrong checksum stops the install. It was a part of the first version of ADR-054.

## ADR-112: Only install_app.sh moves the data of the old name

- Date: 2026-12-13
- Status: accepted
- Scope: `scripts/install_app.sh`, `scripts/install.sh`.
- Decision: Only `install_app.sh` moves the data of the old name of ADR-102. `install.sh` does not.
- Why: Only the first installs had the old name, and those installs used `install_app.sh`.
- Effect: `install.sh` has no step for the old name. It was a part of the first version of ADR-054.

## ADR-113: A context handoff limit is from 50000 to 1000000 tokens

- Date: 2026-12-13
- Status: accepted
- Scope: `services/agent_run/`.
- Decision: A limit is a number of tokens from 50000 to 1000000. The bridge refuses a limit outside this range.
- Why: Below 50000 tokens, an agent would hand off after almost every run. Above 1000000 tokens, no current model can reach the limit.
- Effect: Commas, underscores and spaces in the number are allowed. At startup, a setting outside the range stops the bridge with an error. It was a part of the first version of ADR-055.

## ADR-114: A new context handoff limit works from the next run on

- Date: 2026-12-13
- Status: accepted
- Scope: `services/agent_run/`.
- Decision: The bridge saves the limit in `settings.env`, and uses it from the next run on, with no restart.
- Why: The bridge checks the limit only after a run, so a new limit needs no restart.
- Effect: A value in `.env` wins over `settings.env` at the next start, as in ADR-106. It was a part of the first version of ADR-055.

## ADR-115: A copy row shows an address with a copy button

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/dialog_client*.go`.
- Decision: A copy row shows an address on one line, with a button that copies it.
- Why: A long address that wraps over several lines is hard to read and to copy. A copy button copies the full address in one click.
- Effect: The setup details and the Linear app setup show their addresses in copy rows. It was a part of the first version of ADR-056.

## ADR-116: The context handoff limit uses a slider and a number field

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/dialog_client*.go`, `menubar/setup_menu.go`, `services/agent_run/`.
- Decision: The context handoff limit uses a slider from 50000 to 1000000 tokens, in steps of 10000, and a number field. The field takes any whole number, and the service checks the range.
- Why: A slider shows the range and the current limit at a glance. The number field lets the person enter an exact value.
- Effect: Saving a new limit shows no confirmation dialog. The menu item shows the saved value. `MinContextHandoffTokens` and `MaxContextHandoffTokens` of `services/agent_run/` are exported. So the slider uses the same range as the service. It was a part of the first version of ADR-056.

## ADR-117: Fidi adds a hidden Edit menu

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/dialog_client_darwin.go`.
- Decision: Fidi adds a hidden Edit menu, so Cmd+C, Cmd+V, Cmd+X, Cmd+A and Cmd+Z work in the text fields.
- Why: A menu bar app has no main menu. A text field gets the copy and paste keys only from the Edit menu, and the setup steps paste tokens.
- Effect: The Edit menu does not show. It was a part of the first version of ADR-056.

## ADR-118: The Setup menu has one submenu for each agent

- Date: 2026-12-13
- Status: accepted
- Scope: `menubar/setup_menu.go`.
- Decision: The Setup menu has one submenu for each agent. The submenu shows its Linear app, its GitHub app, and the context handoff limit with its current value.
- Why: A flat Setup menu repeats each setup item for each agent. A submenu for each agent keeps the menu short.
- Effect: A part that is set up shows a checkmark and cannot be clicked. A part that is not set up shows "Set up …". The Setup menu shows the setup state of the start. A finished setup restarts Fidi, so the menu shows the new state. It moves the menu items of ADR-055 into a submenu for each agent. It was a part of the first version of ADR-056.

## ADR-119: On Linux, the data and the logs follow the XDG folders

- Date: 2026-12-13
- Status: accepted
- Scope: `bridge_data/`.
- Decision: On Linux, the data stays in `~/.config/fidi`, and the logs go to `~/.local/state/fidi/fidi.log`. A set `XDG_CONFIG_HOME` or `XDG_STATE_HOME` moves these folders.
- Why: Fidi follows the XDG settings of the user.
- Effect: The uninstall also uses these folders. It was a part of the first version of ADR-057.

## ADR-120: The Linux desktop entry tells the program that it runs as the app

- Date: 2026-12-13
- Status: accepted
- Scope: `bridge_data/desktop_app_linux.go`, `scripts/install_linux_files.sh`.
- Decision: The Linux desktop entry sets `FIDI_DESKTOP_APP=true`. Only then does the program show the menu and write its logs to a file.
- Why: A Linux program has no app bundle. So the desktop entry must tell the program that it runs as the app.
- Effect: A program that a terminal starts writes its logs to the terminal. It was a part of the first version of ADR-057.

## ADR-121: On Linux, "Open at Login" writes an autostart entry, and a restart starts a new session

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/login_item_client_linux.go`, `bridge_data/desktop_app_linux.go`.
- Decision: On Linux, "Open at Login" writes `fidi.desktop` in `~/.config/autostart`. A restart starts the program again in a new session (`Setsid`).
- Why: Linux needs no approval for an autostart entry. A new session keeps the new Fidi alive when the old one stops.
- Effect: On Linux, the menu never opens the login item settings. It was a part of the first version of ADR-057.

## ADR-122: One thread runs all GTK calls

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/dialog_client_linux.go`.
- Decision: One thread runs all GTK calls. Fidi starts it at the first dialog.
- Why: GTK must run all its calls on the thread that started it. Go can run a goroutine on one fixed thread.
- Effect: The Go code hands each GTK call to this thread. It was a part of the first version of ADR-058.

## ADR-123: The Go code names the dialog icons, and each system maps them

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/dialog_client*.go`.
- Decision: The Go code sends neutral icon names. Each system maps them to its own icons.
- Why: macOS has SF Symbols, and Linux has icon themes. The names of one do not exist in the other.
- Effect: A new icon needs a mapping on each system. It was a part of the first version of ADR-058.

## ADR-124: The Linux tray shows a white helmet

- Date: 2026-12-13
- Status: accepted
- Scope: `menubar/menu_bar_icon_linux.go`.
- Decision: The Linux tray shows the helmet in white. This replaces the color icon of ADR-057.
- Why: The top bar of Ubuntu and GNOME is dark, so a white helmet shows well. A full color icon was too large for the bar.
- Effect: On a light top bar, the white helmet is hard to see. It replaces the decision of ADR-057 on the tray icon. It was a part of the first version of ADR-058.

## ADR-125: The Linux desktop entries give the full icon path and the window class

- Date: 2026-12-13
- Status: accepted
- Scope: `scripts/install_linux_files.sh`.
- Decision: The desktop entries give the full path of a PNG icon, and set `StartupWMClass=fidi`.
- Why: The app grid did not show the icon when the entry gave only its name. A full path does not need the icon cache. The dialog windows set the program name `fidi`. `StartupWMClass` connects them to the entry, so they show the Fidi icon.
- Effect: A move of the icon file needs a new desktop entry. It was a part of the first version of ADR-058.

## ADR-126: On Linux, the clipboard needs wl-copy or xclip

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/dialog_client_linux.go`.
- Decision: A copy button on Linux runs `wl-copy` on Wayland, or `xclip` on X11. Without both programs, the copy fails with an error.
- Why: GTK has no simple clipboard call from the bridge thread. Wayland and X11 need different programs.
- Effect: The error tells the person to install wl-clipboard or xclip. It was a part of the first version of ADR-058.

## ADR-127: The release workflow builds the Linux packages on Ubuntu 24.04

- Date: 2026-12-13
- Status: accepted
- Scope: `.github/workflows/release.yml`.
- Decision: The release workflow builds the Linux packages on Ubuntu 24.04. The program does not include its own copies of GTK and libadwaita.
- Why: A Linux program runs only on systems whose libraries are as new as those of the build system, or newer. Ubuntu 24.04 is the oldest supported Ubuntu LTS with GTK 4 and libadwaita. Every GNOME desktop has GTK and libadwaita, and their versions must match the desktop.
- Effect: The program needs the GTK 4, libadwaita and json-glib libraries of the system. A system older than Ubuntu 24.04 cannot run the release package. It can build Fidi from a clone. It was a part of the first version of ADR-059.

## ADR-128: The Linux dialog styles use the named colors of libadwaita

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/dialog_client_linux.go`.
- Decision: The dialog styles use the named colors of libadwaita, such as `@accent_bg_color`, not CSS variables.
- Why: GTK 4.14 on Ubuntu 24.04 does not read CSS variables. Newer GTK versions still read the named colors.
- Effect: The dialogs follow the accent color of the desktop. It was a part of the first version of ADR-059.

## ADR-129: A missing GitHub App on a repository is a business error

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/github_app_client.go`, `services/webhook_relay/`, `menubar/project_menu.go`, `commands/project/project_command.go`.
- Decision: GitHub answers 404 when Fidi asks for the installation of an app on a repository. The webhook relay service then returns a business error with the category `GITHUB_APP_NOT_INSTALLED`.
- Why: The services return business errors (ADR-009). So the menu and `fidi project` test the category, not an error of `infra`.
- Effect: `infra` returns `ErrGithubAppNotInstalled` for the 404. The service turns it into the category when no app of an agent is installed on the repository. It was a part of the first version of ADR-060.

## ADR-130: A click on a project opens the project dialog, which finishes the setup

- Date: 2026-12-13
- Status: accepted
- Scope: `menubar/project_menu.go`, `menubar/menu_dialogs.go`, `infra/dialog_client*.go`.
- Decision: A click on a project opens the project dialog. The dialog shows the repository, the clone, the webhook state and the GitHub Apps, and it removes the project too.
- Why: A new repository often does not have the apps yet. Without the apps, the agents cannot push code, and the webhook is not set. The person must know which apps to install, and where. The webhook needs only one app. An agent needs its own app to push code, so the person must see each app. A project can use only one agent on purpose, so a missing app is not a warning.
- Effect: A missing app has an Install button that opens its install page. After an Install button, the dialog shows Check Again, which asks GitHub again. When the webhook is not set, the dialog shows Finish Setup, which sets the webhook again. After `project add` in the menu, the project dialog shows the added project. The menu shows ⚠ only for a missing webhook, not for a missing app. A project in the menu has no submenu. Its Remove item moved into the project dialog. `ChooseAction` can show a Cancel button. A row button of a dialog can be red. It moves "Remove…" of ADR-044 into the project dialog. It was a part of the first version of ADR-060.

## ADR-131: Fidi asks GitHub for the install state of the apps each time

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/github_app_client.go`, `services/webhook_relay/`.
- Decision: Fidi asks GitHub each time the project dialog opens whether each app is installed on the repository. It does not store the answer.
- Why: The person can install or remove an app on GitHub at any time. A stored install state would become wrong.
- Effect: The install page of an app is `https://github.com/apps/<slug>/installations/new`. Fidi reads the slug from `GET /app` one time. `GithubAppClientInterface` has the methods `GetAppInstallPageUrl` and `IsAppInstalledOnRepository`. It was a part of the first version of ADR-060.

## ADR-132: The command `fidi project connect` sets the webhook of a project again

- Date: 2026-12-13
- Status: accepted
- Scope: `commands/project/project_command.go`.
- Decision: The command `fidi project connect --github-repository <owner/name>` sets the webhook again. `project add` and `project connect` print the install state of each app, and the install page of a missing app.
- Why: `relay setup` needs a Cloudflare API token. A person who added a project from the menu often does not have this token.
- Effect: The project stays when the webhook fails. The person sets it later with `project connect`. It was a part of the first version of ADR-060.

## ADR-133: An error dialog shows only the cause of an internal error

- Date: 2026-12-13
- Status: accepted
- Scope: `menubar/menu_dialogs.go`.
- Decision: An error dialog does not show the general message of an internal error. It shows only the cause.
- Why: The general message "The server failed to process the request." does not help the person of a desktop app.
- Effect: The dialog shows the message and the cause of a business error that is not internal. It was a part of the first version of ADR-060.

## ADR-134: Each computer has a random ID and a name

- Date: 2026-12-13
- Status: accepted
- Scope: `bridge_data/computer_identity.go`, `infra/bridge_settings_client.go`, `relay/src/webhook_relay.js`.
- Decision: Each computer has a random computer ID and a computer name. Fidi makes them at the first start and stores them in `settings.env` as `FIDI_COMPUTER_ID` and `FIDI_COMPUTER_NAME`.
- Why: The ID identifies a computer. It is random, so two computers cannot get the same ID. An export of the settings must not copy it. A UUID has 36 characters. The relay limit of 64 characters stops large values in the storage.
- Effect: The default computer name comes from the hostname. It has only lowercase letters, digits and single dashes, and at most 40 characters. When the hostname has no usable characters, the name is "computer". The relay accepts a computer ID of at most 64 characters. It was a part of the first version of ADR-061.

## ADR-135: The relay refuses a computer that it cannot register

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: The relay refuses a connection with no valid ID or name (400), and a removed computer (403). It also refuses a name that another ID has (409).
- Why: The computer name becomes the name of a Linear label in a later step. Two computers with one name would give one label for two owners.
- Effect: The table `removed_computers` holds the removed IDs. The menu shows the text of the relay. It was a part of the first version of ADR-061.

## ADR-136: After a refusal, Fidi stops reconnecting to the relay

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/webhook_relay_client.go`.
- Decision: After a refusal, Fidi stops reconnecting.
- Why: A refused connection gets the same answer again. More attempts only fill the log.
- Effect: The menu shows the refusal of the relay (ADR-135). It was a part of the first version of ADR-061.

## ADR-137: Fidi sends its projects to the relay

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/webhook_relay_client.go`, `main.go`.
- Decision: After each connect, Fidi sends `{"type":"projects","projects":[...]}`. Fidi reads its projects every 30 seconds, and sends the list again when it changed.
- Why: The command `fidi project add` runs in a separate process. The periodic read also sees the projects that it adds.
- Effect: Each project has its Linear project ID and its GitHub repository. It was a part of the first version of ADR-061.

## ADR-138: Fidi uploads the Linear app values as Worker secrets

- Date: 2026-12-13
- Status: accepted
- Scope: `services/webhook_relay/`.
- Decision: Fidi uploads the client ID, the client secret and the webhook secret of each Linear agent app as Worker secrets. The secrets have the names of the settings, for example `LINEAR_CLAUDE_CLIENT_ID`.
- Why: The relay writes to Linear with the client. The relay needs the webhook secrets to check that a Linear webhook is real before it acts on it.
- Effect: Fidi uploads only the settings that have a value. It gives the Worker of ADR-039 the Linear secrets. It was a part of the first version of ADR-062.

## ADR-139: The deploy hash covers the Worker code and the Worker secrets

- Date: 2026-12-13
- Status: accepted
- Scope: `services/webhook_relay/`, the column `webhook_relays.worker_deploy_hash`.
- Decision: The column `worker_deploy_hash` holds the SHA-256 of the Worker code and of each Worker secret. At each start, Fidi deploys the Worker again when the hash changed.
- Why: A setting change takes effect at the next start. The hash makes the next start upload the new secrets.
- Effect: The first start after this change deploys the Worker again, because the stored hash covers only the code. This needs the stored Cloudflare API token. Fidi stores a hash of the secrets, and not the secrets, in this column. It adds the Worker secrets to the hash of ADR-084. It was a part of the first version of ADR-062.

## ADR-140: The relay gets its own Linear token with the same scopes as Fidi

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: The relay gets a Linear token with the `client_credentials` grant, and asks for the same scopes as Fidi. It stores the token in the Durable Object.
- Why: Linear keeps several tokens of an app valid when they have the same scopes. A token with other scopes replaces the tokens of the app, so the token of Fidi would stop working. A token is valid for 30 days, and Linear keeps at most 1,000 tokens of an app. A new token for each request would push out the token of Fidi, and would add time. A Worker request has a short time limit. A slow Linear must not use it all.
- Effect: The relay uses the Claude app, or the Codex app when the Claude app is not set. It asks for a new token one hour before the token expires, and after a 401 answer. Each Linear request of the relay has a timeout of 5 seconds. It was a part of the first version of ADR-062.

## ADR-141: An alarm creates the Computer labels

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: Each connection of a computer starts a Durable Object alarm. The alarm finds the group and its labels again, and creates or renames the missing labels.
- Why: Cloudflare runs a failed alarm again. A slow or failed Linear request does not block the connection of the computer.
- Effect: The alarm stores the label ID of each computer. When a label with the name of the computer exists, the relay uses it. A label that a person deleted comes back at the next connection. It was a part of the first version of ADR-062.

## ADR-142: The relay sends a GitHub webhook to each computer with the repository

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: A GitHub webhook goes to each computer that has a project with the repository of the webhook. The comparison ignores case.
- Why: Fidi ignores a pull request whose branch names no issue that it knows. So a computer that has the repository, but not the agent run, does nothing with the webhook.
- Effect: Several computers can get the same GitHub webhook. It was a part of the first version of ADR-063.

## ADR-143: The relay does not store a webhook with no recipient

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: The relay does not store a webhook with no recipient. It still answers 200.
- Why: A webhook with no recipient would stay for 7 days, and no computer would collect it.
- Effect: Linear and GitHub do not send such a webhook again. It was a part of the first version of ADR-063.

## ADR-144: The relay checks the signature of each Linear webhook

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: The relay checks the `Linear-Signature` header of each Linear webhook with the webhook secret of the agent. It refuses a wrong signature with 401.
- Why: The relay acts on the body of a webhook. Without the signature check, anybody who knows the address could start work on a computer.
- Effect: The bridge still checks the signature again (ADR-006). It was a part of the first version of ADR-064.

## ADR-145: The relay asks the person which computer works on an issue

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: The question is an elicitation with the signal `select`. It has one option for each candidate computer, and the next message of the person is the answer.
- Why: The answer to the question sets the label, so the relay asks only one time for each issue.
- Effect: No computer gets the answer message. An answer that names no computer gets the question again. A stop before the answer deletes the waiting session and its webhooks. It was a part of the first version of ADR-064.

## ADR-146: The owner gets its webhooks before the label requests

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: The relay sends the waiting webhooks to the owner first. Then it adds the label of the owner to the issue, and removes the other labels of the group.
- Why: The owner must post an activity within 10 seconds after a new session. So the webhooks go to the owner before the slower label requests.
- Effect: When the label request fails after the owner is stored, the relay only logs the failure. The next session of the issue then uses the rules again. It was a part of the first version of ADR-064.

## ADR-147: The relay posts in a session with the app of the agent of that session

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: The relay posts in a session with the Linear app of the agent of that session. It keeps one token for each app in the table `linear_access_tokens`.
- Why: Linear refuses an activity in a session from another app. So the relay needs the token of each agent app.
- Effect: Both Linear apps need their Worker secrets. It was a part of the first version of ADR-064.

## ADR-148: The relay reads the labels of an issue from Linear after an Issue webhook

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: The relay reads Issue webhooks from both Linear apps, and sends them to no computer. The alarm reads the labels of each checked issue from Linear.
- Why: The documentation of Linear does not list the fields of an Issue webhook. Linear sends an Issue webhook for each change of an issue. Some of these webhooks arrive before the relay adds its own label. So an issue without a label keeps its owner.
- Effect: Each Issue webhook puts the issue in the table `issue_label_checks`. An issue with no owner or with no Computer label does not change. Linear must send Issue webhooks. The person turns on the category "Issues" in the webhook settings of one Linear app. It was a part of the first version of ADR-065.

## ADR-149: A move ends at the handoff, after 10 minutes, or at once for an offline computer

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: The move ends at the answer, after 10 minutes, or at once when the old computer is offline. The relay then stores the new owner.
- Why: A computer that is offline cannot answer. It gets the request when it connects, so it does not continue a run of an issue that moved away.
- Effect: The relay finishes a move as soon as the old computer sends the handoff. It was a part of the first version of ADR-065.

## ADR-150: The new computer gets the handoff first, and then the webhooks of the issue

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: At the end of a move, the new computer gets the handoff on the path `/api/v1/relay/issue-handover`. Then it gets the webhooks of the issue that the old computer did not confirm, and then the waiting webhooks.
- Why: The bridge handles the webhooks in the order of their IDs, also after a new connection. The new IDs put the handoff first.
- Effect: Each of these webhooks gets a new ID after the ID of the handoff. It was a part of the first version of ADR-065.

## ADR-151: The relay posts a thought at the start of a move, and a response at the end

- Date: 2026-12-13
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: The relay posts a thought at the start of a move, and a response at the end. It posts them in the newest session of the issue.
- Why: Linear shows a session as active after a thought, and as complete after a response. The new computer does no work until the person writes again.
- Effect: The person sees the move in the agent session. It was a part of the first version of ADR-065.

## ADR-152: The relay message paths accept only the requests of the relay client

- Date: 2026-12-13
- Status: accepted
- Scope: `controllers/relay_message/`, `middlewares/relay_message_origin_middleware.go`.
- Decision: The paths `/api/v1/relay/issue-handover-request` and `/api/v1/relay/issue-handover` accept only the requests that the relay client hands to the router. Other requests get "not found".
- Why: Only the relay can tell that an issue moves. A request from the internet must not stop work or add a handoff.
- Effect: The local server answers "not found" on these paths. It was a part of the first version of ADR-066.

## ADR-153: The bridge answers a handover request at once, and hands over in the background

- Date: 2026-12-13
- Status: accepted
- Scope: `services/issue_move/`.
- Decision: At a handover request, the bridge answers at once. The hand-over continues in the background.
- Why: The relay client handles one message at a time, and it must keep reading pings. A hand-over can take minutes.
- Effect: The relay confirms the request before the handoff exists. It was a part of the first version of ADR-066.

## ADR-154: The bridge sends the handoff to the relay, or an empty handoff

- Date: 2026-12-13
- Status: accepted
- Scope: `services/issue_move/`, `infra/webhook_relay_outbox.go`.
- Decision: The bridge sends the handoff to the relay in a `handover` message. An issue that this computer does not know, or a failed hand-over, sends an empty handoff.
- Why: The relay ends a move without a handoff only after 10 minutes. An empty handoff ends the move at once when there is no work to hand over.
- Effect: An empty handoff for an unknown issue goes at once. It was a part of the first version of ADR-066.

## ADR-155: The messages for the relay wait in an outbox of at most 64 messages

- Date: 2026-12-13
- Status: accepted
- Scope: `infra/webhook_relay_outbox.go`, `infra/webhook_relay_client.go`.
- Decision: The messages for the relay wait in an outbox of at most 64 messages. The relay client sends them while it has a connection.
- Why: The outbox keeps a handoff while the connection is down. The limit stops a slow relay from filling the memory.
- Effect: A failed send puts the message back. It was a part of the first version of ADR-066.

## ADR-156: The new computer stores a received handoff until the next session of the issue

- Date: 2026-12-13
- Status: accepted
- Scope: `services/issue_move/`, `services/linear_webhook/`, the table `received_issue_handoffs`.
- Decision: On the new computer, a handoff goes into the table `received_issue_handoffs`, one row for each Linear issue. The next session of the issue gets it in its prompt once, and then the row is deleted.
- Why: The handoff can arrive before the next session of the issue starts. The table keeps it also across a restart.
- Effect: A restart does not lose a received handoff. It was a part of the first version of ADR-066.

## ADR-157: The new computer moves its local branch to the pushed branch with a fast-forward only

- Date: 2026-12-13
- Status: accepted
- Scope: `services/issue_move/`, `infra/git_client.go`.
- Decision: When the issue has a local branch, the new computer fetches origin and moves that branch to the pushed branch. It does only a fast-forward.
- Why: A fast-forward never removes work. When the branches have split, a person must decide. A stuck fetch must not block the move. One minute is enough for one branch.
- Effect: The fetch has a timeout of 1 minute. A failure is logged, and the move continues. It was a part of the first version of ADR-066.

## ADR-158: A message in an unknown agent session registers that session

- Date: 2026-12-13
- Status: accepted
- Scope: `services/linear_webhook/`.
- Decision: A message in an agent session that this computer does not know registers that session. The message must have an issue and a text.
- Why: The sessions of a moved issue were made on the old computer. The person writes in them, and the new computer must answer.
- Effect: A stop in such a session does nothing. The new computer answers in the old sessions of a moved issue. It was a part of the first version of ADR-066.

## ADR-159: The relay drops the work of a removed computer

- Date: 2026-12-14
- Status: accepted
- Scope: `relay/src/webhook_relay.js`.
- Decision: The relay drops the webhooks that the removed computer did not confirm. The issues of a removed computer have no owner.
- Why: A removed computer cannot do the work of its webhooks. The next webhook of an issue reaches the new owner.
- Effect: At the next webhook of an issue, the relay decides a new owner with the usual rules. A move from a removed computer ends at once, with no handoff. A move to a removed computer goes back to the old computer. It was a part of the first version of ADR-067.

## ADR-160: The person can also remove this computer from the relay

- Date: 2026-12-14
- Status: accepted
- Scope: `menubar/computer_menu.go`.
- Decision: The person can also remove this computer in the Computers dialog. Then the relay refuses it, and the menu shows the refusal of the relay.
- Why: The person can leave the relay before they delete Fidi.
- Effect: This computer needs a new computer ID to join again. It was a part of the first version of ADR-068.

## ADR-161: The relay delete can also delete the GitHub webhooks and the Linear labels

- Date: 2026-12-14
- Status: accepted
- Scope: `services/webhook_relay/`, `relay/src/webhook_relay.js`.
- Decision: The person can also delete the GitHub webhooks and the Linear labels. Fidi deletes the Linear labels through the relay, before it deletes the Worker.
- Why: A person who sets up a new relay can keep the webhooks and labels. Only the relay has the Linear tokens. After the Worker is deleted, Fidi cannot delete the labels. Fidi does not know the projects of computers that were removed earlier.
- Effect: The relay deletes the label group "Computer" and its labels. The relay refuses to delete the labels while it has a computer. It does not create the label group again when it has no computer. Fidi deletes the relay webhook of each project on this computer. It deletes only a webhook whose address is the relay address. The webhooks of the projects of removed computers stay in GitHub. The person deletes them by hand. It was a part of the first version of ADR-069.

## ADR-162: A failed part of the relay delete does not stop the other parts

- Date: 2026-12-14
- Status: accepted
- Scope: `services/webhook_relay/`, `relay/src/webhook_relay.js`.
- Decision: A failed delete of the labels or of a webhook does not stop the delete. A failed delete of the Worker stops the delete, and Fidi keeps the stored relay.
- Why: With the stored relay, the person can try the delete again. Linear failed when the relay cannot delete the labels, so the relay answers 502.
- Effect: Fidi lists the items that it did not delete. When Fidi has no Cloudflare API token, it deletes the stored relay and lists the Worker as not deleted. It was a part of the first version of ADR-069.

## ADR-163: The uninstall removes this computer from the relay first

- Date: 2026-12-14
- Status: accepted
- Scope: `services/uninstall/`.
- Decision: The uninstall removes this computer from the relay first. When no other computer uses the relay, the person keeps it or deletes it.
- Why: The other computers must not wait for a computer that is gone. When the relay does not know this computer, another computer already removed it. So the goal is reached.
- Effect: A delete can include the GitHub webhooks and the Linear labels. When the relay does not answer, the uninstall continues. This computer then stays in the relay. When the remove from the relay fails, the uninstall stops and deletes nothing. The uninstall counts "computer not found in the relay" as removed. It was a part of the first version of ADR-070.

## ADR-164: Argon2id and AES-256-GCM protect the settings file

- Date: 2026-12-14
- Status: accepted
- Scope: `infra/password_seal_client.go`.
- Decision: Argon2id makes the key from the password. AES-256-GCM encrypts the file, and the header, the salt and the nonce are also authenticated.
- Why: The file holds all the secrets of Fidi, and a person copies it by mail, chat or USB. So a password must protect it. Argon2id makes each password guess slow and expensive in memory. GCM detects a changed file. A change of the Argon2id values needs a new header version, so old files still open.
- Effect: The file starts with the header "FIDI-SEALED-1". A wrong password, a changed file, or another file gives one error. The import then writes nothing. It was a part of the first version of ADR-071.

## ADR-165: The export makes a random password

- Date: 2026-12-14
- Status: accepted
- Scope: `services/settings_transfer/`, `infra/password_seal_client.go`.
- Decision: The export makes a random password, and shows it once. The password has 20 characters of Crockford base32 in groups of 4, so it holds 100 random bits.
- Why: A password that a person chooses is often weak. A random password of 100 bits cannot be guessed.
- Effect: Fidi does not save the password. The export file has mode 600. A write keeps the mode of a file that exists. So the export sets the mode again. The import ignores case, dashes and spaces. It was a part of the first version of ADR-071.

## ADR-166: The import replaces the shared settings of this computer

- Date: 2026-12-14
- Status: accepted
- Scope: `services/settings_transfer/`, `infra/bridge_settings_client.go`.
- Decision: The import replaces the relay that this computer has. It removes the imported names from the `.env` file of the data folder.
- Why: A value in the `.env` file of the data folder wins over `settings.env`. An old value there would hide the imported value. A Linux restart keeps the environment of the old process.
- Effect: The import also sets the imported values in the environment of the running process. It was a part of the first version of ADR-071.

## ADR-167: The import clears the computer ID

- Date: 2026-12-14
- Status: accepted
- Scope: `services/settings_transfer/`.
- Decision: The import clears the ID of this computer. Fidi then makes a new ID at the next start.
- Why: The relay refuses a computer ID that a person removed. A new ID lets a removed computer join again.
- Effect: The name of the computer stays. It was a part of the first version of ADR-071.

## ADR-168: Each Linear reply of a run has its own timeout

- Date: 2026-12-14
- Status: accepted
- Scope: `services/agent_run/`.
- Decision: The bridge gives Linear 10 seconds to accept one reply of a run. The reply has its own timeout, apart from the timeout of the run.
- Why: A slow Linear must not hold the issue queue. A reply must work also after the run timed out.
- Effect: A reply that takes longer is logged as a failure.

## ADR-169: The services read and write the settings through the bridge settings client

- Date: 2026-12-14
- Status: accepted
- Scope: `infra/bridge_settings_client.go`, `infra/central_infra.go`, `services/`, `bridge_data/`.
- Decision: `infra.BridgeSettingsClient` holds the file work of the settings. It saves `settings.env`, and it removes names from the `.env` file of the data folder.
- Why: ADR-072 puts the clients of the outside systems in `infra/`. ADR-011 lets each component read its own settings.
- Effect: The settings client loads and forgets the computer identity. It lists the installed files of Fidi. Its method `ReadSetting` reads one setting of the running bridge. Its method `SetProcessSetting` sets one setting in the running bridge. It reads and writes the key files of the GitHub Apps. It reads and writes the settings transfer files. It gives the home folder, and it deletes a file or a folder of Fidi. It gives the path settings, the local server address and the setting names of the GitHub Apps. `NewCentralInfra` builds the client. Each service that needs it gets `BridgeSettingsClientInterface` through its constructor. The services do not import `bridge_data`, and they call no `os.Getenv`. A service reads a setting at the same time as before. A constructor reads the settings that are fixed for the run. A method reads a setting that a setup or an import can change in the run. The webhook relay service reads `GITHUB_WEBHOOK_SECRET` in its constructor. `services/central_service` no longer reads it. `main.go` and the commands still use the paths of `bridge_data`. The services set a changed setting with `SetProcessSetting`, at the same step as before. The services do no file work on the key files of the GitHub Apps. The key files keep mode 600 and their paths. The uninstall service keeps its rules: which paths, their order, the home folder check and the report. The tests give the services the real client with a temporary home folder.

## ADR-170: An infra client writes the GitHub login of a run, and the run service renews it

- Date: 2026-12-14
- Status: accepted
- Scope: `infra/agent_github_login_client.go`, `services/agent_run/agent_github_login.go`, `services/agent_run/agent_run_service.go`.
- Decision: `infra.AgentGithubLoginClient` does the file work of the login of a run. It finds `gh`, and it creates the temporary folder with the git settings.
- Why: ADR-072 puts the clients of the outside systems in `infra/`. ADR-030 gives the rules of the login.
- Effect: The login client writes each token into the `gh` file, and it deletes the folder. `services/agent_run` holds the client as a field. The run service keeps the rules. These are the GitHub App of the agent, the bot identity, the token renewal and the retry. `AgentGithubLoginFolder.AgentEnvironment` gives the entries that point `gh` and `git` at the folder. The run service adds the bot as the author and the committer. The run creates the folder before it asks GitHub for the bot identity. When a later step fails, the run deletes the folder.

## ADR-171: The services use the client registries through interfaces

- Date: 2026-12-14
- Status: accepted
- Scope: `infra/linear_client_registry.go`, `infra/github_app_client_registry.go`, `infra/webhook_relay_outbox.go`, `infra/central_infra.go`, `services/agent_run/`, `services/linear_webhook/`, `services/github_webhook/`, `services/webhook_relay/`.
- Decision: `infra` has `LinearClientRegistryInterface` and `GithubAppClientRegistryInterface`. `CentralInfra` and the services hold these interfaces.
- Why: Each field of `CentralInfra` is an interface. An interface lets a test give a substitute, as for the repositories (ADR-024).
- Effect: The concrete registries stay in `infra/`. `CentralInfra` also holds the relay outbox as `WebhookRelayOutboxInterface`. The constructors of the services take the interfaces. The tests still pass the concrete registries. `NewCentralInfra` gives the concrete outbox to the relay client, because the client reads the waiting messages.

## ADR-172: NewCentralInfra builds the relay client, and the relay service prepares its connection

- Date: 2026-12-14
- Status: accepted
- Scope: `infra/central_infra.go`, `infra/webhook_relay_client.go`, `services/webhook_relay/`, `menubar/`, `main.go`.
- Decision: `NewCentralInfra` builds the relay client and the dialog client. The relay client has a separate start step, `PrepareWebhookRelayConnection`.
- Why: `main.go` builds each layer through its `Central*` collection (ADR-001). The relay may not exist at the start, so the client cannot get the relay values in its constructor.
- Effect: The start step takes the address and the secret of the stored relay. It also takes the ID and the name of this computer. It also takes the function that lists the projects of this computer. `PrepareWebhookRelay` of the relay service calls this step when a relay is stored. `main.go` then starts `RunWebhookRelay`. The relay connects only when a stored relay exists at the start. `RunWebhookRelay` does nothing before the start step. After a relay setup, Fidi starts again (ADR-093), and the new start prepares the connection. The menu reads the connection state with `GetWebhookRelayConnectionState` of the relay service. The state says whether a relay was set up at the start, the connection, the refusal and the computer ID. A failed read of the computer identity stops the start, as before. The relay service lists the projects from the project repository.

## ADR-173: Infra clients do the process work of the desktop app and the folder checks

- Date: 2026-12-14
- Status: accepted
- Scope: `infra/desktop_app_client.go`, `infra/git_client.go`, `bridge_data/`, `menubar/`, `services/`, `main.go`.
- Decision: `infra.DesktopAppClient` loads the PATH of the login shell. It also starts the app again after a restart.
- Why: ADR-072 puts the clients of the outside systems in `infra/`. Processes and files are outside systems.
- Effect: `GitClientInterface` has `PathExists`. The services `project`, `issue_move` and `agent_run` check a folder through it. `NewBridgeMenu` gets the desktop app flag from `main.go`. `bridge_data` keeps only names, paths and the desktop app check. `main.go` builds the desktop app client before `NewCentralInfra`. The infra clients look up programs in PATH, so PATH must be correct first. The desktop app client is not in `CentralInfra`, because only `main.go` uses it. The path check of a new project returns its own error text, not the `os.Stat` error. The services set the same values and do the same steps as before.

## ADR-174: A password seal client encrypts the settings transfer files

- Date: 2026-12-14
- Status: accepted
- Scope: `infra/password_seal_client.go`, `infra/central_infra.go`, `services/settings_transfer/`.
- Decision: `infra.PasswordSealClient` makes the password, and it seals and opens the bytes. `CentralInfra` holds it as `PasswordSealClientInterface`.
- Why: ADR-072 puts the clients in `infra/`, and `CentralInfra` holds each client as an interface (ADR-171).
- Effect: The settings transfer service gets it through its constructor. The format of the sealed file does not change (ADR-164). The password has the same form (ADR-165).

## ADR-175: The HTTP clients of infra send their requests through one function

- Date: 2026-12-14
- Status: accepted
- Scope: `infra/api_request.go`, `infra/linear_client.go`, `infra/github_app_client.go`, `infra/cloudflare_client.go`.
- Decision: `sendApiRequest` sends one request and reads the whole answer. The Linear, GitHub and Cloudflare clients use it.
- Why: The guide prefers one general mechanism when clients repeat the send steps.
- Effect: Each client keeps its own headers and its own decode step. Each API answers in its own form, so the decode stays in its client. A failed Linear request now gives "send the Linear GraphQL request" for each step before the answer. The Linear token request does the same.

## ADR-176: Each exported service method takes a context first, and each output type ends in Output

- Date: 2026-12-14
- Status: accepted
- Scope: `services/`, `menubar/`, `commands/`, `main.go`.
- Decision: Each exported method of a service interface takes `ctx` as its first parameter. A method that does not use it still takes it.
- Why: The guide puts the context first in each service operation. The guide asks for validation of each service input. One word has one meaning, so the outputs use one suffix. The guide puts the enums of model fields in `models/`. These two enums are not model fields. They are a service output state and a service input choice.
- Effect: `SaveAllowedGithubLogins` validates its input with the shared validator. Each type that a service method returns ends in `Output`. `AgentRunStateEnum` stays in `services/agent_run`. `RelayDeleteChoiceEnum` stays in `services/uninstall`. The menu passes `menuCtx`, and the webhook services pass the request context. A pull request comment starts its run after the request ends. So that run gets the request context without its cancel. At shutdown, `main.go` hands over the comments with the shutdown context. After the uninstall, `main.go` passes `context.Background()`, because `appCtx` has ended. The renamed types are `ExportSettingsOutput`, `ImportSettingsOutput`, `SetUpWebhookRelayOutput`, `DeleteWebhookRelayOutput`, `GetWebhookRelayConnectionStateOutput`, `GetUninstallStateOutput` and `GithubAppSetupOutput`.

## ADR-177: Each request DTO field has a json tag and a validate tag, and the relay messages use snake_case keys

- Date: 2026-12-14
- Status: accepted
- Scope: `controllers/*/dto.go`, `relay/src/webhook_relay.js`, `middlewares/tests/`.
- Decision: Each field of a request DTO has a `json` tag and a `validate` tag. An optional field has `validate:"omitempty"`.
- Why: The guide asks for `json` and `validate` tags on each request field. The guide uses snake_case JSON keys. The relay messages are the bridge's own JSON, so ADR-013 does not apply to them.
- Effect: A field from the path or the query also has a `json` tag with its wire name. The relay sends `issue_uuid` and `handoff_document` in the bodies of the two relay paths. The webhook DTOs accept the same payloads as before. The validator names a field by its `json` tag first. So a missing `state` or `code` in the GitHub App callback now has these names in the error text. A bridge with the old keys does not read the handover of the new relay. ADR-084 deploys the new Worker code at the start of the new bridge. The `handover` message from the bridge to the relay keeps its camelCase keys.

## ADR-178: Each component reads its own settings, and main.go keeps the menu choice in a variable

- Date: 2026-12-14
- Status: accepted
- Scope: `infra/linear_client_registry.go`, `infra/github_app_client_registry.go`, `infra/central_infra.go`, `main.go`, `menubar/bridge_menu.go`, `.env.example`.
- Decision: `NewLinearClientRegistryFromSettings` reads the Linear client settings. `NewGithubAppClientRegistryFromSettings` reads the GitHub App settings.
- Why: ADR-011 lets each component read its own settings. The guide asks for the setting near the client that uses it. The guide asks `.env.example` to list each setting that the code reads. ADR-001 builds each layer through its central collection.
- Effect: `NewCentralInfra` reads no setting. `main.go` keeps the menu choice in the variable `showsMenuBar`. It no longer sets `MENU_BAR`. `NewBridgeMenu` takes `CentralService`, `CentralInfra`, the logger, the desktop app flag and the three stop functions. `.env.example` lists the settings that Fidi sets itself, as comments. The Linear read client is the Claude client, or else the Codex client, as before. The agent processes no longer get `MENU_BAR=true` from the app. An empty line in `.env` wins over the settings file. So the Fidi settings stay as comments in `.env.example`. It replaces the Effect of ADR-096.

## ADR-179: List reads return an empty slice, and a read by a field names the field

- Date: 2026-12-14
- Status: accepted
- Scope: `repos/pending_agent_run/`, `repos/received_issue_handoff/`.
- Decision: `ListPendingAgentRuns` returns an empty slice when no row exists, and `nil` with a storage error. `GetReceivedIssueHandoff` is now `GetReceivedIssueHandoffByLinearIssueUuid`.
- Why: The guide gives this contract to each list read. The guide names a read by its key, as in `GetEntityByUuid`.
- Effect: The callers see the same rows. Only four repositories have `WithTx`, as before (ADR-024).

## ADR-180: The enums of infra and the menu have no value maps

- Date: 2026-12-14
- Status: accepted
- Scope: `infra/login_item_client.go`, `infra/linear_client.go`, `menubar/bridge_menu_titles.go`.
- Decision: `LoginItemStatusEnum`, `LinearAgentActivityTypeEnum` and `WebhookRelayStateEnum` keep only their constants. They get no value map, no display map, no `String` and no parse methods.
- Why: The guide asks for these parts for the enums of model fields. These enums are not model fields, and no transport parses them. A part with no caller would be dead code.
- Effect: An enum gets these parts when a caller needs them.

## ADR-181: The code checks each error, and records each error that it skips

- Date: 2026-12-14
- Status: accepted
- Scope: `infra/bridge_settings_client.go`, `infra/login_item_client_linux.go`, `infra/agent_cli_client.go`, `commands/uninstall/uninstall_command.go`, `services/github_app_setup/`, `services/settings_transfer/`, `services/webhook_relay/`.
- Decision: The settings client returns the error of `os.Setenv`, wrapped. Each service returns the error of `SetProcessSetting` as an internal error, as the agent run service does.
- Why: The other setters of the settings client and the agent run service return their errors. A skipped error must be a visible choice.
- Effect: The Linux login item client returns the error of `os.UserHomeDir`. The uninstall command returns a read error other than `io.EOF`. The agent client skips an error line whose message is not a JSON string. It keeps the last error message, as for the other unreadable lines. The normal paths do not change. An input that ends without a line break still gives its answer to the uninstall command. Without a home folder, "Open at Login" on Linux now fails with an error. Before, it wrote a relative icon path. `os.Hostname` still gives the fallback computer name on an error (ADR-134).

## ADR-182: Fakes sit beside their components, and test names start with the operation

- Date: 2026-12-14
- Status: accepted
- Scope: `infra/infratest/`, `services/agent_run/agent_runtest/`, `services/github_webhook/github_webhooktest/`, `services/linear_webhook/linear_webhooktest/`, `services/webhook_relay/webhook_relaytest/`, `tests/infrastructure/` and the test files.
- Decision: Each fake of a dependency interface is in `<package>/<package>test/<component>.go`. A test name starts with the operation that it checks.
- Why: Guide 09.01 puts each fake in a child package beside its component. Guide 09.02 names a test `Test<Operation>_<Result>_When<Condition>`. Guide 09.02 also asks for bounded waits, not sleeps.
- Effect:
  - A fake file holds one interface.
  - `infra/infratest/` holds the fakes of the infra clients and of the outbox.
  - `services/agent_run/agent_runtest/` holds `FakeAgentRunService`.
  - `services/linear_webhook/linear_webhooktest/` holds `FakeLinearWebhookService`.
  - `services/webhook_relay/webhook_relaytest/` holds `FakeWebhookRelayService`.
  - `tests/infrastructure/` keeps only the shared setup.
  - There is one `FakeGithubAppClient`. It replaces the two fakes of the agent run and relay tests.
  - A test name starts with the operation, for example `TestRunAgent_` or `TestOpenWithPassword_`.
  - A middleware test starts with `TestCheck`, for example `TestCheckRelayMessageOrigin_`.
  - A test that proves that nothing more happens uses `require.Never`, not `time.Sleep`.
  - The tests can import one fake from many packages.
  - The fakes are Go files with no build tag, so `go build ./...` compiles them. The program does not import them.
  - The pull request comment tests wait for the same time as before.

## ADR-183: Names write each initialism as a word, and a UUID value ends in Uuid

- Date: 2026-12-14
- Status: accepted
- Scope: All Go code.
- Decision: A name writes an initialism as a word, such as `Url`, `Cli`, `Api`, `Jwt`, `Json` and `Sqlite`. A name of a value that holds a UUID ends in `Uuid`.
- Why: Guide 01.02 spells `Uuid` and `SmtpClient`. One word must have one spelling in the whole repo. An enum type ends in `Enum`, as guide 05.02 asks.
- Effect:
  - `AgentCLIClient` is now `AgentCliClient`, and `doJSON` is now `doJson`.
  - The computer ID is now `ComputerUuid`, and a relay computer has the field `Uuid`.
  - The JSON keys, the setting names, the header names and the C code do not change.
  - `UnmarshalJSON` keeps its name, because the Go standard library sets it.
  - `filePanelKindEnum` replaces `filePanelKind`.
  - `GithubAppNotInstalledErrMessageFormat` keeps its name. It is a format with a verb, so it ends in `ErrMessageFormat`.
  - The field `Err` of `GithubAppSetupOutput` is now `SetupError`.
  - The comments say "person", not "user".

## ADR-184: A comment has one sentence, and the record holds the reasons

- Date: 2026-12-14
- Status: accepted
- Scope: All Go code.
- Decision: A code comment has one short sentence. The reason for a rule goes into this record, not into the comment.
- Why: Guide 01.03 asks for one short sentence. The coding skill asks for the purpose in a comment, and the reason in the record.
- Effect: These reasons came out of the comments:
  - The git settings of a run clear the other credential helpers, such as the keychain.
  - The `gh` hosts file is replaced with a rename. So `gh` never reads a half-written file.
  - GitHub accepts an app JWT for at most 10 minutes.
  - The start time of an app JWT lies in the past, because the clocks can differ.
  - 256 is a multiple of the 32 alphabet characters. So each character of a seal password is equally likely.
  - A relay connection that worked for a while resets the reconnect wait. So a short outage reconnects quickly.
  - `sentenceCase` exists, because Go error texts start in lowercase. A dialog shows them as sentences.
  - `answerMenuClicks` runs each answer in its own goroutine. So the click channel stays read while a dialog is open.
  - `failContextHandoff` puts the full CLI session back. The fresh session may have replaced it.
  - The GitHub App setup sets the process setting of the webhook secret. So the next setup in the same run makes no second secret.
  - The relay setup sets the process setting of the Cloudflare token. So the token works in this run, until the next start.
  - `LinearReadClient` is one of the agent clients, because Linear reads do not depend on the agent.
  - The token permissions leave out "Metadata: Read", because each GitHub App has it.
  - A handoff is used once. So a later delegation or session does not get an old handoff.
  - The uninstall keeps a path outside the home folder. A Fidi path is always inside it, so another path is a wrong setting.
  - A Worker with the migration tag has the Durable Object class already.
  - A branch in a worktree changes only in that worktree.
  - The relay refuses a second computer with the same name.
  - The project command output shows the cause. So the error only makes the command fail.
  - Each test of the uninstall and of the relay setup gets its own home folder. The uninstall deletes the data folder, and the setup saves the token there.
  - The person can change the name of a new GitHub App on the GitHub page.
  - `runAgent` posts the stop reply of a stopped run after the agent has stopped.

## ADR-185: A helper takes few parameters, and a long operation splits at its stages

- Date: 2026-12-14
- Status: accepted
- Scope: `infra/github_app_client.go`, `infra/agent_cli_client.go`, `services/agent_run/`, `services/linear_webhook/`, `commands/project/`.
- Decision: A helper takes at most 4 parameters. A long operation calls one function for each stage that has a name in the domain.
- Why: Guide 01.04 limits a helper to 3 or 4 parameters. Guide 01.04 also says that a shorter caller alone does not justify a split. So a split follows a real stage.
- Effect:
  - `doJson` takes a `githubApiRequest` with the method, the path, the bearer token and the body.
  - `postAgentActivityOrLogFailure` of the run service takes the agent kind and the Linear session UUID, not the full run input.
  - `RunProjectCommand` calls one method for each subcommand: `addProject`, `connectProject`, `listProjects` and `removeProject`.
  - `RunAgent` calls `newAgentCommand` to build the CLI command, and `readAgentOutput` to read the output lines.
  - `RegisterAgentSession` calls `findProjectOfNewIssue` for a new issue.
  - `runAgent` calls `waitForUsageLimitResetTime` before the run, and `finishAgentRun` after a successful run.
  - The behavior does not change.

## ADR-186: Data types come before the main type, test helpers come after the tests, and long calls wrap

- Date: 2026-12-14
- Status: accepted
- Scope: All Go code, and `Makefile`.
- Decision: A file puts its plain data types before its main type, and its free functions after all methods. A call with more than 3 arguments that passes 100 columns has one argument on each line.
- Why: The coding skill orders a file as constants, variables, types with their methods, and then functions. Guide 01.03 leaves the wrap of a call to judgment, so the skill rule applies. Guide 02.04 asks for a `reset-migration` target.
- Effect:
  - The request and response types of a client come before the client type.
  - A test file puts its types first, then the `Test` functions, then its helpers.
  - A function signature over 200 characters has one parameter on each line.
  - The enum files keep the enum type before its constants, as guide 05.02 shows.
  - `make reset-migration` lists the migration versions and asks for a version. It refuses a version that is not a number.
  - The target sets the version in `schema_migrations` of the SQLite file, and clears the dirty flag. It does not run the down migrations.
  - The target uses `DATABASE_PATH`, or `bridge.db` in the data folder.

## ADR-187: A merged pull request stops the work, moves the issue to Done and deletes the worktree

- Date: 2026-12-18
- Status: accepted
- Scope: `controllers/github_webhook/`, `services/github_webhook/`, `services/agent_run/`, `infra/linear_client.go`, `infra/linear_client_registry.go`, `repos/issue/`.
- Decision: A `pull_request` webhook with the action `closed` and `merged` true finishes the issue of the pull request. The bridge does the steps in this order:
  1. It stops all runs of the issue, and waits until the active run ends.
  2. It moves the Linear issue to the first `completed` state of its team, by position.
  3. It removes the worktree and deletes the local branch of the issue.
  4. It clears `worktree_path` and `branch_name` of the issue.
  5. It posts a last `response` activity in the main agent session.
- Why: The owner wants a merged pull request to end the work on the issue, with the issue Done and the worktree deleted.
- Effect:
  - A closed pull request without a merge stays ignored.
  - A computer without the pull request row logs the merge and does nothing. ADR-142 sends the webhook to each computer.
  - An issue without a main agent session logs the merge and does nothing.
  - The first failed step stops the operation. The service returns a business error, and the request logging middleware logs the cause.
  - A failed Linear, git or reply step has the category `MERGED_PULL_REQUEST_FINISH_FAILED`.
  - The steps depend on each other, so ADR-162 does not apply. The worktree must not be in use, and the reply says that the issue is Done.
  - The bridge stores the delivery after the last step. So a failed merge gets 500, and the relay sends it again at the next connection.
  - Each step is safe to repeat. A missing worktree folder is no error, and the bridge deletes the branch only when it exists.
  - `StopIssueAgentRuns` of the run service stops the runs of an issue for all its sessions. `HandOverIssue` uses the same code.
  - `StopIssueAgentRuns` waits at most 30 seconds. A CLI stop takes up to 10 seconds, and the Linear reply takes up to 10 seconds. The relay closes a silent connection after 60 seconds.
  - The bridge keeps the pull request row. A later comment on the merged pull request starts a run again.

## ADR-188: A new pull request moves the issue to In Review

- Date: 2026-12-18
- Status: accepted
- Scope: `services/github_webhook/`, `infra/linear_client.go`, `infra/linear_client_registry.go`.
- Decision: After the bridge registers a new pull request, it moves the Linear issue to the "In Review" state of its team. The bridge finds the state by its name. The case of the letters does not matter.
- Why: The owner wants the Linear issue to show "In Review" while its pull request waits for a review. Linear has no state type for a review, so the bridge matches the name. A failed move must not lose the pull request registration, because the comment routing needs it.
- Effect:
  - The bridge moves the issue as the Linear app of the agent of the main agent session.
  - An issue without a main agent session keeps its state. The bridge logs a warning.
  - A team without an "In Review" state keeps the issue state. The bridge logs a warning.
  - When several states have the name, the bridge uses the first state by position.
  - A failed move does not fail the registration. The bridge logs the error with its cause.
  - The registration keeps its own error behavior.
  - The bridge stores the delivery before the move. So the relay does not send the webhook again after a failed move.
  - `MoveIssueToNamedState` and `MoveIssueToCompletedState` use the same code. It reads all states of the team and picks the matching state with the lowest position. Then it runs `issueUpdate`.

## ADR-189: An agent run waits while open Linear issues block its issue

- Date: 2026-12-19
- Status: accepted
- Scope: `controllers/linear_webhook/`, `services/linear_webhook/`, `services/agent_run/`, `repos/pending_agent_run/`, `models/pending_agent_run/`, `migrations/`, `infra/linear_client.go`, `infra/linear_client_registry.go`, `relay/src/webhook_relay.js`.
- Decision: Before the first run of a new agent session, the bridge reads the blocking issues of the issue from Linear. When a blocking issue is open, the run waits. The run starts when all blocking issues are completed or canceled.
- Why: An agent must not work on an issue before the issues that block it are done. Its work can depend on their work. The relay sends finished-issue webhooks to every computer. A blocking issue can belong to a project on another computer. A canceled blocking issue counts as done, because no work will come from it.
- Effect:
  - The bridge reads the inverse relations of type "blocks" of the issue. The source issue of each relation is a blocking issue.
  - A blocking issue is open until its state type is `completed` or `canceled`.
  - A waiting run is a row in `pending_agent_runs` with `blocked_by_issues` set. It is not in the memory queue.
  - At startup, the bridge does not start a waiting run. It changes the startup of ADR-035.
  - The bridge posts one `thought` activity with the open blocking issues. A `thought` does not end the agent session.
  - A failed read of the blocking issues fails the new session. The bridge stores nothing.
  - A message in a waiting session makes the bridge read the blocking issues again. When one is open, the bridge answers with the open blocking issues. It does not keep the message.
  - When no blocking issue is open, the waiting run starts. The message then waits behind it.
  - A stop of the session, a merge and a handover delete the waiting runs.
  - The relay sends an Issue webhook to every computer when the issue moves to a completed or canceled state. It replaces the recipients of such a webhook in the Decision of ADR-148. The relay still checks the Computer label.
  - The bridge then checks all waiting runs, and starts each run that no open issue blocks.
  - When the finished issue has a waiting run itself, the bridge deletes that run. It does not start work on a finished issue.
  - A failed check of one run does not stop the other runs. The bridge logs the error with its cause.
  - The bridge stores the delivery after it checks all runs.

## ADR-190: The bridge does not use a branch that another worktree has checked out

- Date: 2026-12-20
- Status: accepted
- Scope: `services/agent_run/`, `infra/git_client.go`.
- Decision: Before the bridge makes a worktree for an existing branch, it asks git which worktree has the branch checked out. When another folder has it, the run fails with a message that names the branch and the folder.
- Why: Git lets only one worktree check out a branch. The other folder can hold the work of a person that is not pushed. So the bridge does not take that folder over. The person frees the branch, and then writes to the agent again.
- Effect:
  - The Linear session shows the branch, the folder and the next step, in place of the raw git error.
  - The bridge never changes the other folder.
  - A new branch, or a branch that no worktree has, works as before.

## ADR-191: A run at its usage limit compares the clock with the reset time each minute

- Date: 2026-12-21
- Status: accepted
- Scope: `services/agent_run/`.
- Decision: A run that waits for its usage limit compares the clock with the reset time at least once a minute. The run starts at the first check after the reset time.
- Why: The reset time is a clock time. A Go timer counts only the time when the computer is awake. A laptop sleeps, so a timer can run out hours after the reset time.
- Effect:
  - After a computer wakes up, a waiting run starts within one minute when its reset time has passed.
  - The reset time has no monotonic clock reading. So the menu and the wait both compare it with the clock time.
  - This changes the wait of ADR-074.

## ADR-192: The token renewal of a run compares the clock with the renewal time each minute

- Date: 2026-12-22
- Status: accepted
- Scope: `services/agent_run/agent_github_login.go`.
- Decision: A run compares the clock with the renewal time of its GitHub token at least once a minute. It renews the token at the first check after the renewal time.
- Why: GitHub sets the expiry of a token as a clock time. A Go timer counts only the time when the computer is awake. After a laptop sleeps, the token can expire before the timer runs out, and then the agent cannot push.
- Effect:
  - After a computer wakes up, the run renews an expired token within one minute.
  - The retry time after a failed renewal has no monotonic clock reading, so the check compares it with the clock time.
  - This changes how the renewal of ADR-030 waits. The margin of 15 minutes and the retry after 1 minute stay the same.

## ADR-193: A mentioned agent becomes the delegate of an issue that has no owner

- Date: 2026-12-28
- Status: accepted
- Scope: `services/linear_webhook/`, `infra/linear_client.go`.
- Decision: When the bridge accepts a new agent session, it reads the assignee and the delegate of the issue. When both are empty, it makes the app of the agent the delegate.
- Why: A mention starts the work, but Linear does not set a delegate. The issue then looks as if nobody works on it. Linear holds an agent app in the delegate field, and keeps the assignee field for people.
- Effect:
  - The bridge does not change an issue that has an assignee or a delegate.
  - An issue that waits for its blocking issues also gets the delegate.
  - Linear does not start a second agent session when an app delegates an issue to itself.
  - The delegation comes after the start of the run, so it does not delay the run. When it fails, the bridge logs the error, and the run continues.

## ADR-194: An assignment to an agent that already works on the issue starts no run

- Date: 2026-12-28
- Status: accepted
- Scope: `controllers/linear_webhook/`, `services/linear_webhook/`, `services/agent_run/`.
- Decision: The bridge starts no run for a new agent session when all these conditions are true:
  - The session comes from an assignment.
  - The main session of the issue belongs to the same agent.
  - A run of that agent works or waits on the issue.
- Why: Linear creates a new session for each assignment. Such a session has no new instructions, so a second run does the same work again and uses the subscription of the person.
- Effect:
  - The bridge answers in the new session that the work continues in the other session. It does not store the new session.
  - The first session stays the main session, so pull request comments still go to it.
  - A run waits when it is in the queue, when its usage limit is reached, or when open issues block its issue.
  - Linear attaches a comment to a session that a mention starts. The bridge treats a session without a comment as an assignment.
  - A mention still starts a run, because its comment can hold new instructions.
  - When the other agent took over the issue, the waiting run of the first agent does not continue. So an assignment to the first agent then starts a run.
  - When a person writes in the new session, the bridge registers the session and starts a run with the message.
  - This changes ADR-026, in which each new session became the main session and started a run.

## ADR-195: The menu shows the project of each run and the period of each usage limit

- Date: 2026-12-29
- Status: accepted
- Scope: `menubar/`, `services/agent_run/`, `infra/agent_cli_client.go`.
- Decision: The menu shows the project name of each run. It also shows whether a usage limit is the 5-hour limit or the weekly limit.
- Why: An issue identifier does not tell which project the run belongs to. A usage number without its period does not tell the person how long a full limit lasts.
- Effect:
  - The menu still shows one usage for each agent, from its fullest window. This adds to ADR-042.
  - Claude reports the name of each window. A name that starts with `seven_day` is a weekly limit, also when it applies to one model.
  - Codex reports the length of each window in minutes.
  - When the period is not known, the menu shows only the word "usage".
  - The bridge does not store the period. After a restart, a run that waits for a usage limit shows no period.

## ADR-196: The other agent takes over an issue from an agent that waits for its usage limit

- Date: 2027-01-01
- Status: accepted
- Scope: `services/agent_run/`, `repos/pending_agent_run/`.
- Decision: A run that waits for a usage limit ends when the other agent takes over its issue. The other agent takes over when its session is the main session and its run is in the queue.
- Why: The person delegates the issue so that the work continues before the limit resets. A waiting agent does not use the worktree, so the other agent can start safely.
- Effect:
  - The other agent starts at once. An agent that works still keeps the worktree until its run ends or reaches its limit.
  - The queued runs of the first agent on the issue end too.
  - The bridge adds the unfinished messages of the first agent to the prompt of the other agent. Without them, the other agent knows only the issue.
  - When the run of the other agent is blocked by issues, the first agent waits until its limit resets. Then it ends, and the blocked run gets the messages.
  - At a start, the bridge builds the complete queue of each issue before a run starts. So a takeover from before the restart also works.
  - A message in a session that is not the main session does not take over the issue. It waits in the queue.
  - This changes ADR-038 and ADR-074, in which the waiting run ended only after the reset.

## ADR-197: A new message retries a run that waits for its usage limit

- Date: 2027-01-01
- Status: accepted
- Scope: `services/agent_run/`, `services/linear_webhook/`.
- Decision: A run that waits for its usage limit tries again at once when its agent gets a new message on the issue. An assignment of the issue to the same agent does the same.
- Why: The person can switch the account of the agent, and the limit then no longer applies. The bridge cannot see this switch. A new message shows that the person wants the work to continue now.
- Effect:
  - The waiting run continues its CLI session first. The new message runs after it.
  - When the limit still applies, the run waits again, and the bridge posts the new reset time. One message causes one retry.
  - Pull request comments are messages too, so they also cause a retry.
  - An assignment starts no second run. The bridge answers in the new session that the agent tries again in its other session.
  - A message that came while the agent worked causes no retry.
  - This changes ADR-074, in which new messages waited until the reset. It also changes the reply of ADR-194 for a run that waits for its usage limit.

## ADR-198: An agent stops before its usage limit and uses the rest for a handoff

- Date: 2027-01-01
- Status: accepted
- Scope: `infra/agent_cli_client.go`, `services/agent_run/`.
- Decision: An agent stops at 95% of its 5-hour limit or at 99% of its weekly limit, also in the middle of a run. It then writes a handoff, and continues its work only after the reset.
- Why: At the limit, the CLI refuses every request, so the agent cannot write a handoff there. The last part of the usage is kept for the handoff. 5% of a week is many hours of work, so the weekly stop is later.
- Effect:
  - The bridge reads the usage while the agent works. Claude reports it in its output. Codex writes it to its session log, and the bridge reads the new lines of this log after each output line.
  - When both windows are at their stop, the agent waits for the later reset.
  - A new run of an agent at its stop waits for the reset before it starts. A new message retries it, as in ADR-197. A retry also lets the other new runs of the agent start, until the next usage report.
  - One run writes one handoff for each limit period. A retry that is still at the stop writes no second handoff.
  - An agent that finishes its work at the stop also writes the handoff. A full context then waits for the next run.
  - When the usage jumps to 100% between two reports, the agent cannot write a handoff. The other agent then still gets the unfinished messages of ADR-196.
  - When the other agent takes over, the bridge adds a handoff that its prompt does not hold yet.
  - The bridge keeps the last usage in memory. After a restart, the first run of an agent starts, and stops at its first usage report.
  - A limit with an unknown period has no stop, so the agent works until that limit.
  - This changes ADR-038, in which the agent wrote the handoff only after a run ended.
