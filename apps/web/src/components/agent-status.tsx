import type { AgentRun } from "@/lib/types";

const titles: Record<AgentRun["agent"], string> = {
  claude: "Claude",
  codex: "Codex",
  opencode: "opencode",
  gemini: "Gemini CLI",
  copilot: "Copilot CLI",
  cursor: "Cursor CLI",
};

/** Says which agent was started on a ticket and how to see it, or why none was. */
export function AgentStatus({ run }: { run: AgentRun }) {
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
            {how.length > 0 && ` with ${how.join(", ")}`}, {when}
          </p>
          {run.command && (
            <p className="text-muted-foreground wrap-anywhere">
              To see it:{" "}
              <code className="select-all font-mono">{run.command}</code>
            </p>
          )}
        </>
      )}
    </div>
  );
}
