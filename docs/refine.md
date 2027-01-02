# Refine Tickets

A ticket that you wrote down in a hurry isn't ready for an agent that works alone. With the plugin
`refine`, a coding agent finds out what is missing first: it reads the code, asks you what is unclear,
and proposes a spec. You approve it, and the ticket moves to Todo.

The plugin comes with Ticketer and **is off until you enable it**. It works on macOS and Linux, with
Claude Code, Codex or opencode: [you choose](#the-agents).

## Set it up

1. **Say where the code is**, with a [source](sources.md). For Claude, also run `claude` once in that
   folder to trust it, as for [starting it](start-agent.md#choose-an-agent). Codex and opencode don't need
   that to refine.

2. **Name the agent and the projects** in `~/.ticketer/config.lua`. Both are required: Ticketer
   assumes no agent.

   ```lua
   return {
     refine = {
       agent = "codex",
       projects = { "WEB" },
     },
   }
   ```

3. **Enable it:**

   ```bash
   ticketer plugin enable refine
   ```

## Refine a ticket

```bash
ticketer ticket refine WEB-001
```

This always does what comes next. It starts the agent, or asks you what it wants to know, or shows
you the spec. In the web UI, all of that is under [Questions](questions.md).

1. The agent reads the ticket and the code it is about.
2. If something is unclear that only you can decide, it asks up to 5 questions, each with the answer
   it would pick. You answer when it suits you.
3. Then it goes on, and may ask once more.
4. It proposes a spec: what to change and where, what has to be true when it is finished, and what was
   decided. You approve it, or say what should be different.

The spec goes below your own text. Moving the ticket to In Progress stays up to you.

While it reads, the ticket shows that it is being refined. `ticketer agent list` shows all agents
at work, and `ticketer agent stop WEB-001` ends one; see
[Start an Agent](start-agent.md#see-what-agents-do-and-stop-them).

A ticket whose spec you approved is marked as **refined**. To refine it once more, you have to say
so: `ticketer ticket refine` asks first, or takes `--again`. The action `refine.start` refuses it
without `again = true`.

When the spec comes, you also see how many [tokens](tokens.md) it took.

To talk it through instead, open the agent's session with `ticketer ticket refine WEB-001 --discuss`.

## Refine new tickets by themselves

The plugin never picks tickets on its own. An [automation rule](automations.md) decides that. This one
is for every ticket that you create in the project `WEB`, in `~/.ticketer/automations/refine.lua`:

```lua
ticketer.permissions{ "tickets:read", "action:refine.start" }

ticketer.automation{
  name = "refine-my-tickets",
  on = "ticket.created",
  when = function(event)
    return event.origin == "api" and event.project == "WEB"
  end,
  run = "refine.start",
}
```

`event.origin == "api"` means that you created it, and not an agent over MCP. Each ticket then costs
you the tokens of one session, so you may want a narrower rule, such as one for a label:

```lua
ticketer.permissions{ "tickets:read", "action:refine.start" }

ticketer.automation{
  name = "refine-what-i-label",
  on = "ticket.created",
  when = { label = "rough" },
  run = "refine.start",
}
```

## Settings

In `config.lua`, in the table `refine`. Run `ticketer plugin reload refine` after a change.

| Field | |
| --- | --- |
| `projects` | The keys of the projects. Required |
| `agent` | `claude`, `codex` or `opencode`. Required |
| `model` | A name that the agent takes; for opencode, `provider/model` |
| `effort` | Claude: `low`, `medium`, `high`, `xhigh` or `max`. Codex: without `max`. opencode has none |
| `graphify` | `true` to use the graph of [graphify](#with-graphify) |

What you leave out is as the agent has it by default, not as in your own settings: those don't apply
here.

## With graphify

[graphify](https://github.com/safishamsi/graphify) makes a graph of a repository: what calls, uses and
contains what. With `graphify = true`, Claude may ask it with `graphify query`, if the source has a file
`graphify-out/graph.json`. It first searches for the names that matter, and then asks what they are
connected to. Without that file, it only searches. The other agents always only search.

Ticketer never makes or updates the graph.

It isn't needed for good questions. We refined the same three tickets several times, with and without it,
in a repository whose graph has about 6,000 nodes. The questions were equally good, and the difference
in tokens was no larger than from one try to the next. So start without it.

If you use it, keep mocks, tests and generated code out of the graph, with a file `.graphifyignore`.
Otherwise many answers are about those.

## The agents

Each needs your login, as for [start-agent](start-agent.md#choose-an-agent).

An agent may only refine if Ticketer can hold it to reading, whatever your settings and the
repository's say. **Gemini CLI, Copilot CLI and Cursor can't refine**: that was never shown for
them, and starting one fails with a message that says so.

- **Claude Code** is started with `--restricted`, so [it only reads](#what-claude-can-do-there). It was
  tried with 2.1.358.
- **Codex** doesn't load your `config.toml`, nor the repository's. It runs in its read-only sandbox,
  without network or web search, and with no MCP server but Ticketer's. Unlike Claude, **it can read
  any file that you can**, and run commands that only read.
- **opencode** gets an empty home folder, so your settings, plugins and MCP servers don't apply, and
  it doesn't load the repository's. Only your login stays. It can read files of the folder, and use
  Ticketer. It has no shell. Only version 2 can refine.

A session that goes on is held in the same way. If you open it yourself, it isn't: then it is yours,
with your settings.

## What Claude can do there

It reads, and no more. Ticketer starts it with `--restricted`, so what your own settings allow doesn't
count:

- It reads files in the source's folder, and runs commands that only read. With graphify, that includes
  `graphify query`; without, it has no shell at all.
- In Ticketer it reads tickets, asks, and proposes. It can't move or change a ticket.
- It has no other MCP servers, and no access to the web.

It reads the folder as it is, with changes that you haven't committed.

## When it doesn't start

`ticketer ticket refine` says why, and so does the ticket. It is mostly one of these:

- Something about the ticket waits for your answer already.
- An agent is at work on the ticket, or three are on others.
- The project has several sources, and the ticket doesn't say which one it is about.
- An agent asked for it. One agent can't start another.

## Know the risks

- **It costs tokens**, from your account of the agent.
- **A ticket can mislead it.** It only reads, but a text that somebody else wrote can end up in a
  spec. Read the spec before you approve it: later an agent works by it.
- **An agent can look like you** if it may run the command `ticketer`. Your rule then refines its
  tickets too.
