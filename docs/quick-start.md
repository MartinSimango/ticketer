# Quick Start

From nothing to a board that an AI agent can use. [Install Ticketer](installation.md)
first.

## Make a board

```bash
ticketer daemon start
ticketer project create WEB "Web App"
ticketer ticket create WEB "Fix the login" --type bug --priority high --status todo
ticketer open
```

The last command opens the board, http://127.0.0.1:7331, in your browser. Without
`--status`, a new ticket goes to the project's backlog instead of the board. If you installed
Ticketer with `go install`, which has no web UI, use `ticketer tui` instead.

## Connect an agent

For Claude Code:

```bash
claude mcp add --scope user ticketer -- "$(command -v ticketer)" mcp
```

Start a new session and ask for something: *"What is on the WEB board?"* or *"Move the
login bug to in progress, and fix it"*. Keep the board open, and you see the ticket move.
[Connect an Agent](agents.md) has other programs too.

## Add a rule

Put this in `~/.config/ticketer/automations/triage.lua`:

```lua
ticketer.permissions{ "tickets:read", "tickets:write" }

ticketer.automation{
  name = "assign-bugs",
  on = "ticket.created",
  when = { project = "WEB", type = "bug" },
  run = "ticket.update",
  config = { assignee = "ada" },
}
```

Then allow it, and try it:

```bash
ticketer automation enable triage
ticketer ticket create WEB "The search is slow" --type bug
ticketer automation history triage
```

`enable` shows what the file may do, and asks you first. The new bug is Ada's.

## Next

- [Automation Rules](automations.md) and [Lua Plugins](lua.md), to make it do more
- [Command Line](cli.md) and [Terminal UI](terminal-ui.md)
- [The Daemon](daemon.md), to start it at login
