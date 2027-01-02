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
| `Enter`, `Space` or `v`          | Open the ticket                                          |
| `e`                              | Edit the ticket                                          |
| `/`                              | Search the tickets                                       |
| `n`                              | Create a ticket in this column                           |
| `s`                              | Stop the agent that is at work on the ticket (confirms with `y`/`n`) |
| `d`                              | Delete the ticket (confirms with `y`/`n`)                |
| `b`                              | Switch between the board and the backlog, which has the columns kept off the board |
| `p`                              | Switch project                                           |
| `r`                              | Refresh                                                  |
| `?`                              | Help                                                     |
| `q` or `Ctrl+C`                  | Quit; pending changes are saved first                    |

A card says if an agent works on its ticket, with `▶ works` or `▶ refines`, or
waits for you, with `? asks you`. The open ticket names the agent.

## An open ticket

A ticket opens in a window over the board, with its description as Markdown: headings,
lists, checkboxes, quotes, code and links. Tables and HTML show as they were written.
`↑/↓` and `PgUp`/`PgDn` scroll, `Enter` or `e` edits the ticket, `<` `>` move it, `d`
deletes it, and `Esc` closes it. In a terminal smaller than 50 by 14 it fills the screen.

## Search

`/` finds tickets of the project while you type, on the board and in the backlog. It
looks in the ID, title, description and labels. `↑/↓` chooses one and `Enter` opens it.
`Esc` goes back to what you found, and then to the board, where the cursor is on the
ticket you opened. To search all projects, use [`ticketer ticket search`](cli.md#tickets).

## The ticket form

In the ticket form, `Tab` and `Shift+Tab` or `↑/↓` move between the fields, and
`←/→` changes an option. `Enter` goes to the next field and saves on the last
one, but starts a new line in the description. `Ctrl+S` saves, and `Esc` cancels.
