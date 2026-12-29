# Terminal UI

```bash
ticketer tui
```

It needs the daemon, like the other commands. What agents and others change shows
up by itself, without moving you or touching a form you are filling in. If the
daemon stops, the board stays on the screen and it reconnects when it can. A
terminal of 80 by 24 is plenty, and 16 by 6 is the least. `NO_COLOR` works.

## Keys

| Key                              | Action                                                   |
|----------------------------------|----------------------------------------------------------|
| `←/→` or `h`/`l`                 | Move between columns                                     |
| `↑/↓` or `j`/`k`                 | Move between tickets                                     |
| `PgUp`/`PgDn`, `g`/`G` or `Home`/`End` | Move by a screenful; first and last ticket         |
| `<` `>` or `[` `]`               | Move the ticket to the previous or next column           |
| `Enter` or `e`                   | Edit the ticket                                          |
| `v` or `Space`                   | View the ticket with its whole description               |
| `n`                              | Create a ticket in this column                           |
| `d`                              | Delete the ticket (confirms with `y`/`n`)                |
| `b`                              | Switch between the board and the backlog, which has the columns kept off the board |
| `p`                              | Switch project                                           |
| `r`                              | Refresh                                                  |
| `?`                              | Help                                                     |
| `q` or `Ctrl+C`                  | Quit; pending changes are saved first                    |

## The ticket form

In the ticket form, `Tab` and `Shift+Tab` or `↑/↓` move between the fields, and
`←/→` changes an option. `Enter` goes to the next field and saves on the last
one, but starts a new line in the description. `Ctrl+S` saves, and `Esc` cancels.
