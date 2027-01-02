import type { AgentRun, Tokens } from "./types";

/** Whether the agent can be stopped. One that asked something has ended its turn. */
export const isAtWork = (run: AgentRun) =>
  !run.ended_at && ["starting", "working", "waiting"].includes(run.state);

/**
 * The agent that says most about a ticket: the one at work, or else the one that
 * something happened to last. A start that failed since another agent was at
 * work is old news once that one has ended.
 */
export const agentOf = (runs: AgentRun[], ticket: string) => {
  const own = runs.filter((r) => r.ticket === ticket); // the newest first
  const last = (a: AgentRun, b: AgentRun) =>
    (b.ended_at || b.created_at) > (a.ended_at || a.created_at) ? b : a;
  return own.find(isAtWork) ?? (own.length > 0 ? own.reduce(last) : undefined);
};

/** How many tokens were used. What came from a cache is apart, as it costs far less. */
export const tokensText = (t: Tokens) => {
  const n = (value: number) => value.toLocaleString();
  return `${t.counted ? "" : "at least "}${n(t.input + t.output)} tokens (${n(t.input)} new input, ${n(t.output)} output), and ${n(t.cached)} from the cache`;
};

/** Whether there are any numbers to show. */
export const hasTokens = (t: Tokens) => t.input + t.cached + t.output > 0;
