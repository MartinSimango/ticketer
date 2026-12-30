# Installation

Ticketer runs on macOS, Windows and Linux. It is one program with everything in it, also the web UI.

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

## Windows

<div class="app">
  <img src="https://martinsimango.github.io/ticketer/icon-180.png" width="56" height="56" alt="">
  <p><strong>Ticketer for Windows</strong><br>Requires 64-bit Windows 10 or 11</p>
  <a class="download" href="https://github.com/MartinSimango/ticketer/releases/latest/download/Ticketer-setup.exe">Download</a>
</div>

Windows warns about the installer, because it isn't signed. Choose **More info → Run anyway**.
It also installs the `ticketer` command, for new terminals.

## Linux

The app, with the `ticketer` command:

| | PC (x86_64) | ARM |
| --- | --- | --- |
| Ubuntu 22.04, Debian 12 or later | [.deb](https://github.com/MartinSimango/ticketer/releases/latest/download/ticketer-linux-amd64.deb) | [.deb](https://github.com/MartinSimango/ticketer/releases/latest/download/ticketer-linux-arm64.deb) |
| Fedora, openSUSE | [.rpm](https://github.com/MartinSimango/ticketer/releases/latest/download/ticketer-linux-x86_64.rpm) | [.rpm](https://github.com/MartinSimango/ticketer/releases/latest/download/ticketer-linux-aarch64.rpm) |

Or install only the command:

```bash
curl -fsSL https://martinsimango.github.io/ticketer/install.sh | bash
```

The script puts the latest release in `~/.ticketer/bin` and adds that to your PATH. Open a
new terminal, and go on with the [Quick Start](quick-start.md).

## Upgrade

Run the script again, or install the new app over the old one. Your tickets stay. Then restart Ticketer:

```bash
ticketer daemon restart
```

## Uninstall

```bash
ticketer daemon stop
rm -r ~/.ticketer/bin
```

If Ticketer [starts at login](daemon.md#start-at-login), run `ticketer daemon uninstall`
first. Remove the app as any other: with the Trash on a Mac, in Settings → **Apps** on
Windows, or with your package manager on Linux. Your tickets stay in `~/.ticketer`: delete
that folder to remove them too.
