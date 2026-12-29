# Lua plugins

Ticketer can run your own Lua scripts, called plugins. The daemon runs them,
each in a sandbox of its own.

This is the base: loading, permissions and limits. What a plugin can do with
tickets, events and other services comes with later versions, and so do the
commands to enable, disable and reload one.

## Files

```
~/.config/ticketer/
  config.lua              settings for your plugins
  plugins/
    notify.lua            a plugin in one file
    standup/init.lua      a plugin in a directory
    standup/lib/dates.lua a module of it: require("lib.dates")
```

`TICKETER_CONFIG_DIR` picks another directory. All of it is optional, and
Ticketer never writes there. Files and directories whose name starts with a dot
are ignored.

`require` only finds modules in the plugin's own directory. A link that leads
out of it doesn't work.

## A plugin

```lua
ticketer.plugin{
  name = "notify",
  permissions = { "tickets:read", "network:hooks.example.com" },
}

ticketer.log.info("posting to " .. (ticketer.config.channel or "nowhere"))
```

`ticketer.plugin{...}` has to be the first statement. It is optional: without
it, the plugin has the name of its file or directory, and no permissions. Its
values must be written out, because Ticketer reads them **without running the
script**. Nothing in a plugin runs before you have enabled it.

A name has up to 64 letters, digits, dots, dashes and underscores. If two files
use the same name, the one you enabled keeps it.

| Always there | |
| --- | --- |
| `ticketer.config` | The plugin's own settings from `config.lua`, or an empty table |
| `ticketer.log.info`, `.warn`, `.error` | Write to the daemon's log, with the plugin's name. `print` is the same as `info` |

The log is `logs/ticketer.log` in the data directory. A message is cut off after
2 KiB. A plugin can write 50 at once and 5 a second after that; the log says how
many were dropped. Ticketer itself keeps ticket contents out of its log, and
what you log is up to you.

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

## Reloading

Ticketer doesn't watch the files: changes are used after a reload, or a restart
of the daemon. The new version is loaded completely, then the old one is stopped
and the new one takes over. If the new version has an error, the old one keeps
running and the plugin's status says what is wrong. A plugin whose file is gone
is stopped.

Global variables start empty after a reload.

## The language

Lua 5.1. These are the functions there are:

- `assert`, `error`, `getmetatable`, `ipairs`, `next`, `pairs`, `pcall`,
  `print`, `rawequal`, `rawget`, `rawset`, `require`, `select`, `setmetatable`,
  `tonumber`, `tostring`, `type`, `unpack`, `xpcall`
- `string`, `table`, `math` and `coroutine`, without `string.dump`
- `os.clock`, `os.date`, `os.difftime` and `os.time`

So there are no files, processes, environment variables, `io`, `debug`,
`package`, `load`, `loadstring`, `loadfile` or `dofile`. Differences from
standard Lua:

- `setmetatable` only takes tables, and the metatable of texts is hidden.
- A coroutine can't yield from inside `pcall`, `table.sort`, `string.gsub` or
  another function that isn't written in Lua.
- `string.format` has no `%p` or `*`, and widths of at most two digits.
- A tail call uses up call depth like any other call.

Each plugin has its own globals, and one call to it runs at a time. Plugins
can't reach each other.

## Limits

| | |
| --- | --- |
| Time | 5 seconds for each call, loading included. `pcall` can't catch it |
| Failures | After 5 calls in a row that fail, the plugin is stopped until it is reloaded |
| Waiting calls | 32; more are refused |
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
