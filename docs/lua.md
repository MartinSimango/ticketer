# Lua Plugins

Ticketer can run your own Lua scripts, called plugins. The daemon runs them,
each in a sandbox of its own.

A plugin can react to changes, work on tickets by itself every now and then, tell
other programs, and offer [actions](lua-api.md#actions) that you or an agent run on a
ticket. [Functions](lua-api.md#functions) lists all it can do. Complete plugins to start from
are in [plugins/](plugins). A script that you only need now and then doesn't have to
be a plugin: see [Running a script once](#running-a-script-once). If all you want is to
run an action when something happens, write a [rule](automations.md) instead.

Two plugins come with Ticketer, and are off until you enable them. [refine](refine.md) lets a coding
agent find out what a rough ticket needs, and [start-agent](start-agent.md) lets it work on a ticket
that you move to In Progress.

New to this? [Your First Plugin](first-plugin.md) goes step by step.

## Files

```
~/.ticketer/
  config.lua              settings for your plugins
  plugins/
    notify.lua            a plugin in one file
    standup/init.lua      a plugin in a directory
    standup/lib/dates.lua a module of it: require("lib.dates")
```

`TICKETER_CONFIG_DIR` picks another directory. All of it is optional, and
Ticketer never changes these files. Your tickets are in `~/.ticketer` too; see
[Settings and Data](settings.md). Files and directories whose name starts with a dot
are ignored.

`require` only finds modules in the plugin's own directory. A link that leads
out of it doesn't work.

## A plugin

```lua
ticketer.plugin{
  name = "notify",
  description = "Posts each new ticket to our chat",
  permissions = { "tickets:read", "network:hooks.example.com" },
}

ticketer.on("ticket.created", function(event)
  assert(ticketer.webhook.post("https://hooks.example.com/tickets", {
    channel = ticketer.config.channel,
    text = "New: " .. event.data.ticket.title,
  }))
end)
```

`ticketer.plugin{...}` has to be the first statement. It is optional: without
it, the plugin has the name of its file or directory, and no permissions. Its
values must be written out, because Ticketer reads them **without running the
script**. Nothing in a plugin runs before you have enabled it.

Put this in `~/.ticketer/plugins/notify.lua`, and enable it:

```
$ ticketer plugin enable notify
notify: Posts each new ticket to our chat

The plugin notify, plugins/notify.lua, asks to:
  - send anything it can read to hooks.example.com, on ports 80 and 443 (network:hooks.example.com)
  - read all tickets, and see each change to them (tickets:read)
Whoever can change this file can use what you grant, without you being asked again.
Enable it? [y/N]
```

`description` says in one line, of up to 200 characters, what the plugin is for. It is
shown before you enable the plugin, and in `ticketer plugin list`. Ticketer doesn't
check it: what the plugin may do is in its permissions alone.

A name has up to 64 letters, digits, dots, dashes and underscores. If two files
use the same name, the one you enabled keeps it. A file of yours takes the place of a
built-in plugin with that name.

| Always there | |
| --- | --- |
| `ticketer.config` | The plugin's own settings from `config.lua`, or an empty table |
| `ticketer.log.info`, `.warn`, `.error` | Write to the daemon's log, with the plugin's name. `print` is the same as `info` |

The log is `logs/ticketer.log` in the data directory. A message is cut off after
2 KiB. A plugin can write 50 at once and 5 a second after that; the log says how
many were dropped. Ticketer itself keeps ticket contents out of its log, and
what you log is up to you. The message of an error that your script throws is
logged too, so don't put a ticket's text or a secret address in it.

## Commands

| Command | |
| --- | --- |
| `ticketer plugin list` | The plugins, their state, what they ask for and what is wrong |
| `ticketer plugin enable <plugin>` | Show the permissions, ask, and load it |
| `ticketer plugin disable <plugin>` | Stop it at once, until it is enabled again |
| `ticketer plugin reload [plugin]` | Load it again after a change, or all plugins |
| `ticketer run <script>` | Run a script that isn't a plugin, [once](#running-a-script-once) |

All take `--json`. `enable` and `reload` exit with 1 if the plugin doesn't work.

Without a terminal, `enable` can't ask. Then name exactly what the plugin asks for,
or it is refused: `--allow tickets:read --allow network:hooks.example.com`, or
`--allow none` if it asks for nothing.

Agents can't do any of this over MCP. They can only see and run the actions of
plugins that you enabled.

## Settings

`config.lua` returns a table with a table for each plugin, by name:

```lua
return {
  notify = { channel = "#dev" },
}
```

It runs in the same sandbox, without any permissions and without
`ticketer.config`. A plugin sees only its own table. If there is a mistake in
`config.lua`, no plugin is loaded until it is corrected; those that are running
go on as they were.

## Permissions

| Permission | |
| --- | --- |
| `tickets:read`, `tickets:write` | Tickets, and the events about them |
| `projects:read`, `projects:write` | Projects and their columns |
| `network:<host>` | Requests to exactly this host, on ports 80 and 443 |
| `network:<host>:<port>` | Requests to this host on this port only |
| `agents:start` | [Start a coding agent](lua-api.md#agents) on a ticket, in a source of its project |

There are no wildcards: `network:example.com` doesn't cover `api.example.com`.

You grant permissions by enabling the plugin, after seeing its list. A plugin
that asks for nothing has to be enabled too. What you decided is in
`config/plugins.json` in the data directory, out of reach of plugins.

- **It asks for more than you granted:** it stops at the next reload, also the
  version that was running, until you enable it again.
- **It asks for less:** it goes on, with less.
- **Only its code changes:** it goes on. You granted the permissions to the
  file, not to one version of it. So enable only plugins whose author, and
  whoever else can write to the directory, you trust with those permissions.
- **Another file takes over its name:** it gets nothing until you enable it.

A function that needs a permission the plugin doesn't have throws an error that
names it.

## Loops

A plugin gets events about its own changes too, and two plugins can react to
each other. Ticketer counts: a change by a person or agent has depth 0, a
plugin's reaction to it depth 1, a reaction to that depth 2, and so on. **5 is
the most.** The next change is refused: the function returns `nil` and a message,
and the error is in the log and in the plugin's status. The plugin goes on, and
still gets every event.

What a plugin does on a timer or while it loads has depth 1, and so has an action
that a person or agent runs.

The limit is a safety net, and it can't catch everything. It ends a chain, but
doesn't count how many changes each step makes. It also can't see that a timer
finishes what an event started, or that another program answers a request by
changing something. So look at `event.origin` or `event.depth` yourself:

```lua
ticketer.plugin{ permissions = { "tickets:read", "tickets:write" } }

ticketer.on("ticket.updated", function(event)
  if event.depth > 0 then
    return -- only react to people and agents
  end
  local ticket = event.data.ticket
  local title = ticket.title:gsub("%s+", " ")
  assert(ticketer.ticket.update(ticket.id, { title = title }))
end)
```

## Running a script once

`ticketer run` sends a script to the daemon, which runs it once and gives back what
it logged:

```bash
ticketer run ./todo.lua --allow tickets:read
```

```lua
-- ticketer run --allow tickets:read
for _, ticket in ipairs(assert(ticketer.ticket.list{ status = "todo" })) do
  print(ticket.id, ticket.title)
end
```

`print` and `ticketer.log.info` go to stdout, warnings and errors to stderr. If the
script throws an error, that is printed last, and the command exits with 1. What the
script did before stays done. Use `-` to read the script from stdin.

- It has only the permissions that you give with `--allow`, one for each, and none
  without. There is nothing to enable, and nothing of it stays.
- It has the sandbox and the [limits](#limits) of a plugin, such as 5 seconds. At
  most 4 scripts run at once.
- It has no `ticketer.on`, `ticketer.timer.every` or `ticketer.action.register`,
  because nothing could call it later, no `ticketer.plugin{...}` and no modules, and
  `ticketer.config` is empty. It can't reach plugins or their settings.
- What it changes has the `origin` `script` and depth 1. Plugins get those events.
- What it logs is only given to you, and not written to the daemon's log. After 1
  MiB or 10,000 messages the rest is left out, and it says so.

## Reloading

Ticketer doesn't watch the files: changes are used after `ticketer plugin reload`,
or a restart of the daemon. The new version is loaded completely, then the old one is stopped
and the new one takes over. If the new version has an error, the old one keeps
running and the plugin's status says what is wrong. A plugin whose file is gone
is stopped. A function that is running may finish first, unless you disable the
plugin.

Global variables start empty after a reload.

## Limits

| | |
| --- | --- |
| Time | 5 seconds for each call, loading included. `pcall` can't catch it |
| Failures | After 5 calls in a row that fail, the plugin is stopped until it is reloaded. Another try with the same event doesn't count |
| Chain of reactions | 5; see [Loops](#loops) |
| Timers | 16, each from 5 seconds to 30 days |
| Actions | 50; 64 KiB as JSON each for `config` and the result |
| A request | 4 seconds, 5 MiB; 64 KiB of the answer |
| A table given to a function | 5 MiB as JSON, 100,000 items, 32 tables inside each other |
| Waiting calls | 32; more are refused. An action is given up after 25 seconds, waiting included |
| Call depth | 200, and 50 coroutines inside each other |
| Blocks and expressions inside each other | 200 |
| A script file | 256 KiB, and 16,384 different names, numbers and texts |
| A text | 8 MiB |
| A list | about 4 million items |
| Memory | See below |

### What the limits don't do

**There is no hard limit on memory.** The Lua engine doesn't count what a script
uses, and plugins share the daemon's memory. Instead, Ticketer checks about
every 10 ms during a call how much the whole daemon grew. Above 512 MB it ends
the call and stops the plugin. That catches a plugin that collects data in a
loop. It has gaps:

- A plugin can use a lot between two checks, or keep a little less than the limit
  from every call. If the computer runs out of memory, the daemon can be killed.
- Something else in the daemon may be what grew. Then the plugin is stopped
  without being at fault.

**A call can't always be ended.** Lua code, and the functions listed above, stop
when their time is up. A function of Ticketer's own that hangs may not. One
second later the plugin is given up: it is stopped, and everything else goes on,
but the hanging call keeps its memory until it returns.

**The sandbox is not a wall between programs.** It limits what a script can
reach. A mistake in the engine or in Ticketer could still let it do more, since
plugins run inside the daemon. Don't enable a plugin you have a reason to
distrust.
