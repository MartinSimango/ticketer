import type { AgentRun } from "./types";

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
