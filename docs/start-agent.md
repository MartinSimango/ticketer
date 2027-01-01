# Start an Agent from a Ticket

Move a ticket to In Progress, and a coding agent starts to work on it: in the right folder, with a
model that fits the effort. A plugin does that, called `start-agent`. It comes with Ticketer and
**is off until you enable it**.

It works on macOS and Linux. The agent is Claude Code unless you [choose another](#other-agents).
It needs a Claude Code that has `claude --bg`, and was tried with 2.1.358.

## Set it up

These steps are for Claude Code. [Other agents](#other-agents) have steps of their own.

1. **[Connect Claude Code](agents.md#claude-code)** to Ticketer, so that it can read the ticket.

2. **Say where the code is**, with a [source](sources.md):

   ```bash
   ticketer source add WEB ~/code/shop
   ```

3. **Run `claude` once in that folder**, if you never did, and answer that you trust it. Ticketer
   can't do that for you.

4. **Name the projects** it is for, in `~/.ticketer/config.lua`. There is no "all":

   ```lua
   return {
     ["start-agent"] = {
       projects = { "WEB" },
       low    = { model = "haiku" },
       medium = { model = "sonnet" },
       high   = { model = "opus", effort = "high" },
     },
   }
   ```

5. **Enable it.** You see what it may do first:

   ```bash
   ticketer plugin enable start-agent
   ```

Now drag a ticket to In Progress. Open it again, or run `ticketer ticket show WEB-001`, to see
what was started, or why nothing was.

## Other agents

Name one with `agent`, for all tickets or for those of one effort:

```lua
return {
  ["start-agent"] = {
    projects = { "WEB" },
    agent = "codex",
    high  = { agent = "claude", model = "opus" },
  },
}
```

| `agent` | Program | Tried with | Can [refine](refine.md) |
| --- | --- | --- | --- |
| `claude`, the default | `claude` | 2.1.358 | Yes |
| `codex` | `codex` | codex-cli 0.166.0 | Yes |
| `opencode` | `opencode` | 2.1.0 | Yes |
| `gemini` | `gemini` | 0.74.1, options only: never run with an account | No |
| `copilot` | `copilot` | 1.0.129, options only: never run with an account | No |
| `cursor` | `cursor-agent` | 2026.12.29, options only: never run with an account | No |

Treat the last three as untried: nobody has seen them work on a ticket.

Each needs your login, and permission to do the work without asking, since **nobody can answer**.
Ticketer never passes an option that turns approvals or a sandbox off. What your own settings of
the agent allow is what it may do.

| Agent | Connect Ticketer | Trust the folder | Permissions that work needs |
| --- | --- | --- | --- |
| `codex` | Nothing to do | Run `codex` once in it | `sandbox_mode = "workspace-write"` in `~/.codex/config.toml`. Without it, it can only read |
| `opencode` | Nothing to do | Nothing to do | Its default allows edits and commands. What your settings make it ask for is refused |
| `gemini` | [Add the MCP server](agents.md#gemini-cli) for your user | Run `gemini` once in it | Allow editing and the commands it needs in its settings and policies |
| `copilot` | Nothing to do | Run `copilot` once in it | It refuses what no rule allows. `COPILOT_ALLOW_ALL`, set for the daemon, allows all: know what that means |
| `cursor` | [Add the MCP server](agents.md#cursor) and run `cursor-agent mcp enable ticketer` | Run `cursor-agent` once in it | Allow them in `~/.cursor/cli-config.json` |

A worktree of Ticketer's is a new folder. If your agent asks you to trust each folder, trust
`~/.ticketer/worktrees`, or set `worktree = false`.

These agents have no background service. Ticketer starts each as a process of its own, which goes
on if Ticketer stops, and writes to `~/.ticketer/agents/` for 14 days. While the process runs, the
agent is at work. When it has ended, its turn is over. It can't ask you anything on the way: what
it isn't allowed to do, it does without.

The ticket shows the command that opens the session, such as `codex resume <id>`. Wait until the
agent has finished before you use it.

An agent counts as started a few seconds after it runs. If it fails later, such as with a model
that your account doesn't have, its file in `~/.ticketer/agents/` says why.

With `worktree` on, Ticketer makes the worktree itself, in `~/.ticketer/worktrees/WEB-001`, on the
branch `ticketer/WEB-001`, from what your source has checked out. Codex gets Git's `objects`,
`refs` and `logs` folders as writable too, so that it can commit; your own `writable_roots` don't
count in such a run. To remove a worktree, use `git worktree remove`.

## Watch it work

This section and the next are about Claude Code; for the others, see [Other agents](#other-agents).

Claude works in the background, in a session with the ticket's id as its name.

| | |
| --- | --- |
| `claude agents` | All sessions, and which of them need you |
| `claude attach <id>` | Open one in your terminal; the ticket shows the whole command |
| `claude stop <id>` | End one |

It reads the ticket, follows the `AGENTS.md` or `CLAUDE.md` of your repository, writes what it did
at the end of the description, and moves the ticket to Under Review.

**If it has a question**, it asks, leaves the ticket where it is, and stops. The question waits for
you under [Questions](questions.md). Once you have answered all of them, the same session goes on, if
the ticket is still in the column. If you removed the session meanwhile, a new one starts, and reads
your answers.

If Claude wants to do something that your settings don't allow, it waits for you to attach and
answer. Allow what it needs often in Claude's own settings, or pick a `permission_mode`.

## Where its work is

Each ticket gets a **Git worktree**: a copy of the code of its own, in `.claude/worktrees/` in your
repository, on the branch `worktree-WEB-001`. So agents don't get in your way, nor in each other's.
Claude commits there and pushes nothing. You look at the branch and merge it.

- It starts from what is **on the remote**, such as `origin/main`. Commits that you haven't pushed
  aren't in it.
- Files that Git ignores aren't in it either, such as `.env` or installed packages. Claude is told
  where the main copy is.
- When you start the same ticket again, it goes on in the same worktree.
- `claude rm <id>` removes the session and its worktree.

With `worktree = false`, Claude works in the folder itself, on the branch you have there. Then don't
work in it at the same time, and let only one agent run.

## Settings

All in `config.lua`, in the table `["start-agent"]`. Run `ticketer plugin reload start-agent` after
a change.

| Field | |
| --- | --- |
| `projects` | The keys of the projects. Required |
| `column` | The slug of the column that starts an agent. `in_progress` if you leave it out |
| `worktree` | `false` to work in the folder itself |
| `agent` | `claude`, `codex`, `opencode`, `gemini`, `copilot` or `cursor`. `claude` if you leave it out |
| `permission_mode` | Claude only: `acceptEdits`, `auto`, `dontAsk`, `manual` or `plan`, for all tickets |
| `none`, `low`, `medium`, `high` | What to use for a ticket with this effort: a table with `agent`, `model`, `effort` and `permission_mode` |

`model` is a name that the agent takes; for opencode, `provider/model`. `effort` is how hard it
thinks: `low`, `medium`, `high`, `xhigh` or `max` for Claude and Copilot, without `max` for Codex.
The others have none, and refuse it. What you leave out is as in your own settings of the agent.
`none` is for tickets without an effort. A session that goes on keeps the agent it was started
with.

To change more than that, copy
[start-agent.lua](../internal/scripting/builtin/start-agent.lua) to `~/.ticketer/plugins/`, change
it, and enable it again. Yours then takes the place of the built-in one. It is also an example for
[a plugin of your own](lua-api.md#agents).

## When it doesn't start one

- **You didn't move it.** A move by an agent over MCP, a rule or a plugin starts nothing.
- **An agent is still at work on the ticket**, or three that Ticketer started are at work on
  others, of all agents together. For Claude, Ticketer asks `claude agents`, and once you have used
  it, before every start; if it gets no answer, it starts none. For the others, it looks at their
  processes.
- **The project has several sources**, and the ticket doesn't say which one it is about.
- **Ticketer wasn't running**, or the plugin was off, and you moved the ticket more than 10 minutes
  before.
- **The agent isn't found.** Ticketer looks in the usual places. If yours is elsewhere, start the
  daemon with `TICKETER_CLAUDE`, `TICKETER_CODEX`, `TICKETER_OPENCODE`, `TICKETER_GEMINI`,
  `TICKETER_COPILOT` or `TICKETER_CURSOR` set to its full path.

It doesn't try again by itself. Move the ticket out of the column and back.

If Ticketer stops while it starts one, it can't know whether that worked. It then says so, and starts
no second one.

## Know the risks

- **It works as you**, on your computer, with your account of the agent and its usage limits. What it
  may do is what the agent's own settings say. Ticketer adds no protection, but it never turns one off:
  `bypassPermissions` can't be chosen.
- **Whoever can write a ticket can tell the agent what to do.** If a plugin or another program makes
  tickets from e-mails or bug reports, read one before you move it.
- **An agent can look like you.** One that moves tickets with the command `ticketer` instead of MCP
  can start further agents. No ticket gets two at once, and there are never more than three.
- **Nobody is watching.** Write what "done" means into the ticket, and read the work before you merge
  it.
