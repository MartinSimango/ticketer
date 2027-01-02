# Tokens

Ticketer counts the tokens of the agents that it starts, while they work. Open a ticket to see what
its agents used, in the web UI or in the [terminal](terminal-ui.md), or ask for a whole project:

```bash
ticketer usage WEB
```

```text
THIS   TOTAL    NEW INPUT  OUTPUT  CACHED
day    24,083   21,597     2,486   135,469
month  101,207  89,200     12,007  1,410,200

TICKET   AGENT     TOTAL   NEW INPUT  OUTPUT  CACHED
WEB-005  opencode  14,092  12,223     1,869   27,416
WEB-004  Codex     9,991   9,374      617     108,053
WEB-007  Gemini CLI                                    not counted
```

- **New input** is what the agent sent for the first time, and **output** is what the model wrote,
  with what it thought. **TOTAL** is these two.
- **Cached** is input that came from a cache. An agent sends the whole conversation again with every
  step, so this is often most of it. It usually costs far less, so it is kept apart.
- Days and months are those of your computer's calendar. A ticket that you delete still counts.
- When an agent [refined a ticket](refine.md), what that took is next to the spec that it proposes.

## Which agents are counted

| Agent | Where the numbers come from |
| --- | --- |
| Claude Code | The transcripts of its sessions, with its subagents |
| Codex | The logs of its sessions, with its subagents |
| opencode | `opencode session export`, with its subagents |
| Gemini CLI, Copilot CLI, Cursor | Not counted |

Ticketer takes only ids, times and numbers from there, and stores nothing of what was said.

"Not counted" means that the agent used tokens, but nobody knows how many. Ticketer never shows a 0
or a guess instead. You also see it in these cases:

- An agent was stopped before its first step was over. Agents tell what they used after a step.
- An update of an agent changed how it writes this down. Then update Ticketer too.
- The agent was started before Ticketer 0.16.0.

Sessions that you start yourself aren't counted. What you do in a ticket's session yourself counts only
while its agent is at work.
