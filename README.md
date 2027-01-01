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

Fidi is a menu bar app for macOS and a tray app for Linux with GNOME. It runs Claude Code and Codex agents on Linear issues.

You assign a Linear issue to an agent, or you mention the agent, as you do with a teammate. Fidi then runs the agent on your computer. The agent uses your repositories, your tools and your agent subscriptions.

- Each agent has its own Linear app and its own GitHub App. Its answers, commits and pull requests show under its own name.
- Your replies in Linear and your review comments on GitHub go back to the same agent session.
- Your computer needs no public address and no open port.
- Several computers can share one setup. A label in Linear tells which computer works on an issue.

The name comes from Pheidippides, the runner who carried the message from Marathon to Athens.

> [!WARNING]
> The agents run with no permission checks. An agent can do on your computer all that you can do. Use Fidi only with repositories and people that you trust.

## How it works

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/fidi-flow-dark.svg">
    <img src="docs/images/fidi-flow-light.svg" width="480" alt="Linear and GitHub send webhooks to the relay in Cloudflare. Fidi on your computer collects them over an outgoing WebSocket, starts the agent CLI in the git worktree of the issue, and sends the steps and answers to Linear. The agent pushes and opens the pull request on GitHub.">
  </picture>
</p>

1. Linear and GitHub send webhooks to the relay. The relay is a Cloudflare Worker in your own Cloudflare account, on the free plan. It keeps each webhook until Fidi collects it.
2. Fidi connects to the relay over an outgoing WebSocket. When your computer sleeps, the webhooks wait in the relay for up to 7 days.
3. Fidi starts the agent CLI (`claude` or `codex`) in the git worktree of the issue. Each issue has its own worktree and its own branch.
4. Fidi sends each step of the agent to Linear: the commands, the file edits and the thoughts. The last message of the agent becomes its answer in Linear.
5. The agent pushes its branch and opens the pull request on GitHub with its own GitHub App.

### The life of an issue

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/fidi-issue-life-dark.svg">
    <img src="docs/images/fidi-issue-life-light.svg" width="480" alt="The life of an issue: you assign the issue, Fidi starts the agent, Linear shows the steps, the agent opens a pull request. Then you comment on the pull request, Fidi collects the comments, and the agent continues the same CLI session.">
  </picture>
</p>

## Requirements

- macOS 13 or later, on Apple Silicon or Intel.
- Or Linux with GNOME, on Intel/AMD or ARM. The release packages need Ubuntu 24.04 or later, or a system with libraries of the same age.
- `git`, with access to your repositories.
- The GitHub CLI `gh`. Fidi does not need a `gh` login.
- The CLI of each agent that you use: `claude` for Claude Code, `codex` for Codex. Log in to each CLI first.
- A Linear workspace in which you are an admin.
- A GitHub account that can create GitHub Apps and install them on your repositories.
- A free Cloudflare account.

## Install

Run this command on macOS or on Linux:

```sh
curl -fsSL https://raw.githubusercontent.com/davidh16/fidi/main/scripts/install.sh | bash
```

The script downloads the latest release and checks its checksum. Then it stops a running Fidi, installs the new Fidi and starts it. Run the same command again to update Fidi. The runs that did not finish continue after the update.

### macOS

The script puts `Fidi.app` in `~/Applications`. The helmet icon shows in the menu bar. The script warns you when `git`, `gh`, `claude` or `codex` is missing.

Apple did not notarize the app. When you download `Fidi.zip` from a browser, macOS blocks the app. Allow the app in System Settings > Privacy & Security. The install with `curl` does not have this problem.

### Linux

The script puts the program in `~/.local/bin/fidi`. It adds Fidi to the app grid and starts it. The white helmet shows in the top bar.

The dialogs use the GTK 4, libadwaita and json-glib libraries of the system. Ubuntu with GNOME has them. When a library is missing, the script stops and shows this command:

```sh
sudo apt install libgtk-4-1 libadwaita-1-0 libjson-glib-1.0-0
```

On GNOME, the tray icon needs the AppIndicator extension. Ubuntu has it. On other distributions, install the extension "AppIndicator and KStatusNotifierItem Support".

Fidi needs a graphical desktop. On a server with no desktop, the menu and the dialogs do not show.

### From a clone of the repository

Run `make install-app`. It builds Fidi from the clone, installs it in the same place as the release, and starts it. The build needs the tools in [Develop](#develop).

## Set up

Do the setup from the menu, in this order. Each item opens a dialog that tells you what to do. After each app or relay setup, Fidi restarts.

1. **Setup > Set up webhook relay…**
   Fidi opens the Cloudflare token page with the permissions "Workers Scripts: Edit" and "Account Settings: Read". Create the token and paste it. Fidi deploys the relay Worker and shows the Linear webhook URLs.
2. **Setup > Claude > Set up Linear app…** (and **Setup > Codex**)
   Fidi copies the Linear webhook URL of the agent to the clipboard, and opens Linear. Create the app with these settings:
   - Name: `claude` or `codex`. People assign and mention the agent with this name.
   - Client credentials: on.
   - Webhooks: on, with the webhook URL. Select "Agent session events" and "Issues".

   Then paste the client ID, the client secret and the webhook signing secret. Fidi checks the client ID and the secret with Linear before it saves them.
3. **Setup > Claude > Set up GitHub app…** (and **Setup > Codex**)
   Fidi opens GitHub with the settings of the app filled in. Create the app. Then choose the repositories on which the agent can work.
4. **Setup > Allowed GitHub logins…**
   Enter the GitHub logins whose pull request comments reach the agents. Separate them with commas, for example `your-login, teammate`. Keep this list short.
5. **Projects > Add project…**
   Choose the clone of the repository on this computer. Then paste the URL of the Linear project. Fidi reads the GitHub repository from the `origin` remote of the clone.
6. Optional: **Setup > Claude > Context handoff limit…** (and **Setup > Codex**)
   The default limit is 250000 tokens. The limit can be from 50000 to 1000000 tokens. For a model with a context window of 200000 tokens, use about 150000.

Choose **Open at Login** in the menu to start Fidi when you log in.

**Setup > Setup details…** shows what is set up. It shows the relay address and the Linear webhook URLs, with buttons that copy them. A part that is not set up has a **Set Up…** button.

### Projects

A project links one Linear project to one GitHub repository and one clone on this computer. Fidi ignores the issues of other Linear projects.

When you add a project, Fidi adds a webhook to the GitHub repository. The webhook sends the pull request events to the relay. To add the webhook, Fidi needs the GitHub App of one agent on the repository.

Click a project in the **Projects** menu to see it or to remove it. The project dialog shows which GitHub Apps are installed on the repository. A missing app has an **Install** button.

A project with ⚠ has no GitHub webhook yet, so pull request comments do not reach the agents. Install the GitHub Apps, and click **Finish Setup** in the project dialog.

## Use

| To do this | Do this |
| --- | --- |
| Start work | Assign a Linear issue to an agent, or mention the agent in a comment. |
| Answer a question of the agent | Reply in the agent session in Linear. |
| Review the work | Comment on the pull request. |
| Stop the work | Stop the agent session in Linear. |
| Move the issue to another computer | Change the Computer label of the issue. See [Several computers](#several-computers). |

Fidi sends a pull request comment to an agent only when the comment comes from an allowed GitHub login. Fidi ignores comments of bots and reviews with no text, such as an approval.

### The menu

The menu shows:

- the state of the relay;
- each run that works or waits, with its issue, its project and its agent;
- the last usage of each agent subscription, and its reset time. Fidi shows the 5-hour limit or the weekly limit, whichever is fuller;
- the **Projects** menu, the **Setup** menu, **Open at Login** and **Quit Fidi**.

The number next to the helmet is the number of runs that work or wait for a usage limit.

### How an agent keeps its work

Each issue has its own git worktree and its own branch. The branch name is the issue identifier in lowercase, such as `eng-123`. An agent keeps one CLI session for each issue. Fidi continues that session for each new message, so the agent keeps what it knows about the issue.

- **Replies in Linear:** a reply in the agent session continues its CLI session. A new mention of the same agent on the issue also continues it.
- **Issue with no owner:** when you mention an agent on an issue with no assignee and no agent, Fidi assigns the issue to that agent.
- **Pull request comments:** comments, review comments and reviews go to the newest agent session of the issue. Fidi waits 10 seconds after the last comment. Then it sends all the comments to the agent together.
- **Questions:** when the issue is not clear, the agent asks in Linear and stops. Your answer continues the same session.
- **One run at a time:** each issue has at most one run. A new message waits until the current run ends. Linear shows that it waits.
- **Assigned again:** when you assign an issue to an agent that already works on it, Fidi starts no second run. The new session shows a short reply, and the work continues in the first session.
- **Time limit:** a run stops after 2 hours.
- **Blocked issues:** when an open issue blocks the issue, the agent waits. It starts when all blocking issues are done or canceled.
- **New pull request:** when the agent opens the pull request, Fidi moves the issue to "In Review". The team of the issue must have a state with that name.
- **Merged pull request:** when you merge the pull request, Fidi stops the work, moves the issue to Done, and deletes the worktree and the branch.

### Handoffs

A handoff is a document that the agent writes about its work. It holds the goal, the done work, the open work, the decisions and the important files. Fidi uses a handoff in three cases.

- **Full context:** after each run, Fidi reads the context size of the CLI session. At the context handoff limit, the agent writes a handoff. Fidi then starts a fresh CLI session from the handoff. The Linear agent session stays the same.
- **Near the usage limit:** at 95% of its 5-hour limit or 99% of its weekly limit, an agent stops its work and writes a handoff. Fidi posts it in Linear. When you then delegate the issue to the other agent, the other agent starts from the handoff.
- **Move to another computer:** see [Several computers](#several-computers).

### Usage limits, restarts and stops

- **Usage limit:** an agent stops at 95% of its 5-hour limit or 99% of its weekly limit, also in the middle of a run. New runs of the agent wait too. Fidi posts the reset time in Linear. One minute after the reset, the agent continues. When the reset time is not known, the agent continues after 30 minutes. When you delegate the issue to the other agent in the meantime, the first agent does not continue. The other agent starts at once, and it also gets the messages that the first agent did not finish.
- **Try again before the reset:** when you write to an agent that waits for its usage limit, or assign the issue to it again, it tries again at once. Use this after you switch the account of the agent. When the limit still applies, the agent waits again.
- **Restart:** Fidi stores each run until it ends. When Fidi stops, it tells each interrupted agent session in Linear. At the next start, the agents check their worktrees and continue.
- **Stop:** when you stop the agent session in Linear, Fidi stops the run of that session. It also removes the waiting messages of that session. The worktree and the CLI session stay, so a new message continues the work.

## Several computers

Several computers can use one relay, with the same Linear apps and GitHub Apps. Each computer works on its own issues.

- Each computer has a computer ID and a computer name. Fidi makes the name from the host name of the computer.
- The relay keeps a list of the computers and of their projects.
- In Linear, the relay keeps a label group "Computer". The group has one label for each computer, with the name of the computer.
- An issue runs only on the computer of its Computer label.

### Which computer gets an issue

When a new agent session starts, the relay chooses the computer of the issue in this order:

1. The computer of the Computer label of the issue.
2. The only computer that has the project of the issue.
3. The computer that you choose. The agent session asks "Which computer should work on this issue?", and you select a computer.

Then the relay adds the label of that computer to the issue. When that computer is off, Linear shows that the work waits for it.

### Move an issue to another computer

Change the Computer label of the issue to the other computer. Then:

1. The agent on the old computer stops. It commits its changes, pushes the branch and writes a handoff.
2. The relay sends the handoff to the new computer.
3. At your next message in Linear, the agent on the new computer continues from the handoff and the pushed branch.

When the old computer is off, the move ends at once with no handoff. The relay waits at most 10 minutes for a handoff.

### Add a computer

Do the [setup](#set-up) only on the first computer. To add another computer, copy the shared settings to it:

1. On the first computer, choose **Setup > Export settings…**, and choose a file. Fidi makes a password for the file and shows it one time. Copy the password.
2. Copy the file to the new computer. Send the password by another way.
3. Install Fidi on the new computer. Choose **Setup > Import settings…**, choose the file, and paste the password. Fidi restarts.
4. On the new computer, add its projects with **Projects > Add project…**.

The file holds these settings:

- the Linear apps;
- the GitHub Apps and their keys;
- the relay and the Cloudflare token;
- the allowed GitHub logins;
- the context handoff limits.

It does not hold the projects, the issues, the paths, or the ID and name of the computer. The file holds all the secrets of Fidi, so copy it only to your own computers.

The import gives the computer a new computer ID. Thus a computer that you removed from the relay can join it again with an import.

### Remove a computer

**Setup > Computers…** shows each computer of the relay, with its state and its projects. Each computer has a **Remove** button. You can also remove this computer.

When you remove a computer, the relay refuses its connections from then on. The relay deletes its Computer label. Its issues go to another computer at their next message. The work that it did not push stays on it.

When no computer uses the relay, **Setup > Computers…** can delete the relay. You can:

- keep the relay;
- delete the relay Worker;
- delete the relay Worker, the GitHub webhooks of the projects on this computer, and the Computer labels in Linear.

Fidi does not know the projects of computers that you removed before. Delete their GitHub webhooks by hand.

## Commands

The `fidi` program also has commands for a terminal. On macOS, the program is `~/Applications/Fidi.app/Contents/MacOS/fidi`. On Linux, it is `~/.local/bin/fidi`.

| Command | What it does |
| --- | --- |
| `fidi` | Starts Fidi. The app and the Linux desktop entry use this command. |
| `fidi project add --linear-project <url, slug or ID> --local-path <folder> [--github-repository <owner/name>]` | Adds a project. Without `--github-repository`, Fidi reads the repository from the `origin` remote. |
| `fidi project list` | Lists the projects. |
| `fidi project connect --github-repository <owner/name>` | Sets the GitHub webhook of a project again. It also shows which GitHub Apps are missing on the repository. |
| `fidi project remove --github-repository <owner/name>` | Removes a project. The clone stays. |
| `CLOUDFLARE_API_TOKEN=<token> fidi relay setup` | Deploys the relay Worker, and sets the GitHub webhooks of the projects. |
| `fidi settings export <file>` | Writes the shared settings to a file, and prints its password. |
| `fidi settings import <file>` | Asks for the password, stops Fidi, and imports the settings. Start Fidi again after the import. |
| `fidi uninstall` | Uninstalls Fidi. See [Uninstall](#uninstall). |

## Files

| What | macOS | Linux |
| --- | --- | --- |
| App | `~/Applications/Fidi.app` | `~/.local/bin/fidi`, the desktop entry `~/.local/share/applications/fidi.desktop`, and the icons |
| Data folder | `~/Library/Application Support/fidi` | `~/.config/fidi` |
| Log | `~/Library/Logs/fidi.log` | `~/.local/state/fidi/fidi.log` |
| Start at login | System Settings > General > Login Items | `~/.config/autostart/fidi.desktop` |

The data folder holds:

| File or folder | What it holds |
| --- | --- |
| `settings.env` | The settings that you make in the menu. Only Fidi writes this file. |
| `.env` | Optional. Settings that you write by hand. A value in `.env` overrides the same value in `settings.env`. |
| `bridge.db` | The database: projects, issues, agent sessions and runs. |
| `github-apps/` | The private keys of the GitHub Apps. |
| `worktrees/` | The worktree of each issue, at `worktrees/<owner>/<repository>/<issue>`. |

## Troubleshooting

First look in the log. See [Files](#files).

| Problem | What to do |
| --- | --- |
| The menu shows "Webhook relay: not set up". | Select **Setup > Set up webhook relay…**. |
| The menu stays at "Webhook relay: connecting…". | Make sure that the computer is online. Fidi tries again by itself. |
| The menu shows "⚠ Webhook relay refused this computer: This computer was removed from the relay…". | Another computer removed this one. Import the settings again with **Setup > Import settings…**. |
| The menu shows "⚠ Webhook relay refused this computer: Another computer has the name…". | Two computers have the same name. Change `FIDI_COMPUTER_NAME` in `settings.env` on one of them, and restart Fidi. Use lowercase letters, digits and dashes, at most 40 characters. |
| A project has ⚠ in the **Projects** menu. | The GitHub webhook of the project is not set. Click the project, install the missing GitHub Apps on the repository, then click **Finish Setup**. |
| Pull request comments do nothing. | Add the login of the person to **Setup > Allowed GitHub logins…**. Also make sure that the project has no ⚠. |
| Linear says "This issue is in no Linear project". | Add the issue to a project that you added to Fidi. |
| Linear says "The project of this issue is not set up in Fidi". | Add the project with **Projects > Add project…**. |
| Linear says "No computer runs Fidi with this relay". | Start Fidi, and then mention the agent again. |
| The Linear app setup says "Linear refused the client ID and secret". | Check the values, and make sure that client credentials are turned on in the Linear app. |
| A setup step says that the app is set up already, but the menu does not show it. | A value in the `.env` file of the data folder wins over the menu. Remove the value from `.env`, and restart Fidi. |
| Linux: no icon in the top bar. | Turn on the GNOME AppIndicator extension. |

## Uninstall

Choose **Setup > Uninstall Fidi…** in the menu. On Linux, you can also right-click Fidi in the app grid and choose **Uninstall Fidi**.

From a terminal, run `fidi uninstall`. From a clone of the repository, `make uninstall-app` runs this command. The command asks its questions in the terminal.

The uninstall does these steps:

- It removes this computer from the relay.
- When no other computer uses the relay, it asks what to do with the relay. You can keep it, delete it, or delete it with the GitHub webhooks and the Linear labels.
- It stops Fidi and its agent runs.
- It deletes the app, the start at login, the logs and the data folder. The data folder holds the settings, the secrets, the database and the worktrees.

When the relay does not answer, the uninstall continues, and this computer stays in the relay. Remove it later with **Setup > Computers…** on another computer. When the remove from the relay fails, the uninstall stops and deletes nothing.

The work that the agents did not push is lost. Your project repositories, the Claude and Codex logins, and the GitHub and Linear apps stay.

## Develop

You need Go 1.26 and a C compiler. On macOS, install the Xcode command line tools. On Linux, install gcc and the headers of GTK 4, libadwaita and json-glib:

```sh
sudo apt install build-essential pkg-config libgtk-4-dev libadwaita-1-dev libjson-glib-dev
```

```sh
make run              # run Fidi from this clone in a terminal
make build            # build bin/fidi
make install-app      # build Fidi, install it and start it
make uninstall-app    # run "fidi uninstall" of the installed app
make test             # unit tests
make test-integration # integration tests
make test-e2e         # end-to-end tests
make test-all         # all tests, with the race detector
```

The relay code is in `relay/`. The `fidi` program contains the Worker code. At each start, Fidi deploys the Worker again when its code or its secrets changed. To test the relay, run `npm test` in `relay/`. The tests need Node.js 22.13 or later.

`scripts/build_app.sh <version> <app path>` builds a universal `Fidi.app` for Apple Silicon and Intel. `scripts/build_linux_package.sh <folder>` builds the Linux package for the architecture of the machine.

To release, push a tag such as `v0.2.0`. The GitHub Action runs the tests on macOS and Linux. It builds the app and the Linux packages for amd64 and arm64, and publishes a GitHub Release. The install script always takes the latest release.

`docs/adr.md` records each decision and its reason.

## Status

Fidi runs on macOS and on Linux with GNOME.

## License

Fidi uses the MIT License. See [LICENSE](LICENSE).
