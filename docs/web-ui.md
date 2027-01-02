# Web UI

```bash
ticketer open
```

This opens the board, http://127.0.0.1:7331, in your browser. The daemon serves it, so
there is nothing else to start.

## Pages

| Page                      | What it shows                                               |
|---------------------------|-------------------------------------------------------------|
| `/projects/WEB`           | The board. Drag tickets, group them by label, filter by label, and change the columns and [sources](sources.md) |
| `/projects/WEB/backlog`   | The columns that are kept off the board, as a list          |
| `/projects/WEB/labels`    | The tickets by label                                        |
| `/search?q=login`         | Search; the box in the sidebar searches the current project |
| `/settings`               | Light or dark, port, database file and allowed origins      |

The **⋯** button on a card moves it without dragging: up, down or to another column. It
works from the keyboard too.

A card shows when an agent is at work on its ticket or needs you, and when the ticket is
[refined](refine.md). Open the ticket to see how the agent ended and how many [tokens](tokens.md) it used, to copy the command that opens its
session, or to [stop it](start-agent.md#see-what-agents-do-and-stop-them).

The web UI is light or dark like your system. Settings can fix it to one of them, for that
browser only.

Open pages follow what others do. After the daemon was away, they catch up by
themselves.
