# Connect an Agent

Ticketer has an MCP server, so AI agents work on the same tickets as you. What an agent
changes shows up on your open board at once.

Each command below adds Ticketer for all your projects. Run it in a terminal where
`ticketer version` works, and start a new session of the agent afterwards.

| | |
| --- | --- |
| [Claude Code](#claude-code) | [Gemini CLI](#gemini-cli) |
| [opencode](#opencode) | [GitHub Copilot and VS Code](#github-copilot-and-vs-code) |
| [Codex](#codex) | [Cursor](#cursor) |

## Claude Code

```bash
claude mcp add --scope user ticketer -- "$(command -v ticketer)" mcp
```

`claude mcp list` shows whether it is connected, and so does `/mcp` in a session.

Ticketer can also [start Claude, or another agent,](start-agent.md) when you move a ticket to In Progress. What it
needs to know from you waits under [Questions](questions.md).

## opencode

```bash
opencode mcp add ticketer --global -- "$(command -v ticketer)" mcp
```

`opencode mcp list` shows whether it is connected; right after opencode has started, it takes
a few seconds. The command writes this to
`~/.config/opencode/opencode.json`, and you can also do it by hand:

```json
{
  "mcp": {
    "servers": {
      "ticketer": {
        "type": "local",
        "command": ["/absolute/path/to/ticketer", "mcp"]
      }
    }
  }
}
```

That is for opencode 2.

## Codex

```bash
codex mcp add ticketer -- "$(command -v ticketer)" mcp
```

`codex mcp list` shows it, and `/mcp` in a session. By hand, it is this in
`~/.codex/config.toml`:

```toml
[mcp_servers.ticketer]
command = "/absolute/path/to/ticketer"
args = ["mcp"]
```

## Gemini CLI

```bash
gemini mcp add --scope user ticketer "$(command -v ticketer)" mcp
```

`gemini mcp list` shows it. It says "Disabled" in a folder that you haven't told Gemini to
trust.

## GitHub Copilot and VS Code

```bash
copilot mcp add ticketer -- "$(command -v ticketer)" mcp
```

`copilot mcp list` shows it. The command writes to `~/.copilot/mcp-config.json`, which
Copilot in VS Code reads too. Without the Copilot CLI, put this in that file:

```json
{
  "mcpServers": {
    "ticketer": {
      "type": "stdio",
      "command": "/absolute/path/to/ticketer",
      "args": ["mcp"],
      "tools": ["*"]
    }
  }
}
```

## Cursor

Put this in `~/.cursor/mcp.json`:

```json
{
  "mcpServers": {
    "ticketer": {
      "command": "/absolute/path/to/ticketer",
      "args": ["mcp"]
    }
  }
}
```

## Other programs

Claude Desktop and many others take the same JSON as Cursor, in a file of their own.

- **The path** is what `command -v ticketer` prints, or
  `/Applications/Ticketer.app/Contents/MacOS/ticketer` for the Mac app. On Windows it is
  `C:\\Users\\you\\AppData\\Local\\Ticketer\\ticketer.exe`, with double backslashes in JSON.
  Programs with a window often don't know your PATH, so give the whole path.
- **The name** should be `ticketer`, because it is part of the tools' names.
- **The daemon** doesn't have to run. `ticketer mcp` speaks MCP over stdio, passes
  everything on to the daemon, and starts it if needed.

## Over HTTP

The daemon also serves MCP over HTTP, at `http://127.0.0.1:7331/mcp`. It must be
running then. For example:

```bash
claude mcp add --scope user --transport http ticketer http://127.0.0.1:7331/mcp
opencode mcp add ticketer --global --url http://127.0.0.1:7331/mcp
codex mcp add ticketer --url http://127.0.0.1:7331/mcp
```

## The skill

[SKILL.md](../SKILL.md) tells an agent how to work with tickets. Copy it to
`~/.claude/skills/ticketer/SKILL.md` for Claude Code, or to
`~/.agents/skills/ticketer/SKILL.md` for Codex. opencode reads both.

## Try it

Ask for things such as *"Create an urgent bug in WEB: the login fails on
Safari"*, *"What is in progress?"* or *"Move WEB-003 to under review"*.

[MCP Tools](mcp-tools.md) lists what an agent can do.

## What agents can't do

Over MCP, an agent can't enable a [plugin](lua.md) or an [automation rule](automations.md),
grant permissions or run scripts. It can run the [actions](lua-api.md#actions) of plugins
that you enabled. It can read where a project's [code](sources.md) is, but not change
that. An agent that may use your terminal can run every `ticketer` command,
as you can.
