# Ticketer

An AI-extensible Kanban ticketing system that runs on your own computer. Agents such as
Claude Code work on the same tickets as you, and Lua plugins and automation rules make it
do what you need.

**[Read the docs](https://martinsimango.github.io/ticketer/)**

![A Ticketer board with tickets in four columns](docs/images/board.webp)

- A web UI, a Mac app, a command line and a board in the terminal
- An MCP server for AI agents
- Lua plugins and automation rules, which only run after you allow them
- An HTTP API, live events and webhooks
- One program and one SQLite file, with no account and no cloud

## Install

**Mac app:** download
[Ticketer.dmg](https://github.com/MartinSimango/ticketer/releases/latest/download/Ticketer.dmg).
macOS blocks it the first time;
[here is how to open it](https://martinsimango.github.io/ticketer/installation#the-mac-app).

**The program alone,** for macOS and Linux: take it from the
[latest release](https://github.com/MartinSimango/ticketer/releases/latest).

**With Go 1.27,** but without the web UI:

```bash
go install github.com/MartinSimango/ticketer/cmd/ticketer@latest
```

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

The [Quick Start](https://martinsimango.github.io/ticketer/quick-start) goes on from here.

## Build it

You need Go 1.27, Node 24 and pnpm:

```bash
make build    # ./ticketer, with the web UI in it
make run      # run it on port 7331, with its data in ./.data
make test
```

[AGENTS.md](AGENTS.md) has the architecture, the conventions and the other commands.
