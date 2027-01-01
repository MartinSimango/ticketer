# Start Claude from a Ticket

Move a ticket to In Progress, and Claude Code starts to work on it: in the right folder, with a
model that fits the effort. A plugin does that, called `start-agent`. It comes with Ticketer and
**is off until you enable it**.

It works on macOS and Linux, with a Claude Code that has `claude --bg`. It was tried with 2.1.358.

## Set it up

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

## Watch it work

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
| `permission_mode` | `acceptEdits`, `auto`, `dontAsk`, `manual` or `plan`, for all tickets |
| `none`, `low`, `medium`, `high` | What to use for a ticket with this effort: a table with `model`, `effort` and `permission_mode` |

`model` is a name that `claude --model` takes, and `effort` is how hard it thinks: `low`, `medium`,
`high`, `xhigh` or `max`. What you leave out is as in your own settings of Claude. `none` is for
tickets without an effort.

To change more than that, copy
[start-agent.lua](../internal/scripting/builtin/start-agent.lua) to `~/.ticketer/plugins/`, change
it, and enable it again. Yours then takes the place of the built-in one. It is also an example for
[a plugin of your own](lua-api.md#agents).

## When it doesn't start one

- **You didn't move it.** A move by an agent over MCP, a rule or a plugin starts nothing.
- **An agent is still at work on the ticket**, or three that Ticketer started are at work on
  others. Ticketer asks `claude agents`; if it gets no answer, it starts none.
- **The project has several sources**, and the ticket doesn't say which one it is about.
- **Ticketer wasn't running**, or the plugin was off, and you moved the ticket more than 10 minutes
  before.
- **Claude isn't found.** Ticketer looks in the usual places. If yours is elsewhere, start the daemon
  with `TICKETER_CLAUDE` set to its full path.

It doesn't try again by itself. Move the ticket out of the column and back.

If Ticketer stops while it starts one, it can't know whether that worked. It then says so, and starts
no second one.

## Know the risks

- **It works as you**, on your computer, with your Claude account and its usage limits. What it may
  do is what Claude's own settings say. Ticketer adds no protection, but it never turns Claude's off:
  `bypassPermissions` can't be chosen.
- **Whoever can write a ticket can tell the agent what to do.** If a plugin or another program makes
  tickets from e-mails or bug reports, read one before you move it.
- **An agent can look like you.** One that moves tickets with the command `ticketer` instead of MCP
  can start further agents. No ticket gets two at once, and there are never more than three.
- **Nobody is watching.** Write what "done" means into the ticket, and read the work before you merge
  it.
