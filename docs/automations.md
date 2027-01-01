# Automation Rules

A rule says: when this happens, and these conditions hold, run that action. For
example: when a bug is created, assign it to Ada.

What an action does is not a rule's business. Ticketer has [three of its
own](#actions), and [plugins](lua-api.md#actions) can offer more.

New to this? [Your First Automation](first-automation.md) goes step by step.

## A rule

Put this in `~/.ticketer/automations/triage.lua`:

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

Then enable it:

```
$ ticketer automation enable triage
The automation triage, automations/triage.lua, asks to:
  - read all tickets, and see each change to them (tickets:read)
  - create, change and move tickets in all projects (tickets:write)
Whoever can change this file can use what you grant, without you being asked again.
Enable it? [y/N]
```

| Field | |
| --- | --- |
| `name` | Up to 64 letters, digits, dots, dashes and underscores. Unique in the file |
| `on` | An [event](lua-api.md#events), such as `ticket.moved` |
| `when` | [Conditions](#conditions). Optional |
| `run` | An [action](#actions) |
| `config` | What the action needs to know. A table with fixed values |

A file is an automation. It has the name of the file, and up to 100 rules, which
run in their order. Each rule runs whatever comes of the others. A directory with
an `init.lua` works too, as for plugins.

## Commands

| Command | |
| --- | --- |
| `ticketer automation list` | The automations with their rules, and what is wrong |
| `ticketer automation enable <automation>` | Show the permissions, ask, and load it |
| `ticketer automation disable <automation>` | Stop it at once, until it is enabled again |
| `ticketer automation reload [automation]` | Load it again after a change, or all automations |
| `ticketer automation history [automation]` | What the rules did, newest first |

All take `--json`. `enable` and `reload` exit with 1 if a rule can't work. `history`
takes `--rule`, `--status`, `--limit` and `--before`. The HTTP API has the same under
`/api/v1/automations` and `/api/v1/automation-runs`. Agents can do none of this over
MCP.

## Conditions

A table with one or more of these. All have to fit. Each can be a text, or a list of
which one has to fit: `priority = { "high", "urgent" }`.

| Field | Fits if | For |
| --- | --- | --- |
| `project` | it happened in the project with this key | all events |
| `from`, `to` | the ticket left, or came into, the column with this slug | `ticket.moved` |
| `type`, `priority`, `effort` | the ticket has it | `ticket.*` |
| `label` | the ticket has it, in any case | `ticket.*` |

- The ticket is as it was right after the change; for `ticket.deleted`, right before it.
- With `from` or `to`, a move inside a column never fits. Without both,
  `ticket.moved` is also for those.
- A ticket whose effort nobody set has the effort `none`.
- A condition that no event can meet is a mistake, and the file isn't loaded: a field
  with an event it isn't for, an unknown type, priority or effort, an empty list, or the same
  column in `from` and `to`.

For anything else, `when` is a function. It gets the [event](lua-api.md#events), and the
rule runs if it returns anything but `false` or `nil`.

```lua
ticketer.permissions{ "tickets:read", "tickets:write" }

-- Nobody needs a third urgent ticket.
ticketer.automation{
  name = "calm-down",
  on = "ticket.updated",
  when = function(event)
    if event.data.ticket.priority ~= "urgent" or not event.data.previous.priority then
      return false
    end
    local urgent = 0
    for _, ticket in ipairs(assert(ticketer.ticket.list{ project = event.project })) do
      if ticket.priority == "urgent" and ticket.status ~= "done" then
        urgent = urgent + 1
      end
    end
    return urgent > 2
  end,
  run = "ticket.update",
  config = { priority = "high" },
}
```

A condition can look things up, but not change them. It has `ticketer.ticket.get` and
`.list`, `ticketer.project.get` and `.list`, `ticketer.column.list` and `ticketer.log`,
as [plugins do](lua-api.md#functions), with the same permissions, sandbox and
[limits](lua.md#limits). There is no `ticketer.config`. If the function fails, the run
counts as failed and is [tried again](#when-something-fails). After 5 failures in a
row, the whole file is stopped until it is reloaded.

## Actions

| `run` | `config` | For | Permission |
| --- | --- | --- | --- |
| `ticket.move` | `status`, and `position` counted from 0 | `ticket.*`, but not `ticket.deleted` | `tickets:write` |
| `ticket.update` | The fields to change, as for [`ticketer.ticket.update`](lua-api.md#tickets) | `ticket.*`, but not `ticket.deleted` | `tickets:write` |
| `webhook.post` | `url` | all events | `network:<host>` |
| One of a plugin | Whatever the action takes, up to 64 KiB | `ticket.*` | `action:<name>` |

- `webhook.post` sends the event as JSON, as [webhooks](webhooks.md) do, but unsigned.
  The rules for [requests of plugins](lua-api.md#http) hold here too. For a message in
  the form that a chat wants, use an action of a plugin.
- An action of a plugin gets the ticket as it is now, not as it was at the event. After
  `ticket.deleted`, it gets the last state.

## Permissions

They are those of [plugins](lua.md#permissions), and one more. The file asks for them
with `ticketer.permissions{...}`, which has to be its first statement and is read
without running anything. **Nothing in a file runs before you enable it**, and one that
asks for more than you granted stops until you enable it again. What you decided is in
`config/automations.json` in the data directory.

- Every rule needs `tickets:read` for an event about tickets, or `projects:read` for one
  about projects and columns.
- `action:<name>` lets rules run this one action of a plugin. The action can do what
  you granted the plugin, which may be more than what the rule can do.
- A rule that needs something the file doesn't ask for is a mistake: the file isn't
  loaded, and the error says what is missing.
- Don't write a secret address in a rule. Use a [webhook](webhooks.md), or a plugin
  that has it in `config.lua`.

## Mistakes

An unknown event, field or action of Ticketer keeps the file from being loaded, and the
version that ran goes on. Other things come and go: a plugin may be loaded later, and a
column may exist in one project only. So a rule that names one that doesn't exist is
loaded, and `enable`, `reload` and `list` say what is wrong for as long as that is so:

- no running plugin has the action
- there is no such project
- a column in `from`, `to` or `status` doesn't exist in the projects of the rule, or in
  any project if it names none. The column that `ticket.move` moves to has to exist in
  all of them

After a start, the log names the rules that can't work.

## When something fails

A rule that failed is tried again with the same event: after about a second, then after
longer and longer breaks, 10 times in all over about 3 hours. The other rules for the
event don't run again, and later events don't wait. Some failures are final at once,
since trying again can't help: a ticket that is gone, a column that doesn't exist, an
address that isn't allowed, or an answer such as 404.

**A rule that is done with an event never runs for it again**, also not after a restart.
But an action can run twice in two cases, so it should do no harm if it does:

- The daemon ended while the action was at work, or before it could store the result. It
  can't know how far the action got.
- The action failed halfway, or answered too late. What it did stays done.

For each attempt, the rule counts as it is then:

- **You changed it:** the new version is used, its conditions included. If they don't
  hold any more, the run is cancelled.
- **You removed or renamed it:** the run is cancelled. Under its new name, it only runs
  for new events.
- **You disabled the automation, or removed its file and reloaded:** all its waiting
  runs are cancelled. When you enable it again, it starts with what happens from then
  on.
- **The file asks for more than you granted, or failed too often:** everything waits
  until it runs again. So do the events from when the daemon wasn't running.

An attempt may take 25 seconds, waiting for a busy plugin included. An automation deals
with one event at a time.

## History

`ticketer automation history` shows each run: the rule, the event, how it ended, how
long the last attempt took, and what the action returned or why it failed. Events that a
rule didn't match aren't in it.

| Status | |
| --- | --- |
| `running` | At work, or interrupted when the daemon stopped. Then it starts again |
| `retrying` | It failed, and is tried again |
| `succeeded` | |
| `failed` | For good |
| `cancelled` | See above |

The last 500 finished runs of each automation are kept, for as long as events are, 30
days by default. Results and errors can hold ticket contents. They are in the database
and never in the log: 1 KiB of a result, 2 KiB of an error. What a condition prints is
in the log, though.

## Loops

The [limit for plugins](lua.md#loops) holds for rules too: a chain of reactions has at
most 5 changes. What a rule changes has the origin `automation:<file>`, and its depth is
one more than that of the event. What a plugin's action changes has the plugin as its
origin. A rule can leave out reactions with
`when = function(event) return event.depth == 0 end`.

## Examples

### Assign on create

See [above](#a-rule).

### Send a webhook on done

```lua
ticketer.permissions{ "tickets:read", "network:hooks.example.com" }

ticketer.automation{
  name = "tell-about-features",
  on = "ticket.moved",
  when = { to = "done", type = { "story", "epic" } },
  run = "webhook.post",
  config = { url = "https://hooks.example.com/done" },
}
```

If all you want is each ticket that comes into a column, a
[webhook](webhooks.md) does it without a script, and signs what it sends.

### Create a branch on doing

Scripts have no shell, so they can't run `git`. But a plugin can ask the server that has
the repository, if one POST with JSON is all it takes. For GitLab, it is. This is the
plugin, `plugins/gitlab.lua`:

```lua
ticketer.plugin{
  name = "gitlab",
  description = "Makes a GitLab branch for a ticket",
  permissions = { "tickets:read", "network:gitlab.com" },
}

ticketer.action.register("gitlab.create_branch", function(ticket, config)
  local words = ticket.title:lower():gsub("[^a-z0-9]+", "-"):sub(1, 40):gsub("%-$", "")
  local branch = ticket.id:lower() .. "-" .. words
  local answer, err = ticketer.webhook.post(
    "https://gitlab.com/api/v4/projects/" .. config.project
      .. "/repository/branches?private_token=" .. ticketer.config.token,
    { branch = branch, ref = config.base or "main" }
  )
  if not answer then
    return nil, "can't create " .. branch .. ": " .. err
  end
  return { branch = branch }
end)
```

The token is in `config.lua`. Take a project access token with the scope `api`, for this
project only:

```lua
return {
  gitlab = { token = "glpat-secret" },
}
```

And this is the rule, `automations/branches.lua`:

```lua
ticketer.permissions{ "tickets:read", "action:gitlab.create_branch" }

ticketer.automation{
  name = "create-branch",
  on = "ticket.moved",
  when = { project = "WEB", from = "todo", to = "in_progress" },
  run = "gitlab.create_branch",
  config = { project = "12345", base = "main" },
}
```

```
$ ticketer plugin enable gitlab
$ ticketer automation enable branches
```

- GitLab answers 400 if the branch exists already, for example when the ticket goes to
  `in_progress` a second time. The run then fails after its retries, and nothing else
  happens.
- GitHub's API can't be used like this, because it takes the token only in a header, and
  needs the id of a commit first. `ticketer.webhook.post` sends no headers of your own.
  Put a small program of yours in between that knows the token, and have the plugin post
  the ticket's id and title to it, on `http://localhost:8080` for example.
