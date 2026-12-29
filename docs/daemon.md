# The Daemon

The daemon is the part of Ticketer that runs in the background and owns the data. The
web UI, the Mac app, the command line, the terminal UI and your agents all talk to it,
so they always see the same tickets. It listens on http://127.0.0.1:7331, and only on
your own computer.

```bash
ticketer daemon start
ticketer daemon status
```

`ticketer mcp`, which agents use, starts it if needed, and the Mac app offers to. The other
commands need it to run.

## Commands

| Command              | What it does                                                  |
|----------------------|---------------------------------------------------------------|
| `daemon start`       | Start it, unless it runs                                      |
| `daemon status`      | Address, pid, version and uptime; exits with 4 if it doesn't answer |
| `daemon restart`     | Restart it, for example after changing the settings           |
| `daemon stop`        | Stop it                                                       |
| `daemon install`     | macOS: start it now and at every login                        |
| `daemon uninstall`   | Undo that, and stop it                                        |
| `serve`              | Run it in the foreground instead                              |

`start`, `restart` and `status` print the status as JSON with `--json`.

## Start at login

```bash
ticketer daemon install
```

This is for macOS. It creates `~/Library/LaunchAgents/com.ticketer.daemon.plist`, which
runs the `ticketer` you installed from, with the `TICKETER_*` variables set at that
moment. Run it again after moving the program or to change the variables. macOS
then restarts the daemon if it crashes; `stop` stops it until the next `start` or
login.

## If it doesn't start

`ticketer daemon start` says why, and where the log is: `logs/ticketer.log` in the
[data folder](settings.md). If another program uses port 7331, choose another one with
`TICKETER_PORT`; see [Settings](settings.md#settings).
