# Settings and Data

## Data folder

Everything is in one folder, `~/.ticketer`:

| File                    | What it is                                                  |
|-------------------------|-------------------------------------------------------------|
| `ticketer.db`           | Your tickets. Stop the daemon before you copy it, and copy `ticketer.db-wal` too if there is one |
| `config/settings.json`  | The settings                                                |
| `config/plugins.json`   | Which plugins you allowed, and what                         |
| `config/automations.json` | The same for files with automation rules                  |
| `config.lua`            | The settings of your [plugins](lua.md). You write this file |
| `plugins/`, `automations/` | Your [plugins](lua.md) and [automation rules](automations.md) |
| `logs/ticketer.log`     | The log. It never holds ticket contents                     |
| `logs/stderr.log`       | The errors that ended a background daemon                   |
| `bin/ticketer`          | The program, if you used the [install script](installation.md) |

One data folder has at most one daemon.

## Upgrading from 0.1

Ticketer 0.1 kept its data in `~/Library/Application Support/Ticketer` on macOS, and in
`$XDG_DATA_HOME/Ticketer` or `~/.local/share/Ticketer` on Linux. The first time a newer
daemon starts, it moves the database and the settings to `~/.ticketer`:

```bash
ticketer daemon restart
```

- Upgrade the app and the program together. Version 0.1 doesn't look in `~/.ticketer`,
  so it would show an empty board.
- The old logs stay behind, and you can delete them. So does `tickets.db`, which belongs
  to the app that Ticketer was before 0.1. Ticketer never changes that file.
- Plugins and rules in `~/.config/ticketer` stay there, and are used as long as
  `~/.ticketer` has none.
- Nothing is moved if you set `TICKETER_DATA_DIR` or `TICKETER_DATABASE`, if the database
  is a symbolic link, or if the two folders are on different disks.

## Settings

The port, database file and allowed origins can be set on the Settings page of the
web UI, or with `PATCH /api/v1/settings`. Changes need a restart. These variables
win over the settings:

| Variable                        | Default                             | What it sets                |
|---------------------------------|-------------------------------------|-----------------------------|
| `TICKETER_PORT`                 | `7331`                              | Port, always on 127.0.0.1   |
| `TICKETER_DATA_DIR`             | `~/.ticketer`                       | Data folder                 |
| `TICKETER_CONFIG_DIR`           | `~/.ticketer`                       | Where `config.lua`, `plugins` and `automations` are: your [Lua plugins](lua.md), their settings, and your [automation rules](automations.md) |
| `TICKETER_DATABASE`             | `ticketer.db` in the data folder    | Database file               |
| `TICKETER_ALLOWED_ORIGINS`      | none                                | Other web origins that may use the API, separated by commas |
| `TICKETER_LOG_LEVEL`            | `info`                              | `debug`, `info`, `warn` or `error` |
| `TICKETER_EVENT_RETENTION_DAYS` | `30`                                | How long events are kept    |
| `TICKETER_CLAUDE`               | looks in the usual places           | The full path of `claude`, to [start it from a ticket](start-agent.md) |
| `TICKETER_CODEX`, `TICKETER_OPENCODE`, `TICKETER_GEMINI`, `TICKETER_COPILOT`, `TICKETER_CURSOR` | looks in the usual places | The same for [the other agents](start-agent.md#choose-an-agent); the last is the path of `cursor-agent` |
| `TICKETER_SERVER`               | the local daemon                    | Address the commands use    |
