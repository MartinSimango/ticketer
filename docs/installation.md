# Installation

Ticketer runs on macOS, Windows and Linux. It is one program with everything in it, also the web UI.

## macOS

<div class="app">
  <img src="https://martinsimango.github.io/ticketer/logo.svg" width="56" height="56" alt="">
  <p><strong>Ticketer for macOS</strong><br>Requires macOS 13 or later</p>
  <a class="download" href="https://github.com/MartinSimango/ticketer/releases/latest/download/Ticketer.dmg">Download</a>
</div>

macOS blocks the app the first time, because Apple hasn't checked it. Choose **Done**, then
click **Open Anyway** in System Settings → **Privacy & Security**.

For the `ticketer` command, choose **Ticketer → Install “ticketer” Command in PATH** in the
app.

## Windows

<div class="app">
  <img src="https://martinsimango.github.io/ticketer/logo.svg" width="56" height="56" alt="">
  <p><strong>Ticketer for Windows</strong><br>Requires 64-bit Windows 10 or 11</p>
  <a class="download" href="https://github.com/MartinSimango/ticketer/releases/latest/download/Ticketer-setup.exe">Download</a>
</div>

Windows warns about the installer, because it isn't signed. Choose **More info → Run anyway**.
It also installs the `ticketer` command, for new terminals.

## Linux

<div class="app">
  <img src="https://martinsimango.github.io/ticketer/logo.svg" width="56" height="56" alt="">
  <p><strong>Ticketer for Linux</strong><br>For Ubuntu, Debian, Fedora and openSUSE</p>
  <a class="download" href="https://github.com/MartinSimango/ticketer/releases/latest/download/ticketer-linux-amd64.deb">.deb</a>
  <a class="download" href="https://github.com/MartinSimango/ticketer/releases/latest/download/ticketer-linux-x86_64.rpm">.rpm</a>
</div>

The `.deb` is for Ubuntu 22.04, Debian 12 or later, the `.rpm` for Fedora and openSUSE. For
ARM processors, take this [.deb](https://github.com/MartinSimango/ticketer/releases/latest/download/ticketer-linux-arm64.deb)
or [.rpm](https://github.com/MartinSimango/ticketer/releases/latest/download/ticketer-linux-aarch64.rpm).
Each also installs the `ticketer` command.

## Linux (CLI only)

```bash
curl -fsSL https://martinsimango.github.io/ticketer/install.sh | bash
```

For a computer without a desktop, or if you don't want the app. You get the `ticketer` command, which has the
[daemon](daemon.md), the [web UI](web-ui.md) and the [board in the terminal](terminal-ui.md)
in it. It runs on x86_64 and ARM.

The script puts the latest release in `~/.ticketer/bin`, without root, and adds that to your
PATH. Open a new terminal, and go on with the [Quick Start](quick-start.md).

## macOS (CLI only)

```bash
curl -fsSL https://martinsimango.github.io/ticketer/install.sh | bash
```

The same script and the same command, for Apple silicon and Intel.

## The app and the command together

They share one [daemon](daemon.md) and the same tickets, in `~/.ticketer`, whichever you start first.
If `ticketer daemon status` shows another folder or no daemon while the app is open, your terminal runs
an older `ticketer`. `which -a ticketer` lists them all: remove the old one, and open a new terminal.

## Upgrade

Run the script again, or install the new app over the old one. Your tickets stay.

The script also restarts [the daemon](daemon.md) if it runs an older version, which takes a moment. The
app asks you first. To see both versions, or to restart it yourself:

```bash
ticketer version
ticketer daemon restart
```

To have the script leave the daemon alone, add `-s -- --no-restart` after `bash`.

## Uninstall

```bash
ticketer daemon stop
rm -r ~/.ticketer/bin
```

If Ticketer [starts at login](daemon.md#start-at-login), run `ticketer daemon uninstall`
first. Remove the app as any other: with the Trash on a Mac, in Settings → **Apps** on
Windows, or with your package manager on Linux. Your tickets stay in `~/.ticketer`: delete
that folder to remove them too.
