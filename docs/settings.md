# Settings and Data

## Data folder

Everything is in one folder: `~/Library/Application Support/Ticketer` on macOS,
and `$XDG_DATA_HOME/Ticketer` or `~/.local/share/Ticketer` on Linux.

| File                    | What it is                                                  |
|-------------------------|-------------------------------------------------------------|
| `ticketer.db`           | Your tickets. Stop the daemon before you copy it, and copy `ticketer.db-wal` too if there is one |
| `config/settings.json`  | The settings                                                |
| `config/plugins.json`   | Which plugins you allowed, and what                         |
| `config/automations.json` | The same for files with automation rules                  |
| `logs/ticketer.log`     | The log. It never holds ticket contents                     |
| `logs/stderr.log`       | The errors that ended a background daemon                   |

One data folder has at most one daemon.

## Settings

The port, database file and allowed origins can be set on the Settings page of the
web UI, or with `PATCH /api/v1/settings`. Changes need a restart. These variables
win over the settings:

| Variable                        | Default                             | What it sets                |
|---------------------------------|-------------------------------------|-----------------------------|
| `TICKETER_PORT`                 | `7331`                              | Port, always on 127.0.0.1   |
| `TICKETER_DATA_DIR`             | see above                           | Data folder                 |
| `TICKETER_CONFIG_DIR`           | `~/.config/ticketer`                | Your [Lua plugins](lua.md), their settings, and your [automation rules](automations.md) |
| `TICKETER_DATABASE`             | `ticketer.db` in the data folder    | Database file               |
| `TICKETER_ALLOWED_ORIGINS`      | none                                | Other web origins that may use the API, separated by commas |
| `TICKETER_LOG_LEVEL`            | `info`                              | `debug`, `info`, `warn` or `error` |
| `TICKETER_EVENT_RETENTION_DAYS` | `30`                                | How long events are kept    |
| `TICKETER_SERVER`               | the local daemon                    | Address the commands use    |
