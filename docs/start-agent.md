# Start an Agent from a Ticket

Move a ticket to In Progress, and a coding agent starts to work on it: in the right folder, with a
model that fits the effort. A plugin does that, called `start-agent`. It comes with Ticketer and
**is off until you enable it**.

It works on macOS and Linux, with [the agent that you choose](#choose-an-agent).

## Set it up

1. **Choose an agent**, and do [what it needs](#choose-an-agent): a login, trust in the folder, and
   permission to work. Ticketer can't do that for you.

2. **Say where the code is**, with a [source](sources.md):

   ```bash
   ticketer source add WEB ~/code/shop
   ```

3. **Name the agent and the projects**, in `~/.ticketer/config.lua`. Both are required: Ticketer
   assumes no agent, and there is no "all" for projects.

   ```lua
   return {
     ["start-agent"] = {
       agent = "codex",
       projects = { "WEB" },
     },
   }
   ```

4. **Enable it.** You see what it may do first:

   ```bash
   ticketer plugin enable start-agent
   ```

Now drag a ticket to In Progress. Open it again, or run `ticketer ticket show WEB-001`, to see
what was started, or why nothing was.

## See what agents do, and stop them

A ticket shows when an agent is at work on it, or needs you: on its card in the web UI and in
the [terminal](terminal-ui.md), and in full when you open it. For all of them:

```bash
ticketer agent list            # those at work, and those that wait for you
ticketer agent list --all      # also how the last one of each ticket ended
ticketer agent stop WEB-001    # end it; what it changed stays, and so does its session
ticketer agent attach WEB-001  # open its session in this terminal
```

You can also stop an agent in the ticket itself, or with `s` in the terminal UI. Agents can't
stop each other over MCP.

- **Only Claude can be joined while it works.** The others would get two programs writing to one
  session, so `attach` waits for you to stop them or for their end.
- The ticket also shows how many [tokens](tokens.md) its agents used.
- Ticketer looks every few seconds, and every 15 seconds for Claude.
- "Finished" means that the agent's turn is over, not that the work is good.
- If an agent ends while Ticketer isn't running, you see that it ended, but not how.
- Once its turn is over, Ticketer doesn't follow what you do in its session.

## Choose an agent

`agent` names it, for all tickets or for those of one effort. Each effort can have a model too:

```lua
return {
  ["start-agent"] = {
    projects = { "WEB" },
    agent = "codex",
    low  = { effort = "low" },
    high = { agent = "claude", model = "opus", effort = "high" },
  },
}
```

| `agent` | Program | Tried with | Can [refine](refine.md) |
| --- | --- | --- | --- |
| `claude` | `claude`, with `claude --bg` | 2.1.358 | Yes |
| `codex` | `codex` | codex-cli 0.166.0 | Yes |
| `opencode` | `opencode` | 2.1.0 | Yes |
| `gemini` | `gemini` | 0.74.1, options only: never run with an account | No |
| `copilot` | `copilot` | 1.0.129, options only: never run with an account | No |
| `cursor` | `cursor-agent` | 2026.12.29, options only: never run with an account | No |

Treat the last three as untried: nobody has seen them work on a ticket.

Each needs your login, and permission to do the work without asking, since **nobody is watching**.
Ticketer never passes an option that turns approvals or a sandbox off. What your own settings of
the agent allow is what it may do.

| Agent | Connect Ticketer | Trust the folder | Permissions that work needs |
| --- | --- | --- | --- |
| `claude` | [Add the MCP server](agents.md#claude-code) | Run `claude` once in it | What your settings don't allow waits for you to attach and answer. `permission_mode` can allow more |
| `codex` | Nothing to do | Run `codex` once in it | `sandbox_mode = "workspace-write"` in `~/.codex/config.toml`. Without it, it can only read |
| `opencode` | Nothing to do | Nothing to do | Its default allows edits and commands. What your settings make it ask for is refused |
| `gemini` | [Add the MCP server](agents.md#gemini-cli) for your user | Run `gemini` once in it | Allow editing and the commands it needs in its settings and policies |
| `copilot` | Nothing to do | Run `copilot` once in it | It refuses what no rule allows. `COPILOT_ALLOW_ALL`, set for the daemon, allows all: know what that means |
| `cursor` | [Add the MCP server](agents.md#cursor) and run `cursor-agent mcp enable ticketer` | Run `cursor-agent` once in it | Allow them in `~/.cursor/cli-config.json` |

A worktree of Ticketer's is a new folder. If your agent asks you to trust each folder, trust
`~/.ticketer/worktrees`, or set `worktree = false`.

Claude has a background service of its own. Ticketer starts each of the others as a process, which goes
on if Ticketer stops, and writes to `~/.ticketer/agents/` for 14 days. While the process runs, the
agent is at work. When it has ended, its turn is over. Such an agent can't ask for permission on the way: what
it isn't allowed to do, it does without.

The ticket shows the command that opens the session, such as `codex resume <id>`. Wait until the
agent has finished before you use it.

An agent counts as started a few seconds after it runs. If it fails later, such as with a model
that your account doesn't have, the ticket shows its last words, and its file in
`~/.ticketer/agents/` has all of them.

With `worktree` on, Ticketer makes the worktrees of all but Claude itself, in `~/.ticketer/worktrees/WEB-001`, on the
branch `ticketer/WEB-001`, from what your source has checked out. Codex gets Git's `objects`,
`refs` and `logs` folders as writable too, so that it can commit; your own `writable_roots` don't
count in such a run. To remove a worktree, use `git worktree remove`.

## With Claude Code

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

### Where its work is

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
| `agent` | `claude`, `codex`, `opencode`, `gemini`, `copilot` or `cursor`. Required, here or for every effort |
| `permission_mode` | Claude only: `acceptEdits`, `auto`, `dontAsk`, `manual` or `plan`, for all tickets of the `agent` next to it |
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
