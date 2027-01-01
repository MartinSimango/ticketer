# Questions

An agent that works while you are away can't ask you anything in a terminal. So it asks in
Ticketer: its questions wait with the ticket, and you answer when it suits you.

## Answer

In the **web UI**, the sidebar has a page **Questions**, with the number that waits for you. The
ticket shows them too, and its card has a mark.

In the **terminal**:

```bash
ticketer questions              # all that waits for you
ticketer ticket answer WEB-001  # one question after the other
```

Most questions come with answers to choose from, or with the one that the agent would pick. You can
always write your own.

An answer can't be changed once it is given, since an agent may be working with it. Write the
correction into the ticket.

## Approve a spec

An agent can also propose a **spec**: what to add to a ticket so that it is ready to be worked on.
Nothing changes until you have read it. Then you can:

- **Approve it.** It is added to the description, below what you wrote, and the ticket moves to Todo
  if it isn't that far yet. In the web UI you can change the text first.
- **Ask for changes.** What you write goes to the agent, like an answer.

If the agent proposes another one before you have decided, that takes the place of the first.

## What happens then

- An agent that [Ticketer started](start-agent.md) goes on by itself once all questions of the
  ticket are answered.
- Any other agent has to look: "go on with WEB-001, I answered your questions" is enough. It reads
  them with the tool `list_questions`.

Questions and answers stay with the ticket, and say later why something was decided. They are
deleted with it.

## Good to know

- At most **5 questions** of a ticket can be open. An agent that wants to ask more is told to find
  out the rest itself.
- **Only you can answer and approve.** The [MCP tools](mcp-tools.md) ask, propose and read, and
  there is none for answering. But an agent that may run any command on your computer can run
  `ticketer` too, and then it looks like you.
- [Webhooks](webhooks.md), rules and plugins hear of it: `questions.asked`, `questions.answered`,
  `spec.proposed` and `spec.approved`. These events name the ticket, but hold none of the texts.
  So a rule can [send you a message](automations.md) when an agent waits.
