# Web UI

```bash
ticketer open
```

This opens the board, http://127.0.0.1:7331, in your browser. The daemon serves it, so
there is nothing else to start. A program from [`go install`](installation.md#with-go-install)
has no web UI.

## Pages

| Page                      | What it shows                                               |
|---------------------------|-------------------------------------------------------------|
| `/projects/WEB`           | The board. Drag tickets, group them by label, filter by label, and change the columns |
| `/projects/WEB/backlog`   | The columns that are kept off the board, as a list          |
| `/projects/WEB/labels`    | The tickets by label                                        |
| `/search?q=login`         | Search; the box in the sidebar searches the current project |
| `/settings`               | Port, database file and allowed origins                     |

Open pages follow what others do. After the daemon was away, they catch up by
themselves.
