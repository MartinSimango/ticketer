# How It Works

Ticketer is one program, `ticketer`. In the background it runs as [the daemon](daemon.md),
which owns your tickets. All the others are windows on it: they ask the daemon, and never
open the database themselves.

![The web UI, desktop app, terminal UI, command line and AI agents talk to the daemon, which keeps the database, runs rules and plugins, and calls webhooks](images/architecture.svg)

An arrow with two heads means that the daemon also sends changes by itself. So a ticket that
an agent moves also moves on your open board, at once.

| Who | How it talks to the daemon | Sees changes | Starts the daemon |
|---|---|---|---|
| [Web UI](web-ui.md) | Gets its page from it, then uses the [HTTP API](http-api.md) | At once, by [live events](live-events.md) | No |
| Desktop app | Shows the web UI in a window of its own | At once, as the web UI does | Yes, it offers to |
| [Terminal UI](terminal-ui.md) | HTTP API | At once, by live events | No |
| [Command line](cli.md) | HTTP API, one request at a time | When you run it again | Only `ticketer daemon start` |
| [AI agents](agents.md) | Run `ticketer mcp`, which passes [MCP](mcp-tools.md) on to it | When they ask | Yes, if it isn't running |

## What happens when a ticket changes

1. The daemon checks the change and saves it, together with an event that says what changed.
   There is never one without the other.
2. Every open board gets the event and shows the change.
3. [Rules](automations.md), [plugins](lua.md) and [webhooks](webhooks.md) get it too. If one
   of them fails, the daemon tries again later, also after a restart.
