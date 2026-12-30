# Installation

Ticketer runs on macOS and Linux. It is one program with everything in it, also the web UI.

## macOS

<div class="app">
  <img src="https://martinsimango.github.io/ticketer/icon-180.png" width="56" height="56" alt="">
  <p><strong>Ticketer for macOS</strong><br>Requires macOS 13 or later</p>
  <a class="download" href="https://github.com/MartinSimango/ticketer/releases/latest/download/Ticketer.dmg">Download</a>
</div>

macOS blocks the app the first time, because Apple hasn't checked it. Choose **Done**, then
click **Open Anyway** in System Settings → **Privacy & Security**.

For the `ticketer` command, choose **Ticketer → Install “ticketer” Command in PATH** in the
app. Or install only the command:

```bash
curl -fsSL https://martinsimango.github.io/ticketer/install.sh | bash
```

## Linux

```bash
curl -fsSL https://martinsimango.github.io/ticketer/install.sh | bash
```

The script puts the latest release in `~/.ticketer/bin` and adds that to your PATH. Open a
new terminal, and go on with the [Quick Start](quick-start.md).

## Upgrade

Run the script again, or replace the app. Your tickets stay. Then restart Ticketer:

```bash
ticketer daemon restart
```

## Uninstall

```bash
ticketer daemon stop
rm -r ~/.ticketer/bin
```

If Ticketer [starts at login](daemon.md#start-at-login), run `ticketer daemon uninstall`
first. Move the app to the Trash if you have it. Your tickets stay in `~/.ticketer`: delete
that folder to remove them too.
