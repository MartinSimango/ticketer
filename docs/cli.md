# Command Line

Work with projects, columns and tickets from the terminal or from scripts.

## Examples

```bash
ticketer ticket create WEB "Release notes" --status todo --description-file notes.md
git log -1 --format=%b | ticketer ticket create WEB "Review this" --description-file -
ticketer ticket list --project WEB --status todo
ticketer ticket search login
ticketer ticket show WEB-001
ticketer ticket update WEB-001 --assignee Ada --label auth,urgent
ticketer ticket move WEB-001 in_progress --position 0
ticketer ticket delete WEB-003
ticketer ticket list --project WEB --json | jq -r '.[].title'
```

`update --label` replaces all labels. `move` puts the ticket at the end of the
column unless you give a position. `delete` asks first.

## Commands

Those for the background process are on [The Daemon](daemon.md).

| Command                                          | What it does                                        |
|--------------------------------------------------|-----------------------------------------------------|
| `ticket list`, `search <text>`                   | Find tickets, with `--project`, `--status` and `--label` |
| `ticket show <ticket>`                           | One ticket with its description                     |
| `ticket create <project> <title>`                | Create one; a flag for every other field            |
| `ticket update <ticket>`                         | Change the fields given as flags                    |
| `ticket move <ticket> <column>`                  | Move to a column, or `--position` in it             |
| `ticket delete <ticket>`                         | Delete it                                           |
| `project list`, `create <key> <name>`, `show <project>`, `rename <project> <name>`, `delete <project>` | Projects |
| `column list <project>`, `create <project> <name>`, `rename <project> <column> <name>`, `move <project> <column> <position>`, `show` or `hide <project> <column>`, `delete <project> <column>` | A project's columns; `hide` keeps one off the board, and `delete --move-to` keeps the tickets |
| `label list`                                     | Labels with their ticket counts                     |
| `webhook list`, `show`, `create`, `update`, `delete`, `test`, `deliveries`, `redeliver` | See [Webhooks](webhooks.md) |
| `plugin list`, `enable`, `disable`, `reload`     | See [Lua plugins](lua.md)                     |
| `automation list`, `enable`, `disable`, `reload`, `history` | See [Automation rules](automations.md) |
| `run <script>`                                   | Run a Lua script once; see [Lua plugins](lua.md) |
| `tui`                                            | The board in the terminal; see [Terminal UI](terminal-ui.md) |
| `open`                                           | Open the web UI in the browser                      |
| `link`                                           | Put this `ticketer` on your PATH, in `~/.local/bin` or `--dir` |

`ticketer help <command>` lists the flags.

## In scripts

- `--json` prints exactly the API's JSON on stdout, and errors on stderr as
  `{"code", "message", "fields"}`. A delete prints what it deleted.
- Deletes ask for confirmation. Without a terminal, as in scripts, they fail
  unless you use `--yes`.
- `--server <address>` or `TICKETER_SERVER` picks another address than the local
  daemon's.
- The exit code is 0 if all is well, 1 for an error, 2 for a wrong command line,
  3 if something doesn't exist and 4 if the daemon can't be reached.
- Tables leave out control characters in ticket text, which could mislead you.

## Completion

For completion of commands, ticket ids, projects and columns, load the output of
`ticketer completion zsh` (or `bash`, `fish`) when your shell starts;
`ticketer completion zsh -h` says how.
