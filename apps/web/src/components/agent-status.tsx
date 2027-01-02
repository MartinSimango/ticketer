import * as React from "react";
import { Bot, Loader } from "lucide-react";
import { errorMessage } from "@/api/client";
import { Button } from "@/components/ui/button";
import { hasTokens, isAtWork, tokensText } from "@/lib/agents";
import type { AgentRun } from "@/lib/types";

const titles: Record<AgentRun["agent"], string> = {
  claude: "Claude",
  codex: "Codex",
  opencode: "opencode",
  gemini: "Gemini CLI",
  copilot: "Copilot CLI",
  cursor: "Cursor CLI",
};

/** Says on a card that an agent is at work, or needs the user. */
export function AgentBadge({ run }: { run?: AgentRun }) {
  if (!run || !["starting", "working", "waiting"].includes(run.state)) return null;
  const agent = titles[run.agent] ?? "An agent";
  const waits = run.state === "waiting";
  const does = waits
    ? `${agent} needs you`
    : run.purpose === "refine"
      ? `${agent} refines this`
      : `${agent} is at work`;
  return (
    <span
      role="img"
      aria-label={does}
      title={does}
      className={waits ? "shrink-0 text-info-foreground" : "shrink-0 text-success-foreground"}
    >
      {waits ? (
        <Bot aria-hidden className="size-3.5" />
      ) : (
        <Loader aria-hidden className="size-3.5 motion-safe:animate-spin" />
      )}
    </span>
  );
}

/** How it is going, after "was started ...". */
function outcome(run: AgentRun): string {
  switch (run.state) {
    case "working":
      return "It is at work.";
    case "waiting":
      return run.ended_at
        ? "It waits for your answer."
        : "It needs you in its session.";
    case "finished":
      return "Its turn is over.";
    case "stopped":
      return "It was stopped.";
    case "failed":
      return "It ended with an error.";
    default:
      return run.ended_at ? "It has ended." : "";
  }
}

/** What the agent used, and all agents of the ticket if there were others. */
function UsedTokens({ run }: { run: AgentRun }) {
  const own = run.tokens;
  const all = run.ticket_tokens;
  const hadOthers =
    hasTokens(all) && (all.input !== own.input || all.output !== own.output || all.cached !== own.cached);
  return (
    <>
      {hasTokens(own) && <p className="text-muted-foreground">It used {tokensText(own)}.</p>}
      {run.status === "started" && !own.counted && !isAtWork(run) && (
        <p className="text-muted-foreground">Its tokens weren’t counted.</p>
      )}
      {hadOthers && (
        <p className="text-muted-foreground">All agents on this ticket used {tokensText(all)}.</p>
      )}
    </>
  );
}

/** Says which agent was started on a ticket and how to see it, or why none was. */
export function AgentStatus({
  run,
  onStop,
}: {
  run: AgentRun;
  onStop: (run: AgentRun) => Promise<unknown>;
}) {
  const [stopping, setStopping] = React.useState(false);
  const [problem, setProblem] = React.useState("");
  async function stop() {
    setStopping(true);
    setProblem("");
    try {
      await onStop(run);
    } catch (err) {
      setProblem(`It wasn’t stopped. ${errorMessage(err)}`);
    } finally {
      setStopping(false);
    }
  }
  const when = new Date(run.created_at).toLocaleString(undefined, {
    dateStyle: "medium",
    timeStyle: "short",
  });
  const agent = titles[run.agent] ?? "The agent";
  if (run.status === "failed") {
    return (
      <div
        role="status"
        className="rounded-lg bg-warning/8 px-3 py-2 text-sm text-warning-foreground"
      >
        <p>
          {agent} wasn’t started, {when}
        </p>
        <p className="wrap-anywhere">
          {/* Commands are between backticks. */}
          {run.error.split("`").map((part, i) =>
            i % 2 === 1 ? (
              <code key={i} className="select-all font-mono">
                {part}
              </code>
            ) : (
              part
            )
          )}
        </p>
        <UsedTokens run={run} />
      </div>
    );
  }
  const how = [run.model, run.effort && `${run.effort} effort`].filter(Boolean);
  return (
    <div role="status" className="rounded-lg bg-muted px-3 py-2 text-sm">
      {run.status === "starting" ? (
        <p>{agent} is being started…</p>
      ) : (
        <>
          <p>
            {agent} was started
            {run.purpose === "refine" && " to refine this"}
            {how.length > 0 && ` with ${how.join(", ")}`}, {when}. {outcome(run)}
          </p>
          {run.error && <p className="wrap-anywhere">{run.error}</p>}
          <UsedTokens run={run} />
          {run.command && (
            <p className="text-muted-foreground wrap-anywhere">
              {/* Only Claude lets somebody join while it works. */}
              {isAtWork(run) && run.agent !== "claude"
                ? "To open its session, once it has ended:"
                : "To see it:"}{" "}
              <code className="select-all font-mono">{run.command}</code>
            </p>
          )}
          {isAtWork(run) && (
            <Button
              type="button"
              variant="outline"
              size="xs"
              className="mt-2"
              disabled={stopping}
              onClick={() => void stop()}
            >
              {stopping ? "Stopping…" : `Stop ${agent}`}
            </Button>
          )}
          {problem && <p role="alert" className="mt-1">{problem}</p>}
        </>
      )}
    </div>
  );
}
