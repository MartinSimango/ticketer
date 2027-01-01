# What's Ticketer

Ticketer is an AI-extensible Kanban ticketing system that runs on your own computer. You
plan work on a board, AI agents work on the same tickets, and small scripts make it do
what you need.

![A Ticketer board with tickets in four columns](images/board.webp)

## What it does

**It works with AI agents.** Agents such as Claude Code read, create and move tickets over
MCP. What they change shows up on your open board at once. See
[Connect an Agent](agents.md).

**You extend it.** [Automation rules](automations.md) say what should happen, such as
assigning each new bug to Ada. [Lua plugins](lua.md) do more: they react to changes, run on
timers, talk to other programs, and offer actions that you or an agent can run on a
ticket. An agent can write them for you, and none runs before you allow it.
[Why Ticketer](why.md) says when that is worth it.

**It is all on your computer.** Your tickets are in one SQLite file. There is no account
and no cloud, and only your own computer can reach the server.

**You use it where you work.** There is a [web UI](web-ui.md) with drag and drop, a
[desktop app](installation.md), a [command line](cli.md) and a [board in the terminal](terminal-ui.md).
Other programs can use the [HTTP API](http-api.md), [live events](live-events.md) and
[webhooks](webhooks.md).

## How it fits together

One program, `ticketer`, has everything in it. In the background it runs as
[the daemon](daemon.md), which owns the data. All the others ask the daemon, so whatever
changes a ticket, all of them show it at once. [How It Works](architecture.md) has a
picture of it.

## Projects, columns and tickets

A **project** is a board. It has a name and a key, such as `WEB`, and its tickets are
`WEB-001`, `WEB-002` and so on.

A **column** is a step in your work. A new project has Backlog, Todo, In Progress, Under
Review and Done. You can add, rename, reorder, hide and delete columns.

A **ticket** has a title, a description, a type (story, task, bug or epic), a priority, an
effort, an assignee and labels. Its status is the column it is in. The **effort** says how much
work it is: low, medium or high. Agents can choose a model by it.

A project can also say where its code is, with [sources](sources.md).
