# Moving from the old Ticketer

Ticketer used to be a Node app: a `Ticketer.app` with Node inside, and an MCP
server that opened `tickets.db` itself. Now it is one program, `ticketer`, that
runs in the background and owns the data. This guide moves an installed old
Ticketer, with its tickets, to the new one on a Mac, and says how to go back.

What to know before you start:

- **The old `tickets.db` is never written to or deleted**, by the new Ticketer or
  by any step here. The new one copies it into its own file,
  `~/.ticketer/ticketer.db`.
- The old and the new one don't share tickets. After the import, what you change
  in one doesn't show in the other. So move everything at once.
- The new app has the old one's name and place, so it replaces it. The old one is
  kept in the backup folder.
- The old settings (port, database file) are not carried over. The new Ticketer
  uses port 7331; the old one used 5164.

Each step says whether it changes anything.

Use one terminal for the whole guide, not one inside Claude Code, and set these
first. The commands below use them:

```bash
data="$HOME/Library/Application Support/Ticketer"
old="$data/tickets.db"
app=/Applications/Ticketer.app
new="$app/Contents/MacOS/ticketer"
backup="$HOME/ticketer-backup"
copy="$backup/tickets.db"
```

If you set `TICKETER_DATA_DIR` for the old Ticketer, use that folder for `data`
and keep the variable set: `ticketer.db` is then in that folder, not in `~/.ticketer`. If you chose another database file in its settings, or
with `TICKETER_DB`, use that file for `old`, and its name in `copy`.

## 1. Get the new one

*Changes nothing outside the folder you are in.*

Either download it, or build it. Both set `from`, the new app, and `setup`, the
program in it, for the next steps.

**Download** version 0.16.0, the last one with an app, into an empty folder. `shasum` must say
`Ticketer.dmg: OK`. `hdiutil` opens the disk image, without a window. macOS 27 says
that it is deprecated, but it works:

```bash
curl -fLO https://github.com/MartinSimango/ticketer/releases/download/v0.16.0/Ticketer.dmg
curl -fLO https://github.com/MartinSimango/ticketer/releases/download/v0.16.0/checksums.txt
shasum -a 256 --ignore-missing -c checksums.txt
hdiutil attach -nobrowse Ticketer.dmg
from=/Volumes/Ticketer/Ticketer.app
setup="$from/Contents/MacOS/ticketer"
"$setup" version
```

If you download it with a browser instead, macOS refuses to open the app in step 6.
Choose **Done**, then click **Open Anyway** in System Settings → **Privacy & Security**.

**Or build** it, with Go 1.27, Node 24, pnpm and Rust 1.90 or later. Clone into a
**new** folder:

```bash
git clone https://github.com/MartinSimango/ticketer.git ticketer-new
cd ticketer-new
make app
from="$PWD/src-tauri/target/release/bundle/macos/Ticketer.app"
setup="$from/Contents/MacOS/ticketer"
```

Don't pull in a folder you already have if the old Ticketer runs from it. It does
if its MCP entry or its `ticketer` command points there: the files they need are
gone after a pull. Commit `20d0429` still has them.

## 2. Close everything that uses the old one

*Ends your sessions, and creates the backup folder. Changes no other files.*

First note how Claude Code starts the old server. You need it to go back:

```bash
mkdir -p "$backup"
claude mcp get ticketer | tee "$backup/mcp-entry.txt"
```

Its `Scope` says where the entry is. The commands below are for the `user` scope;
use yours instead.

Quit Ticketer.app, every Claude Code session, and other programs that use
Ticketer's MCP server. Each session has a server of its own, and one that is
still open would go on writing to the old database after the move, where nobody
sees it.

The first of these shows the old MCP servers and commands that still run, the
second whatever has the database open:

```bash
pgrep -fl 'mcp-server\.cjs|mcp/server\.ts|bin/ticketer\.mjs'
lsof "$old"
```

Both should print nothing. Check both: a server only opens the database when it
is first used, and only `lsof` finds the old web server, which calls itself
`node` or `next-server`. The first can also show the server of another program
with the same file name; its path tells.

If there is one left, find the session it belongs to and quit that. This shows
the process that started it, for the number that `pgrep` printed:

```bash
ps -o pid,ppid,lstart,command -p "$(ps -o ppid= -p <number> | tr -d ' ')"
```

## 3. Back up

*Copies the old database to the backup folder.*

Do this after step 2: a copy made while something writes can be incomplete.

```bash
cp -p "$old"* "$backup/"
sqlite3 "$copy" "PRAGMA integrity_check; SELECT count(*) || ' tickets' FROM tickets"
```

It must say `ok` and the number of tickets you expect. The copy includes
`tickets.db-wal`, if there is one: it holds the latest changes.

## 4. Try the import

*Changes nothing. Two small files, `tickets.db-wal` and `tickets.db-shm`, can
appear next to the old database: SQLite makes them when a program reads it.*

```bash
"$setup" import --from "$old" --dry-run
```

It checks every ticket and shows the counts per project and status. If a ticket
doesn't fit, it says which and why, and the real import would write nothing.

## 5. Import

*Creates `~/.ticketer`, with `ticketer.db` in it.*

The checksums show later that the old database is still the same:

```bash
shasum "$old" > "$backup/tickets.sum"
"$setup" import --from "$old"
shasum -c "$backup/tickets.sum"
```

The last command must say `OK`.

If the import says that Ticketer is running, stop it with `"$setup" daemon stop`.
If it says that the database already has projects, somebody has used the new
Ticketer before. Look at what is in there first. If you don't need it, stop
Ticketer, move the files that start with `ticketer.db` out of `~/.ticketer`, and
import again.

Now compare. The import has counted already, and undoes itself if a count
differs. This compares every field of every ticket in the backup and the new
database. It says `all the same`, or shows the lines that differ:

```bash
fields="quote(t.title), quote(t.description), t.type, t.priority, quote(t.assignee), t.position, t.created_at, t.updated_at"
sqlite3 "$copy" "SELECT t.id, p.key, t.status, $fields, t.labels
  FROM tickets t JOIN projects p ON p.id = t.project_id ORDER BY t.id" > "$backup/old.txt"
sqlite3 "$HOME/.ticketer/ticketer.db" "SELECT t.id, p.key, c.slug, $fields, coalesce((SELECT group_concat(label, ',')
  FROM (SELECT label FROM ticket_labels WHERE ticket_id = t.id ORDER BY position)), '')
  FROM tickets t JOIN projects p ON p.id = t.project_id JOIN columns c ON c.id = t.column_id ORDER BY t.id" > "$backup/new.txt"
diff "$backup/old.txt" "$backup/new.txt" && echo "all the same"
```

## 6. Install the new app

*Moves the old app to the backup folder, and puts the new one in its place.*

From here on the old MCP entry no longer works, so do step 7 right after.

```bash
mv "$app" "$backup/Ticketer.app"
ditto "$from" "$app"
"$new" daemon start
"$new" project list
```

If macOS doesn't let the terminal change apps, do the first two in the Finder:
move the old app to the backup folder, then the new one, which is where `echo "$from"`
says, to Applications.

If you downloaded it, the disk image is no longer needed:

```bash
hdiutil detach /Volumes/Ticketer
```

Open Ticketer.app and look at a few tickets, above all long ones.

Without more, Ticketer starts when you open the app or an agent uses it. To start
it at every login instead (*this creates
`~/Library/LaunchAgents/com.ticketer.daemon.plist`*):

```bash
"$new" daemon install
```

Do this with the program in the app, as here, because the login item runs the one
you installed it with. `"$new" daemon uninstall` removes it.

## 7. Point Claude Code at it

*Changes the `ticketer` entry in Claude Code's settings.*

```bash
claude mcp remove --scope user ticketer
claude mcp add --scope user ticketer -- "$new" mcp
```

If you tried the new server before under another name, such as `ticketer-next`,
remove that entry too. Keep the name `ticketer`: commands and hooks use it in the names of the tools.
The first ten tools have the names, parameters and answers they had.

This asks the new server for your projects the way Claude Code does. The second
line of the answer must have them:

```bash
printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"check","version":"1"}}}' \
  '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_projects","arguments":{}}}' |
  "$new" mcp
```

Change other programs that have the old server in their settings in the same way:
the command is the path in `$new`, with the argument `mcp`.

## 8. Hooks that start the server themselves

*Changes Claude Code's settings. Skip it if you have no such hook.*

A script can start the old server itself, as `node mcp-server.cjs`. If it takes
the two parts from `TICKETER_NODE` and `TICKETER_MCP`, it needs no change. Give it
the new ones in `env` in `~/.claude/settings.json`, or in the settings of each
repository that has the hook:

```json
{
  "env": {
    "TICKETER_NODE": "/Applications/Ticketer.app/Contents/MacOS/ticketer",
    "TICKETER_MCP": "mcp"
  }
}
```

It then runs `ticketer mcp`, which speaks the same protocol. A script that first
checks whether `TICKETER_MCP` is a file has to stop doing that: `mcp` isn't one.

## 9. The `ticketer` command

*Removes the old command and adds the new one.*

If you ever ran `npm link` in the old Ticketer's folder, there is a `ticketer` on
your PATH that runs from that folder, for example in `/opt/homebrew/bin`. It stops
working once you pull this version there, and until you remove it, it hides the new
command. To see it:

```bash
command -v ticketer && readlink "$(command -v ticketer)"
```

If that ends in `node_modules/ticketer/bin/ticketer.mjs`, remove it. This deletes
two links, not the folder:

```bash
npm rm -g ticketer
```

Then add the new one, in `~/.local/bin`. It says so if that isn't on your PATH, or
if another `ticketer` comes first:

```bash
"$new" link
```

Open a new terminal, and try `ticketer ticket list`.

## 10. Check it for real

*Changes nothing by itself; your commands and hooks may change tickets.*

- Start a new Claude Code session, and ask for your tickets. `/mcp` shows whether
  `ticketer` is connected.
- Try the commands and hooks that use Ticketer, in each repository.
- Run `pgrep` and `lsof` of step 2 again. They should still print nothing. If not,
  a session with the old server is open.

Keep the backup folder until you are sure. Then you can delete `Ticketer.app` in
it, and the folder `runtime` in `$data`, which only the old app used. Keep
`tickets.db`: it is small, and the only copy of how things were.

## Going back

You can go back at any time. The old database is as you left it in step 2, so
**what you changed after the move is not in it**, and nothing copies it back. It
stays in `ticketer.db`.

First list those changes, so that you can make the important ones again. The
import itself is not in this list, so everything in it happened after the move:

```bash
"$new" daemon start
curl -s "http://127.0.0.1:7331/api/v1/events?limit=500" |
  jq -r '.[] | [.id, .timestamp, .type, .entity_id, .data.ticket.title // ""] | @tsv' | tee "$backup/changes.txt"
"$new" ticket list --json > "$backup/tickets-new.json"
```

`jq` comes with macOS 15 and later. If there are 500 lines, repeat it with
`&after=<the last id>` for the rest. Events are kept for 30 days; the second file
has all tickets as they are now.

Then:

1. Close all sessions and the app, as in step 2. The new servers are called
   `ticketer mcp`:

   ```bash
   pgrep -fl 'ticketer mcp'
   ```

2. Stop the new Ticketer (*this also removes the login item, if you made one*):

   ```bash
   "$new" daemon uninstall
   "$new" daemon stop
   ```

3. Put the old app back:

   ```bash
   mv "$app" "$backup/Ticketer-new.app"
   mv "$backup/Ticketer.app" "$app"
   ```

4. Point Claude Code at the old server. The command here is that of the old app;
   if `mcp-entry.txt` in the backup folder has another, use that one:

   ```bash
   claude mcp remove --scope user ticketer
   claude mcp add --scope user ticketer -- "$app/Contents/Resources/app/node" "$app/Contents/Resources/app/mcp-server.cjs"
   ```

5. Take `TICKETER_NODE` and `TICKETER_MCP` out of the settings again, or give them
   their old values.

6. If you want the old command back, remove the link in `~/.local/bin`, and run
   `npm link` in the old folder. It needs the old files: `git checkout 20d0429`,
   then `pnpm install`.

Start a new session. You have the tickets as they were in step 2.

### Moving again later

An import needs an empty database, so move the first one and its backup out of
the way. Then start again at step 2:

```bash
mkdir "$backup/first-try"
mv "$data"/ticketer.db* "$backup"/tickets.db* "$backup/first-try/"
```

If you changed nothing in the old Ticketer in the meantime, don't: leave
`ticketer.db` where it is, and skip the import. Then you also keep what you
changed in the new one.
