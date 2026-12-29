# Connect an Agent

Ticketer has an MCP server, so AI agents work on the same tickets as you. What an agent
changes shows up on your open board at once.

## Claude Code

Add the server once, for all projects:

```bash
claude mcp add --scope user ticketer -- /absolute/path/to/ticketer mcp
```

The path is what `command -v ticketer` prints, or
`/Applications/Ticketer.app/Contents/MacOS/ticketer` for the Mac app. Call it
`ticketer`, because that name is part of the tools' names.

`ticketer mcp` speaks MCP over stdio. It passes everything on to the daemon, and
starts it if it isn't running.

## Other programs

Programs that start a command take the same one. Many, such as Claude Desktop, have a
JSON file for it:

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

## Over HTTP

The daemon also serves MCP over HTTP, at `http://127.0.0.1:7331/mcp`. It must be
running then:

```bash
claude mcp add --scope user --transport http ticketer http://127.0.0.1:7331/mcp
```

## The skill

[SKILL.md](../SKILL.md) tells an agent how to work with tickets. To use it in Claude
Code, copy it to `~/.claude/skills/ticketer/SKILL.md`.

## Try it

Ask for things such as *"Create an urgent bug in WEB: the login fails on
Safari"*, *"What is in progress?"* or *"Move WEB-003 to under review"*.

[MCP Tools](mcp-tools.md) lists what an agent can do.

## What agents can't do

Over MCP, an agent can't enable a [plugin](lua.md) or an [automation rule](automations.md),
grant permissions or run scripts. It can run the [actions](lua-api.md#actions) of plugins
that you enabled. An agent that may use your terminal can run every `ticketer` command,
as you can.
