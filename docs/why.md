# Why Ticketer

Most boards only store your tickets. Ticketer is a board you can program: things happen
when a ticket changes, and you decide what.

## Rules and plugins are small files

Each new bug gets a priority. A finished one gets a follow-up ticket. Your chat hears
about it. A [rule](automations.md) for one of these is a few lines, and a
[plugin](lua.md) can do the rest: look at other tickets, run on a timer, call another
program.

You can write them yourself, or ask your agent to. Start with
[Your First Automation](first-automation.md).

## You stay in control

A script that reacts to everything on your board should not be able to do everything on
your computer. So each one runs in a sandbox, without a shell or access to your files.
It says what it needs, such as reading tickets or sending to one host, and **nothing in
it runs before you allow that**.

There is one exception, for which you have to allow a plugin explicitly: it can
[start a coding agent on a ticket](start-agent.md), only in the folders that you named, and
without a say in what the agent is told.

When a rule fails because another program didn't answer, for example, Ticketer tries it
again, also after a restart. The history shows what each rule did, and why one failed.

## Your agents get new abilities

Agents such as Claude Code, Codex and opencode [work on the same tickets as you](agents.md),
and you see a ticket move while they do. If you like, moving a ticket to In Progress
[starts an agent](start-agent.md) on it. A plugin can also add an action, such as "tell
the team about this ticket". Any connected agent can then run it, but no agent can allow
itself a plugin over MCP.

## Your tickets stay out of your repositories

There is one private board for all your work, whichever repository it is in, and also
for what is in none. No ticket makes a commit. All of it is one program and one folder,
`~/.ticketer`, with no account and no server to look after.

You reach it from the [browser](web-ui.md), a [desktop app](installation.md), the
[command line](cli.md), the [terminal](terminal-ui.md) and any program that can use the
[HTTP API](http-api.md).

## When it is the wrong choice

Take something else if you:

- **work on tickets with a team.** Ticketer has no users, and only your own computer
  reaches it
- **want tickets in Git**, beside the code and reviewed with it
- **want plans, dependencies or acceptance criteria** as fields of their own. Here they
  are text in the description
- **need due dates, comments or attachments**
- **want an app for your phone**
