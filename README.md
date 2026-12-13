<p align="center">
  <img src="assets/fidi-app-icon.svg" width="128" alt="Fidi icon: a runner with a crested helmet">
</p>

<h1 align="center">Fidi</h1>

<p align="center">
  <b>Delegate Linear issues to Claude Code and Codex. They work on your Mac, and answer in Linear and GitHub.</b>
</p>

<p align="center">
  <a href="https://github.com/davidh16/fidi/releases/latest"><img src="https://img.shields.io/github/v/release/davidh16/fidi" alt="Latest release"></a>
  <img src="https://img.shields.io/badge/macOS-13%2B-black?logo=apple" alt="macOS 13 or later">
  <a href="LICENSE"><img src="https://img.shields.io/github/license/davidh16/fidi" alt="MIT License"></a>
</p>

Fidi is a menu bar app for macOS. You assign or mention an agent on a Linear issue, as you do with a teammate. Fidi runs the agent on your Mac, with your repositories, your tools and your agent subscriptions.

- **The agent works like a teammate.** It writes the code, pushes a branch and opens a pull request under its own name. It reports its steps and its questions in Linear.
- **The conversation stays in one session.** Your replies in Linear and your review comments on the pull request go back to the same agent session. The agent remembers what it did.
- **Long work does not break.** When the context of the agent gets full, or its usage limit gets near, the agent writes a handoff and continues. After a restart of your Mac, Fidi continues the unfinished runs.
- **Your Mac stays closed.** Fidi has no public address and no open port. A small relay in your own Cloudflare account keeps the webhooks until Fidi collects them.

The name comes from Pheidippides, the runner who carried the message from Marathon to Athens.

## How it works

```mermaid
flowchart LR
    subgraph internet["Internet"]
        linear["Linear"]
        github["GitHub"]
        relay["Relay Worker<br/>in your Cloudflare account"]
    end

    subgraph mac["Your Mac"]
        fidi["Fidi<br/>menu bar app"]
        agent["Agent CLI<br/>claude or codex"]
        worktree[("Git worktree<br/>one for each issue")]
    end

    linear -->|"agent session webhooks"| relay
    github -->|"pull request comment webhooks"| relay
    fidi -->|"outgoing WebSocket<br/>collects the webhooks"| relay
    fidi -->|"starts or continues"| agent
    agent -->|"edits and commits"| worktree
    agent -->|"pushes and opens<br/>the pull request"| github
    fidi -->|"steps, questions<br/>and answers"| linear
```

1. Linear and GitHub send webhooks to the relay. The relay is a Cloudflare Worker in your own account, on the free plan. It keeps each webhook until Fidi collects it.
2. Fidi connects to the relay over an outgoing WebSocket. Your Mac needs no public address and no open port. When your Mac sleeps, the webhooks wait in the relay.
3. Fidi starts the CLI of the agent in the git worktree of the issue. Each issue has its own worktree and its own branch, so agents on different issues do not interfere.
4. Fidi sends each step of the agent to Linear: the commands, the file edits and the thoughts. The final message of the agent becomes its answer in Linear.
5. Each agent has its own Linear app and its own GitHub App. Its answers, commits and pull requests show under its own name.

### The life of an issue

```mermaid
sequenceDiagram
    actor you as You
    participant linear as Linear
    participant fidi as Fidi
    participant agent as Agent CLI
    participant github as GitHub

    you->>linear: Assign the issue to claude
    linear->>fidi: New agent session (through the relay)
    fidi->>agent: Start a CLI session in the worktree of the issue
    loop While the agent works
        agent-->>fidi: Next step
        fidi-->>linear: Step as an action or a thought
    end
    agent->>github: Push the branch, open the pull request
    agent-->>fidi: Final message
    fidi->>linear: Answer with the link of the pull request

    you->>github: Review comments on the pull request
    github->>fidi: Comment webhooks (through the relay)
    Note over fidi: Waits 10 seconds for more comments
    fidi->>agent: Continue the same CLI session with all the comments
    agent->>github: Push the fixes
    fidi->>linear: Answer in the same agent session
```

## How agents keep their work

An agent keeps one CLI session for each issue. Fidi continues that session for every new message, so the agent keeps what it knows about the issue.

- **Replies in Linear:** a reply in the agent session continues its CLI session. A new mention of the same agent on the issue also continues it.
- **Pull request comments:** comments, review comments and reviews go to the newest agent session of the issue. Fidi waits 10 seconds after the last comment, and then sends all of them to the agent together. So the agent sees the whole review before it starts.
- **Questions:** when the issue is not clear, the agent asks in Linear and stops. Your answer continues the same session.
- **One run at a time:** each issue has at most one run. A new message waits until the current run ends. Linear shows that it waits.

### Handoffs

A handoff is a document that the agent writes about its work: the goal, what is done, what is open, the decisions and the important files. Fidi uses a handoff in two cases.

- **Full context:** after each run, Fidi reads the context size of the CLI session. When it reaches the context handoff limit of the agent, the agent writes a handoff. Then Fidi starts a fresh CLI session from the handoff, and the work continues there. The Linear agent session stays the same. Set the limit with **Setup > Context handoff limit for claude…** (and for codex).
- **Usage limit:** when a run ends at 95% or more of the subscription usage of the agent, the agent writes a handoff, and Fidi posts it in Linear. Then you can delegate the issue to the other agent, and it starts from the handoff.

### Usage limits, restarts and stops

- **At the usage limit:** when a run stops at the usage limit, Fidi posts the reset time in Linear. One minute after the reset, the agent continues by itself. If you delegated the issue to the other agent in the meantime, the agent does not continue.
- **Restart:** Fidi stores each run until it ends. When Fidi stops, it tells each interrupted agent session in Linear. At the next start, the agents check their worktrees and continue.
- **Stop:** stop the agent session in Linear. Fidi stops the run of that session, and removes its waiting messages. The worktree and the CLI session stay, so a new message continues the work.

## Warning

The agents run with no permission checks. An agent can do on your Mac what you can do. Use Fidi only with repositories and people that you trust.

Fidi sends a pull request comment to an agent only when the comment comes from an allowed GitHub login. Keep this list short.

## Requirements

- macOS 13 or later, on Apple Silicon or Intel.
- `git` and the GitHub CLI `gh`.
- The CLI of each agent that you use: `claude` for Claude Code, `codex` for Codex. Log in to each CLI first.
- A Linear workspace in which you are an admin.
- A free Cloudflare account.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/davidh16/fidi/main/scripts/install.sh | bash
```

The script downloads the latest release and checks its checksum. Then it puts `Fidi.app` in `~/Applications` and opens it. The helmet icon shows in the menu bar.

Run the same command again to update Fidi. Runs that did not finish continue after the update.

Apple did not notarize the app. When you download `Fidi.zip` from a browser, macOS blocks the app. Then allow it in System Settings > Privacy & Security. The curl install does not have this problem.

## Set up

Do the setup from the menu bar, in this order. Each step opens a dialog that tells you what to do.

1. **Setup > Set up webhook relay…** Fidi opens Cloudflare with the necessary permissions filled in. Create the token and paste it. Fidi then deploys the relay Worker by itself.
2. **Setup > Set up Linear app for claude…** (and for codex). Fidi opens Linear, and puts the webhook URL on the clipboard. Create the app, and paste the client ID and the two secrets.
3. **Setup > Set up GitHub app for claude…** (and for codex). Fidi opens GitHub with the settings of the app filled in. Create the app, then install it on your repositories.
4. **Setup > Allowed GitHub logins…** Enter the GitHub usernames whose pull request comments reach the agents, for example `your-login, teammate`.
5. **Projects > Add project…** Link a Linear project to a clone of its repository on this Mac.
6. Optional: **Setup > Context handoff limit for claude…** (and for codex). The default is 250000 tokens. Use a lower limit, such as 150000, for a model with a context window of 200000 tokens.

**Setup > Show setup details…** shows the relay addresses and the apps that are set up.

To start Fidi at each login, choose **Open at Login** in the menu.

## Use

- **Start work:** assign a Linear issue to an agent, or mention the agent in a comment.
- **Answer a question:** reply in the agent session in Linear.
- **Review:** comment on the pull request.
- **Stop:** stop the agent session in Linear.

The menu shows:

- the state of the relay;
- each run that works or waits, with its issue and its agent;
- the last usage of each agent subscription;
- the projects, and the Setup items.

The number next to the helmet is the number of active runs.

## Files

| What | Where |
| --- | --- |
| App | `~/Applications/Fidi.app` |
| Data, settings and worktrees | `~/Library/Application Support/fidi` |
| Log | `~/Library/Logs/fidi.log` |

Fidi saves the settings from the menu in `settings.env` in the data folder. A `.env` file in the same folder overrides them.

## Uninstall

1. Choose **Quit Fidi** in the menu.
2. Delete `~/Applications/Fidi.app`.
3. To delete all the data too, delete `~/Library/Application Support/fidi`.

From a clone of the repository, `make uninstall-app` does steps 1 and 2.

## Develop

You need Go 1.26 and the Xcode command line tools.

```sh
make install-app      # build Fidi.app from this clone and open it
make test             # unit tests
make test-integration # integration tests
```

`scripts/build_app.sh <version> <app path>` builds a universal `Fidi.app` for Apple Silicon and Intel.

To release, push a tag such as `v0.2.0`. The GitHub Action runs the tests, builds the app, and publishes a GitHub Release. The install script always takes the latest release.

`docs/adr.md` records each decision and its reason.

## Status

Fidi runs only on macOS. Linux support is planned in [issue #1](https://github.com/davidh16/fidi/issues/1).

## License

Fidi uses the MIT License. See [LICENSE](LICENSE).
