# MCP Tools

What an [agent](agents.md) can do. A `?` marks an argument that can be left out.

| Tool             | What it does                                    | Arguments |
|------------------|-------------------------------------------------|-----------|
| `list_projects`  | List projects                                   | |
| `create_project` | Create a project                                | `key`, `name` |
| `delete_project` | Delete a project **and all its tickets**        | `id` |
| `list_tickets`   | List tickets                                    | `project?`, `status?`, `label?`, `limit?`, `offset?`, `summary?` |
| `search_tickets` | Search ids, titles, descriptions and labels     | `q`, and those of `list_tickets` |
| `get_ticket`     | Get one ticket                                  | `id` |
| `create_ticket`  | Create a ticket                                 | `project`, `title`, `description?`, `type?`, `status?`, `priority?`, `effort?`, `source?`, `assignee?`, `labels?` |
| `update_ticket`  | Change fields; `labels` replaces all of them    | `id`, `title?`, `description?`, `type?`, `status?`, `priority?`, `effort?`, `source?`, `assignee?`, `labels?` |
| `move_ticket`    | Move to a column, and to a place in it          | `id`, `status`, `position?` |
| `delete_ticket`  | Delete a ticket                                 | `id` |
| `list_labels`    | List labels with counts                         | `project?` |
| `list_columns`   | List a project's columns                        | `project` |
| `list_sources`   | List the folders with a project's [code](sources.md) | `project` |
| `create_column`  | Add a column                                    | `project`, `name`, `on_board?` |
| `update_column`  | Rename, show or hide a column                   | `project`, `slug`, `name?`, `on_board?` |
| `ask_questions`  | Ask you [something](questions.md) about a ticket, to answer later | `id`, `questions` |
| `list_questions` | List what was asked about a ticket, with your answers | `id` |
| `propose_spec`   | Propose a spec for a ticket, for you to approve | `id`, `text` |
| `list_events`    | List what changed                               | `after?`, `type?`, `project?`, `entity_id?`, `limit?` |
| `list_actions`   | List what [plugins](lua-api.md#actions) offer to do with a ticket | |
| `run_action`     | Run one of those on a ticket                    | `action`, `id`, `config?` |

## Backlog or Todo

A new ticket goes in the backlog. Agents are told to put it in `todo` only if it is ready: it says
what has to be true when it is finished, and nothing is left to ask you.

## Values

A project is given by its key (`WEB`) or id (`PROJ-1`). Types are `story`, `task`,
`bug` and `epic`; priorities are `low`, `medium`, `high` and `urgent`; efforts are
`none`, `low`, `medium` and `high`; a status is the slug of one of the project's
columns. A ticket says its effort and its source only if it has one, and `refined` only if its spec was approved. `summary` leaves the descriptions out,
for big projects.
