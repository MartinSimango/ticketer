# Your First Plugin

In about twenty minutes you write a plugin that creates a ticket "Write a test for ..."
whenever a bug is done. You don't have to know Lua: everything this plugin needs is
explained here.

**Rule or plugin?** A [rule](first-automation.md) runs one action when something happens.
A plugin is a small program, so it can decide, put texts together and do several things.
If a rule is enough, take the rule.

You need a running Ticketer and a project with the key `WEB`. The
[Quick Start](quick-start.md) makes one.

## The Lua you need

```lua
local name = "Ada"                   -- a value with a name
local text = "Hello " .. name        -- .. joins texts
local ticket = { title = "A bug" }   -- a table: values with names
local title = ticket.title           -- reads one of them

local function greet(who)            -- something to do later
  if who == "Ada" then               -- == compares, ~= means "is not"
    return "Hello " .. who
  end
end
```

What follows `--` is a comment.

## 1. Say something

The smallest plugin writes a line to the log when a ticket is created. Make the folder:

```bash
mkdir -p ~/.ticketer/plugins
```

Then save this as `~/.ticketer/plugins/followup.lua`:

```lua
ticketer.plugin{
  name = "followup",
  description = "Writes a follow-up ticket for each new one",
  permissions = { "tickets:read" },
}

ticketer.on("ticket.created", function(event)
  local ticket = event.data.ticket
  ticketer.log.info("New ticket: " .. ticket.id)
end)
```

- `ticketer.plugin` comes first. It has the plugin's name, what it is for, and what it needs: to see
  tickets.
- `ticketer.on` says: when a ticket is created, run this function. `event` tells what
  happened, and `event.data.ticket` is the ticket.

Enable it, and answer `y`:

```bash
ticketer plugin enable followup
ticketer ticket create WEB "Hello plugin"
grep "New ticket" ~/.ticketer/logs/ticketer.log
```

The last command finds your line, with the id of the ticket.

## 2. Make it useful

Now it creates the follow-up ticket. Replace everything in the file:

```lua
ticketer.plugin{
  name = "followup",
  description = "Writes a follow-up ticket for each new one",
  permissions = { "tickets:read", "tickets:write" },
}

local function create_followup(ticket)
  return ticketer.ticket.create{
    project = ticket.project_id,
    title = "Write a test for: " .. ticket.title,
    status = "todo",
  }
end

ticketer.on("ticket.moved", function(event)
  local ticket = event.data.ticket
  if ticket.type == "bug" and event.data.to == "done" and event.data.from ~= "done" then
    assert(create_followup(ticket))
  end
end)
```

- `create_followup` creates a ticket in the same project.
- `ticket.moved` also happens when you move a ticket up or down in its column. So the
  `if` asks for a bug that comes into `done` from another column.
- `assert` turns a failure into an error. Ticketer then notes it, and tries again later.

Reload the plugin:

```
$ ticketer plugin reload followup
The plugin followup is now: needs permission
ticketer: the plugin followup asks for something you didn't grant, so it doesn't run. "ticketer plugin enable followup" shows what
```

That is right: it wants to change tickets now, and you only allowed it to read them.
Enable it again, and create a bug:

```bash
ticketer plugin enable followup
ticketer ticket create WEB "The cart is empty" --type bug --status todo
```

Open the board with `ticketer open`, and drag the bug to Done. "Write a test for: The cart
is empty" appears in Todo.

## 3. Add a setting

Perhaps you want the new tickets in the backlog. Settings are in a file of their own,
`~/.ticketer/config.lua`, with a part for each plugin:

```lua
return {
  followup = { column = "backlog" },
}
```

Use it in the plugin, with `todo` if there is no setting. Add the first line above
`create_followup`, and change `status` in it:

```
local column = ticketer.config.column or "todo"
...
    status = column,
```

After `ticketer plugin reload followup`, new follow-ups go to the backlog.

## 4. Let your agent use it

An action is something to do with a ticket when somebody asks for it. Add this at the
end of the file, and reload:

```lua
ticketer.action.register("followup.create", function(ticket)
  return create_followup(ticket)
end)
```

A [connected agent](agents.md) can run it at once. Ask it: *"Run followup.create on the
ticket Hello plugin."* It creates the follow-up, although that ticket isn't a bug.

## The whole plugin

```lua
ticketer.plugin{
  name = "followup",
  description = "Writes a follow-up ticket for each new one",
  permissions = { "tickets:read", "tickets:write" },
}

local column = ticketer.config.column or "todo"

local function create_followup(ticket)
  return ticketer.ticket.create{
    project = ticket.project_id,
    title = "Write a test for: " .. ticket.title,
    status = column,
  }
end

ticketer.on("ticket.moved", function(event)
  local ticket = event.data.ticket
  if ticket.type == "bug" and event.data.to == "done" and event.data.from ~= "done" then
    assert(create_followup(ticket))
  end
end)

ticketer.action.register("followup.create", function(ticket)
  return create_followup(ticket)
end)
```

## When it doesn't work

`ticketer plugin list` shows each plugin and its last error, with the line it is in.

| What you see | What to do |
| --- | --- |
| `disabled` | Nothing runs before `ticketer plugin enable followup` |
| `needs permission` | It asks for more than before. Enable it again |
| `has no permission "tickets:write"` | Add it to `permissions` at the top, then enable it again |
| `syntax error near ...` | Often an `end`, a `)` or a comma is missing, in that line or one before it. The version from before goes on |
| It runs, but nothing happens | Did you reload it? If so, write what you see to the log: `ticketer.log.info(ticket.type)` |

`ticketer plugin disable followup` stops it at once.

## Let an agent write the next one

An agent that can edit files can write plugins for you. It needs the documentation:

> Read https://martinsimango.github.io/ticketer/lua-api.md and
> https://martinsimango.github.io/ticketer/lua.md. Then write a Ticketer plugin in
> ~/.ticketer/plugins that puts the label "old" on tickets that have been in Todo for
> two weeks. Don't enable it. I will read it first.

Read what it wrote, and enable it yourself.

## Next

- [Lua Plugins](lua.md): files, permissions, limits, and how to run a script once
- [Lua API](lua-api.md): every function and event
- [Complete plugins](plugins) to start from
