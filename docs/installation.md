# Installation

Ticketer runs on macOS and Linux. Take the app or the program from the
[latest release](https://github.com/MartinSimango/ticketer/releases/latest), which
need nothing else, neither Go nor Node:

| File                          | For                                               |
|-------------------------------|---------------------------------------------------|
| `Ticketer.dmg`                | Any Mac: the [Mac app](mac-app.md), with the `ticketer` program inside |
| `ticketer-macos-arm64.tar.gz` | The program alone, for a Mac with Apple silicon   |
| `ticketer-macos-amd64.tar.gz` | The same, for a Mac with an Intel processor       |
| `ticketer-linux-amd64.tar.gz` | Linux on a 64-bit PC (`uname -m` says `x86_64`)   |
| `ticketer-linux-arm64.tar.gz` | Linux on 64-bit ARM (`aarch64`)                   |

If you have Go and don't need the web UI, you can also use [`go install`](#with-go-install).

## The Mac app

1. Download `Ticketer.dmg`, and [`checksums.txt`](#check-a-download) if you want to
   check it.
2. Open it, and drag Ticketer to Applications.
3. Open Ticketer from Applications. macOS refuses, because the app isn't signed
   with an Apple developer certificate, so Apple hasn't checked it. Choose
   **Done**, not **Move to Trash**.
4. Open System Settings → **Privacy & Security**, scroll down to **Security**, and
   click **Open Anyway** next to the message about Ticketer. Confirm with your
   password. The button is there for about an hour after step 3.

macOS remembers this until you install another version. Right-click → **Open**,
which older versions of macOS had for this, no longer works since macOS 15. If you
prefer the terminal, this takes the mark off that makes macOS check a download, and
replaces steps 3 and 4. Only do it if you trust the file:

```bash
xattr -dr com.apple.quarantine /Applications/Ticketer.app
```

For the `ticketer` command in the terminal, choose **Ticketer → Install
“ticketer” Command in PATH** in the app.

## The program alone

This is for a Mac with Apple silicon; for others, change the name of the file:

```bash
curl -fLO https://github.com/MartinSimango/ticketer/releases/latest/download/ticketer-macos-arm64.tar.gz
tar -xzf ticketer-macos-arm64.tar.gz ticketer
mkdir -p ~/.local/bin
mv ticketer ~/.local/bin/
ticketer version
```

The archive also holds `THIRD_PARTY_LICENSES.txt`, the licences of the software that
Ticketer contains. The command above leaves it there. In the Mac app it is in
`Contents/Resources`.

If the shell doesn't find `ticketer`, `~/.local/bin` isn't on your PATH. For zsh,
add `export PATH="$HOME/.local/bin:$PATH"` to `~/.zshrc`, and open a new terminal.

macOS doesn't stop a program that you download and unpack in the terminal, as here.
If you unpack it in the Finder it does, and step 4 above helps.

## With go install

You need Go 1.27 or later:

```bash
go install github.com/MartinSimango/ticketer/cmd/ticketer@latest
ticketer version
```

**This has no web UI**, because Go can't build that part. All the rest is there: the
command line, the board in the terminal, MCP, the API, plugins and automation rules.
For the web UI, take a download or [build it](#build-it).

The program goes to `~/go/bin`, unless you set `GOBIN` or `GOPATH`. If the shell
doesn't find `ticketer`, add `export PATH="$HOME/go/bin:$PATH"` to `~/.zshrc`, and open
a new terminal.

## Check a download

In the folder with the download:

```bash
curl -fLO https://github.com/MartinSimango/ticketer/releases/latest/download/checksums.txt
shasum -a 256 --ignore-missing -c checksums.txt
```

It must say `OK` after the name of your file. On Linux without `shasum`, use
`sha256sum` instead of `shasum -a 256`.

## Build it

You need Go 1.27, Node 24 and pnpm:

```bash
git clone https://github.com/MartinSimango/ticketer.git
cd ticketer
make build
./ticketer link
```

This makes `./ticketer`, one file with everything in it, and links it into
`~/.local/bin`. `link` says what to do if that folder isn't on your PATH.

For the Mac app you also need Rust 1.90 or later. This makes the app for your kind of
Mac, and its DMG, in `src-tauri/target/release/bundle`:

```bash
make app
```

## Upgrade

Your tickets and settings stay. A new version may change the database when it first
starts, so if you may want to go back, [copy it](settings.md) first.

**The Mac app:** quit it, and drag the new one to Applications, over the old one.
macOS asks again, as the first time. The daemon of the old version is still running
then: when you open the app it says so, and offers to restart it. If you say no, it
goes on with the old one.

**The program alone:** put the new one in place of the old one, as above, or run
`go install` again. The daemon runs the old one until you restart it:

```bash
ticketer daemon restart
ticketer daemon status    # shows the version that runs
```

Programs that use Ticketer over MCP carry on by themselves.

## Uninstall

```bash
ticketer daemon uninstall               # only on a Mac: no longer start at login
ticketer daemon stop
claude mcp remove --scope user ticketer # if you added it to Claude Code
rm ~/.local/bin/ticketer                # the program, or the link to it
rm ~/go/bin/ticketer                    # the same after go install
```

Then move Ticketer.app to the Trash, if you have it.

**Your tickets stay**, in the [data folder](settings.md), and a later
Ticketer finds them there. To get rid of them too, delete that folder; there is no
other copy. Your plugins are in `~/.config/ticketer`, and the app leaves a few small
files in folders called `com.ticketer.ticketer` in `~/Library`.
