# Mac App

A window for the daemon's page, with the whole `ticketer` program inside.
[Installation](installation.md#the-mac-app) says how to get it, and why macOS refuses to
open it the first time.

- If the daemon runs, the app opens its page. If not, it offers to start it, and
  if that fails it says why and where the log is.
- Closing the window or quitting the app leaves the daemon running, so agents can
  go on using it. `ticketer daemon stop` stops it.
- If the daemon stops while the app is open, the app offers to start it again. It
  returns to the page you were on once the daemon is back.
- If the running daemon is another version than the one in the app, the app asks
  whether to restart it, once for each pair of versions.
- **Ticketer → Install “ticketer” Command in PATH** links `~/.local/bin/ticketer`
  to the program in the app, like `ticketer link`. It never replaces anything but a
  link to Ticketer.app. The link breaks if you move the app: choose the menu item
  again.
