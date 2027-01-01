---
name: ticketer
description: Read, create, update, move and search tickets on the user's local Ticketer Kanban boards, through the ticketer MCP server or the ticketer command. Use when the user asks what is being worked on, reports a bug or an idea worth a ticket, starts or finishes work on a ticket, or wants a status report, a backlog cleaned up or a sprint planned.
---

# Ticketer

Ticketer is an AI-extensible Kanban ticketing system that runs on the user's computer. You reach it with
the tools of the `ticketer` MCP server. If they aren't there, use the `ticketer`
command, or tell the user to connect the server:
`claude mcp add --scope user ticketer -- /absolute/path/to/ticketer mcp`.

## What there is

- A **project** has a key such as `WEB`, and its own columns.
- A **ticket** has an id such as `WEB-001`, a title, a description, a type
  (`story`, `task`, `bug`, `epic`), a priority (`low`, `medium`, `high`,
  `urgent`), an effort (`none`, `low`, `medium`, `high`), an assignee and labels.
- A project's **sources** are the folders with its code. A ticket can name one by its
  slug; if the project has only one, that is the one.
- A ticket's **status** is the slug of the column it is in. A new project has
  `backlog`, `todo`, `in_progress`, `under_review` and `done`, but projects can
  have others. `list_columns` shows them.

## Tools

| Tool | Use it to |
| --- | --- |
| `list_projects` | See the projects. Start here if you don't know the key |
| `list_tickets` | List tickets by `project`, `status` or `label` |
| `search_tickets` | Find tickets by a text in the id, title, description or labels |
| `get_ticket` | Read one ticket with its whole description |
| `create_ticket` | Create one; `project` and `title` are required |
| `update_ticket` | Change fields. A new `status` moves it to the end of that column. `labels` replaces all labels |
| `move_ticket` | Move it to a column, and to a place in it |
| `list_labels` | See the labels in use, with counts |
| `list_columns`, `create_column`, `update_column` | See and change a project's columns |
| `list_sources` | See in which folders a project's code is |
| `list_events` | See what changed, and when |
| `list_actions`, `run_action` | See and run what the user's plugins can do with a ticket, such as sending it to a chat. It can reach other programs, so run one only if the user wants it |
| `create_project` | Create a project |
| `delete_ticket`, `delete_project` | Delete for good. A project goes with all its tickets |

For a big project, give `list_tickets` and `search_tickets` `summary: true`, which
leaves out the descriptions, and page with `limit` and `offset`.

## How to work

- **Before you create a ticket, search** for one about the same thing.
- **Write tickets that someone else can act on:** a short title that says what is
  to be done, and a description with the context and how to tell that it is done.
- **Use labels that exist** (`list_labels`) before you make up new ones.
- **When you start on a ticket**, read all of it and move it to `in_progress`.
  When the work is finished, move it on as the user or the project does it.
- **Before you replace a description or labels**, read the ticket: the new value
  replaces the old one completely.
- **Delete only what the user asked you to delete.** There is no undo.

## Examples

*"Cards overflow on small screens when the title is long."* Search first:

```json
{"tool": "search_tickets", "arguments": {"q": "overflow", "project": "WEB"}}
```

If there is nothing, create it:

```json
{"tool": "create_ticket", "arguments": {
  "project": "WEB",
  "title": "Cards overflow on small screens",
  "description": "Long titles break the column layout on a narrow window.\n\nDone when a title of 200 characters wraps inside its card.",
  "type": "bug",
  "priority": "high",
  "labels": ["frontend"]
}}
```

*"What are we working on?"* List by status, and group by assignee:

```json
{"tool": "list_tickets", "arguments": {"status": "in_progress", "summary": true}}
```

*"I'm starting on WEB-003."*

```json
{"tool": "update_ticket", "arguments": {"id": "WEB-003", "status": "in_progress"}}
```

## With the command line

```bash
ticketer ticket list --project WEB --status todo
ticketer ticket show WEB-001
ticketer ticket create WEB "Fix the login" --type bug --priority high
ticketer ticket move WEB-001 in_progress
```

Add `--json` for output to parse. If it exits with 4, Ticketer isn't running:
`ticketer daemon start` starts it. `ticketer help` lists the commands.
