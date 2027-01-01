# Ticketer

An AI-extensible Kanban ticketing system that runs on your own computer. Agents such as
Claude Code work on the same tickets as you, and Lua plugins and automation rules make it
do what you need.

**[Read the docs](https://martinsimango.github.io/ticketer/)**

![A Ticketer board with tickets in four columns](docs/images/board.webp)

- A web UI, an app for macOS, Windows and Linux, a command line and a board in the terminal
- An MCP server for AI agents
- An HTTP API, live events and webhooks
- One program, and all of its data in `~/.ticketer`

## Why

Most boards only store your tickets. Ticketer is a board you can program: things happen
when a ticket changes, and you decide what.

- **Rules and plugins are small files.** Each new bug gets a priority, a finished one gets
  a follow-up ticket, your chat hears about it. You or your agent write them.
- **You stay in control.** They run in a sandbox, and none runs before you allow exactly
  what it may do.
- **A ticket can start an agent.** Move it, and Claude Code, Codex, opencode or another
  works on it in your code.
- **Your agents get new abilities.** Any connected agent can run an action that you add.
- **Your tickets stay out of your repositories.** One private board for all your work,
  with no commits, no account and no server to look after.

It isn't for teams, and it doesn't keep tickets in Git.
[Why Ticketer](https://martinsimango.github.io/ticketer/why) says more, also when to take
something else.

## Install

The command, on macOS and Linux:

```bash
curl -fsSL https://martinsimango.github.io/ticketer/install.sh | bash
```

Then open a new terminal. [The script](install.sh) checks the download and puts the program
in `~/.ticketer/bin`. `bash -s -- --help` instead of `bash` shows its options.

**The app**, with the command inside:
[macOS](https://github.com/MartinSimango/ticketer/releases/latest/download/Ticketer.dmg),
[Windows](https://github.com/MartinSimango/ticketer/releases/latest/download/Ticketer-setup.exe)
or [Linux](https://martinsimango.github.io/ticketer/installation#linux). macOS and Windows
warn about it the first time;
[here is how to open it](https://martinsimango.github.io/ticketer/installation).

## Start

```bash
ticketer daemon start
ticketer project create WEB "Web App"
ticketer ticket create WEB "Fix the login" --type bug --priority high --status todo
ticketer open
```

Connect Claude Code, for all your projects:

```bash
claude mcp add --scope user ticketer -- "$(command -v ticketer)" mcp
```

[Other agents](https://martinsimango.github.io/ticketer/agents), such as opencode, Codex and
Copilot, take one command too. Then write
[your first automation](https://martinsimango.github.io/ticketer/first-automation).

## How it works

The daemon owns the tickets. Everything else talks to it, on your own computer only.

![The web UI, desktop app, terminal UI, command line and AI agents talk to the daemon, which keeps the database, runs rules and plugins, and calls webhooks](docs/images/architecture.svg)

[How It Works](https://martinsimango.github.io/ticketer/architecture) explains it.

## Build it

You need Go 1.27, Node 24 and pnpm:

```bash
make install  # build it with its web UI, and install it in ~/.ticketer/bin
make build    # only build ./ticketer
make run      # run it on port 7331, with its data in ./.data
make test
```

[AGENTS.md](AGENTS.md) has the architecture, the conventions and the other commands.

## Licence

[MIT](LICENSE)
