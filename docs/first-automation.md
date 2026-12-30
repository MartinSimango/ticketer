# Your First Automation

In about ten minutes you write two rules, watch them work on your board, and break one
on purpose. You don't need to know Lua or any other programming language.

You need a running Ticketer and a project with the key `WEB`. The
[Quick Start](quick-start.md) makes one. Keep the board open while you go on:

```bash
ticketer open
```

## 1. Write a rule

The rule: **when a bug is created, give it a high priority.** Make the folder for it:

```bash
mkdir -p ~/.ticketer/automations
```

Then save this as `~/.ticketer/automations/bugs.lua`:

```lua
ticketer.permissions{ "tickets:read", "tickets:write" }

ticketer.automation{
  name = "bugs-are-important",
  on = "ticket.created",
  when = { type = "bug" },
  run = "ticket.update",
  config = { priority = "high" },
}
```

| | |
| --- | --- |
| `ticketer.permissions` | What the file needs: to see tickets, and to change them |
| `name` | Your name for the rule. The history shows it |
| `on` | What has to happen: a ticket is created |
| `when` | Which tickets it is for: only bugs |
| `run` | What to do: change the ticket |
| `config` | How: set its priority to high |

## 2. Allow it

Nothing in the file runs yet. Enable it:

```
$ ticketer automation enable bugs
The automation bugs, automations/bugs.lua, asks to:
  - read all tickets, and see each change to them (tickets:read)
  - create, change and move tickets in all projects (tickets:write)
Whoever can change this file can use what you grant, without you being asked again.
Enable it? [y/N] y
Enabled the automation bugs. It may: tickets:read, tickets:write
```

`bugs` is the name of the file. You are asked again only if the file wants to do more
than this.

## 3. Watch it work

```bash
ticketer ticket create WEB "The search is slow" --type bug
```

You didn't give a priority, so it would be medium. Look at the ticket in the backlog: it
is high. The history says why:

```bash
ticketer automation history bugs
```

There is one line, with your rule, the ticket and `succeeded`.

## 4. Add a second rule

A file can have many rules. Add this one at the end of `bugs.lua`. It puts each urgent
ticket on the board, instead of in the backlog:

```lua
ticketer.automation{
  name = "urgent-goes-to-todo",
  on = "ticket.created",
  when = { priority = "urgent" },
  run = "ticket.move",
  config = { status = "todo" },
}
```

Ticketer reads the file again when you tell it to:

```bash
ticketer automation reload bugs
ticketer ticket create WEB "The shop is down" --priority urgent
```

The new ticket appears in Todo.

## 5. Break it

Everybody mistypes a name, so see what that looks like. In the second rule, change
`"todo"` to `"to-do"`, and reload:

```
$ ticketer automation reload bugs
The automation bugs is now: running
ticketer: the rule urgent-goes-to-todo of the automation bugs can't work: no project has the column "to-do"
```

Your other rule goes on. A mistake that Ticketer can't make sense of, such as
`on = "ticket.make"`, is different: then the new file isn't used at all, and the version
from before goes on.

If a rule doesn't do what you expect:

| | |
| --- | --- |
| `ticketer automation list` | Is it running, and is something wrong with it? |
| `ticketer automation history bugs` | Did it run, and what did it say? If it isn't there, `on` or `when` didn't fit |

Change it back to `"todo"`, and reload once more.

## 6. Turn it off

```bash
ticketer automation disable bugs
```

It stops at once. The file stays, and `enable` turns it on again.

## Next

- Change the rule: `when` also takes a `project`, and lists such as
  `type = { "bug", "story" }`. [Automation Rules](automations.md) has all of it
- When a rule isn't enough, write [Your First Plugin](first-plugin.md)
