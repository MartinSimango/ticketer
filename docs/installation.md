# Installation

Ticketer runs on macOS, Windows and Linux. It is one program with everything in it, also the web UI.

## macOS and Linux

```bash
curl -fsSL https://martinsimango.github.io/ticketer/install.sh | bash
```

You get the `ticketer` command, which has the [daemon](daemon.md), the [web UI](web-ui.md) and
the [board in the terminal](terminal-ui.md) in it. It runs on Apple silicon, Intel and ARM.

The script puts the latest release in `~/.ticketer/bin`, without root, and adds that to your
PATH. Open a new terminal, and go on with the [Quick Start](quick-start.md).

## Windows

Download [ticketer-windows-amd64.zip](https://github.com/MartinSimango/ticketer/releases/latest/download/ticketer-windows-amd64.zip),
for 64-bit Windows 10 or 11, and unpack it in a folder where it can stay. Then run this in that folder, and open a new
terminal:

```powershell
.\ticketer.exe link
```

It adds the folder to your PATH. Windows can warn about the program, because it isn't signed.

## Upgrade

Run the script again. On Windows, run `ticketer daemon stop` and unpack the new zip over the old
one. Your tickets stay.

The script also restarts [the daemon](daemon.md) if it runs an older version, which takes a moment.
To see both versions, or to restart it yourself:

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
first. Your tickets stay in `~/.ticketer`: delete
that folder to remove them too.

On Windows, run `ticketer daemon stop` and `ticketer link --remove`, and delete the folder that you
unpacked.

## If you have the desktop app

There are no new versions of it after 0.16.0. Install the command as above, and then remove the app: it
has an older `ticketer` inside, and offers to restart the daemon with that one. The command uses the
same tickets, and `ticketer open` shows the same board in your browser.

If Ticketer [starts at login](daemon.md#start-at-login), run `ticketer daemon install` again, and if
an agent's settings name the `ticketer` inside the app, [connect it](agents.md) again.
