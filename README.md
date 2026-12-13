<p align="center">
  <img src="assets/fidi-app-icon.svg" width="128" alt="Fidi icon: a runner with a crested helmet">
</p>

# Fidi

Fidi is a macOS menu bar app. It lets Claude Code and Codex work on your Linear issues, on your own Mac.

You assign or mention an agent on a Linear issue. Fidi runs the agent in its own git worktree of your repository. The agent writes the code, pushes a branch and opens a pull request. The agent writes its progress and its questions into Linear. Comments on the pull request go back to the same agent.

The name comes from Pheidippides, the runner who carried the message from Marathon to Athens.

## How it works

1. Linear and GitHub send webhooks to a small relay on Cloudflare. The relay runs in your own Cloudflare account, on the free plan.
2. Fidi connects to the relay over an outgoing WebSocket. Your Mac needs no public address and no open port.
3. Fidi starts the agent CLI for the issue. Each issue gets its own git worktree, so agents on different issues do not interfere.
4. Each agent has its own Linear app and its own GitHub App. Its comments, commits and pull requests show under its own name.
5. Fidi stores its state in SQLite. After a restart, it continues the runs that did not finish.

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

**Setup > Show setup details…** shows the relay addresses and the apps that are set up.

To start Fidi at each login, choose **Open at Login** in the menu.

## Use

- **Start work:** assign a Linear issue to an agent, or mention the agent in a comment.
- **Answer a question:** when an agent asks a question, it stops. Reply in the agent session in Linear.
- **Review:** comment on the pull request. Fidi waits 10 seconds after the last comment. Then it sends all the comments to the agent together.
- **Stop:** stop the agent session in Linear.

The menu shows the state of the relay, each run that works or waits, and the last usage of each agent. The number next to the helmet is the number of active runs.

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
