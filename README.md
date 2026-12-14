<p align="center">
  <img src="assets/fidi-app-icon.svg" width="128" alt="Fidi icon: a runner with a crested helmet">
</p>

<h1 align="center">Fidi</h1>

<p align="center">
  <b>Delegate Linear issues to Claude Code and Codex. They work on your computer, and answer in Linear and GitHub.</b>
</p>

<p align="center">
  <a href="https://github.com/davidh16/fidi/releases/latest"><img src="https://img.shields.io/github/v/release/davidh16/fidi" alt="Latest release"></a>
  <img src="https://img.shields.io/badge/macOS-13%2B-black?logo=apple" alt="macOS 13 or later">
  <img src="https://img.shields.io/badge/Linux-GNOME-black?logo=linux&logoColor=white" alt="Linux with GNOME">
  <a href="LICENSE"><img src="https://img.shields.io/github/license/davidh16/fidi" alt="MIT License"></a>
</p>

Fidi is a menu bar app for macOS and a tray app for Linux. You assign or mention an agent on a Linear issue, as you do with a teammate. Fidi runs the agent on your computer, with your repositories, your tools and your agent subscriptions.

- **The agent works like a teammate.** It writes the code, pushes a branch and opens a pull request under its own name. It reports its steps and its questions in Linear.
- **The conversation stays in one session.** Your replies in Linear and your review comments on the pull request go back to the same agent session. The agent remembers what it did.
- **Long work does not break.** When the context of the agent gets full, or its usage limit gets near, the agent writes a handoff and continues. After a restart of your computer, Fidi continues the unfinished runs.
- **Your computer stays closed.** Fidi has no public address and no open port. A small relay in your own Cloudflare account keeps the webhooks until Fidi collects them.

The name comes from Pheidippides, the runner who carried the message from Marathon to Athens.

## How it works

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/fidi-flow-dark.svg">
    <img src="docs/images/fidi-flow-light.svg" width="480" alt="Linear and GitHub send webhooks to the relay in Cloudflare. Fidi on your computer collects them over an outgoing WebSocket, starts the agent CLI in the git worktree of the issue, and sends the steps and answers to Linear. The agent pushes and opens the pull request on GitHub.">
  </picture>
</p>

1. Linear and GitHub send webhooks to the relay. The relay is a Cloudflare Worker in your own account, on the free plan. It keeps each webhook until Fidi collects it.
2. Fidi connects to the relay over an outgoing WebSocket. Your computer needs no public address and no open port. When your computer sleeps, the webhooks wait in the relay.
3. Fidi starts the CLI of the agent in the git worktree of the issue. Each issue has its own worktree and its own branch, so agents on different issues do not interfere.
4. Fidi sends each step of the agent to Linear: the commands, the file edits and the thoughts. The final message of the agent becomes its answer in Linear.
5. The agent pushes its branch and opens the pull request on GitHub. Each agent has its own GitHub App and its own Linear app, so its commits, pull requests and answers show under its own name.

### The life of an issue

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/fidi-issue-life-dark.svg">
    <img src="docs/images/fidi-issue-life-light.svg" width="480" alt="The life of an issue: you assign the issue, Fidi starts the agent, Linear shows the steps, the agent opens a pull request. Then you comment on the pull request, Fidi collects the comments, and the agent continues the same CLI session.">
  </picture>
</p>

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

The agents run with no permission checks. An agent can do on your computer what you can do. Use Fidi only with repositories and people that you trust.

Fidi sends a pull request comment to an agent only when the comment comes from an allowed GitHub login. Keep this list short.

## Requirements

- macOS 13 or later, on Apple Silicon or Intel. Or Linux with GNOME, for example Ubuntu 24.04 or later, on Intel/AMD or ARM. See [Linux](#linux).
- `git` and the GitHub CLI `gh`.
- The CLI of each agent that you use: `claude` for Claude Code, `codex` for Codex. Log in to each CLI first.
- A Linear workspace in which you are an admin.
- A free Cloudflare account.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/davidh16/fidi/main/scripts/install.sh | bash
```

The same command works on macOS and on Linux. The script downloads the latest release and checks its checksum. On macOS, it puts `Fidi.app` in `~/Applications` and opens it. The helmet icon shows in the menu bar.

Run the same command again to update Fidi. Runs that did not finish continue after the update.

Apple did not notarize the app. When you download `Fidi.zip` from a browser, macOS blocks the app. Then allow it in System Settings > Privacy & Security. The curl install does not have this problem.

### Linux

The dialogs use the GTK 4, libadwaita and json-glib libraries of the system. Ubuntu with GNOME has them already. When one is missing, the script stops and shows the command that installs it. On Ubuntu or Debian:

```sh
sudo apt install libgtk-4-1 libadwaita-1-0 libjson-glib-1.0-0
```

The script puts the program in `~/.local/bin/fidi`, adds Fidi to the app grid, and starts it. The white helmet shows in the top bar.

On GNOME, the tray icon needs the AppIndicator extension. Ubuntu has it already. On other distributions, install the extension "AppIndicator and KStatusNotifierItem Support".

Fidi needs a graphical desktop. On a server with no desktop, the menu and the dialogs do not show.

## Set up

Do the setup from the menu bar, in this order. Each step opens a dialog that tells you what to do.

1. **Setup > Set up webhook relay…** Fidi opens Cloudflare with the necessary permissions filled in. Create the token and paste it. Fidi then deploys the relay Worker by itself.
2. **Setup > Set up Linear app for claude…** (and for codex). Fidi opens Linear, and puts the webhook URL on the clipboard. In the webhook settings, select “Agent session events” and “Issues”. Create the app, and paste the client ID and the two secrets.
3. **Setup > Set up GitHub app for claude…** (and for codex). Fidi opens GitHub with the settings of the app filled in. Create the app, then install it on your repositories.
4. **Setup > Allowed GitHub logins…** Enter the GitHub usernames whose pull request comments reach the agents, for example `your-login, teammate`.
5. **Projects > Add project…** Link a Linear project to a clone of its repository on this computer. The GitHub apps of the agents must be installed on the repository. If they are not, Fidi shows their install pages.
6. Optional: **Setup > Context handoff limit for claude…** (and for codex). The default is 250000 tokens. Use a lower limit, such as 150000, for a model with a context window of 200000 tokens.

**Setup > Show setup details…** shows the relay addresses and the apps that are set up.

To start Fidi at each login, choose **Open at Login** in the menu.

### Another computer

You do the setup above only on the first computer. To add a second computer, copy the settings to it:

1. On the first computer, choose **Setup > Export settings…**, and choose a file. Fidi makes a password for the file and shows it once. Copy the password.
2. Copy the file to the second computer. The file holds all the secrets of Fidi, so copy it only to your own computers. Send the password by another way.
3. Install Fidi on the second computer. Choose **Setup > Import settings…**, then the file, and paste the password. Fidi restarts.
4. On the second computer, add its projects with **Projects > Add project…**.

The file holds the Linear apps, the GitHub apps and their keys, the relay, the Cloudflare token, the allowed GitHub logins and the context handoff limits. It does not hold the projects, the issues or the name of the computer.

The import gives the computer a new computer ID. So a computer that you removed from the relay can join it again with an import.

From a terminal, run `fidi settings export <file>` and `fidi settings import <file>`. The export prints the password. Stop Fidi before an import.

## Use

- **Start work:** assign a Linear issue to an agent, or mention the agent in a comment.
- **Answer a question:** reply in the agent session in Linear.
- **Review:** comment on the pull request.
- **Stop:** stop the agent session in Linear.
- **Move to another computer:** set the Computer label of the issue to that computer. The agent on the old computer pushes its work and writes a handoff. The agent on the new computer continues from it.

The menu shows:

- the state of the relay;
- each run that works or waits, with its issue and its agent;
- the last usage of each agent subscription;
- the projects, and the Setup items.

Click a project to see it, or to remove it. The project shows which GitHub apps are installed on its repository, and installs a missing app. A project with ⚠ has no GitHub webhook yet, so pull request comments do not reach the agents. Click it, install the GitHub apps, and click **Finish Setup**. In a terminal, `fidi project connect --github-repository <owner/name>` does the same.

The number next to the helmet is the number of active runs.

## Files

| What | macOS | Linux |
| --- | --- | --- |
| App | `~/Applications/Fidi.app` | `~/.local/bin/fidi`, and `~/.local/share/applications/fidi.desktop` |
| Data, settings and worktrees | `~/Library/Application Support/fidi` | `~/.config/fidi` |
| Log | `~/Library/Logs/fidi.log` | `~/.local/state/fidi/fidi.log` |

Fidi saves the settings from the menu in `settings.env` in the data folder. A `.env` file in the same folder overrides them.

## Uninstall

Choose **Setup > Uninstall Fidi…** in the menu. On Linux, you can also right-click Fidi in the app menu, and choose **Uninstall Fidi**.

From a terminal, run `fidi uninstall`. On macOS, the command is `~/Applications/Fidi.app/Contents/MacOS/fidi uninstall`. From a clone of the repository, `make uninstall-app` runs it.

The uninstall does these steps:

1. It removes this computer from the relay.
2. If no other computer uses the relay, it asks what to do with the relay. You can keep it, delete it, or delete it with the GitHub webhooks and the Linear labels.
3. It stops Fidi and its agent runs.
4. It deletes the app, the logs and the data folder. The data folder holds the settings, the secrets, the database and the worktrees.

The work that the agents did not push is lost. Your project repositories, the Claude and Codex logins, and the GitHub and Linear apps stay.

## Develop

You need Go 1.26. On macOS, you also need the Xcode command line tools. On Linux, you also need gcc and the headers of GTK 4, libadwaita and json-glib:

```sh
sudo apt install build-essential pkg-config libgtk-4-dev libadwaita-1-dev libjson-glib-dev
```

```sh
make install-app      # build Fidi from this clone, install it and open it
make test             # unit tests
make test-integration # integration tests
```

`scripts/build_app.sh <version> <app path>` builds a universal `Fidi.app` for Apple Silicon and Intel. `scripts/build_linux_package.sh <folder>` builds the Linux package for the architecture of the machine.

To release, push a tag such as `v0.2.0`. The GitHub Action runs the tests on macOS and Linux, builds the app and the Linux packages, and publishes a GitHub Release. The install script always takes the latest release.

`docs/adr.md` records each decision and its reason.

## Status

Fidi runs on macOS and on Linux.

## License

Fidi uses the MIT License. See [LICENSE](LICENSE).
