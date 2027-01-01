# Sources

A source says where a project's code is: a folder on your computer and, if you like, the
address of its Git repository. An agent that gets a ticket then knows where to work, and
doesn't have to look for it or ask you. Ticketer can also
[start an agent there](start-agent.md) when you move a ticket.

```bash
cd ~/code/shop
ticketer source add WEB .
ticketer source list WEB
```

In the web UI, **Manage sources** on the board does the same.

Ticketer only remembers the folder. It changes nothing in it, and doesn't read it.

## Several sources

A project can have more than one, such as a web app and its API:

```bash
ticketer source add WEB ~/code/shop --name Shop
ticketer source add WEB ~/code/shop-api --name API --git git@github.com:ada/shop-api.git
ticketer ticket create WEB "Return 404 for unknown orders" --source api
```

Each has a slug, made from its name, and a ticket names its source by that. The slug stays
when you change the name. You can also choose the source when you edit a ticket, in the web
UI and the [terminal UI](terminal-ui.md). With only one source there is nothing to choose:
every ticket is about that one.

## Rules

- The folder has to exist when you add it. If it is gone later, the source stays and says
  so, for example while a drive isn't connected.
- A Git address can't have a password or token in it, since agents get to see it. Git keeps
  those itself.
- Deleting a source forgets it. The folder and the tickets stay, and those tickets then name
  no source.

## Who can do what

Agents can read the sources over MCP, with `list_sources`, and say which one a ticket is
about. Only you can add, change or delete them, because they decide where an agent works.

Changes to sources make no [events](live-events.md), so your folders are never sent to a
[webhook](webhooks.md). The events of a ticket only have the slug.
