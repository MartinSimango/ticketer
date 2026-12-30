# The Daemon

The daemon is the part of Ticketer that runs in the background and owns the data. The
web UI, the desktop app, the command line, the terminal UI and your agents all talk to it,
so they always see the same tickets. It listens on http://127.0.0.1:7331, and only on
your own computer.

```bash
ticketer daemon start
ticketer daemon status
```

`ticketer mcp`, which agents use, starts it if needed, and the desktop app offers to. The other
commands need it to run. Closing the app leaves it running, so your agents can go on.
[CLI Commands](cli.md#daemon) has the rest, such as `restart` and `stop`.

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
