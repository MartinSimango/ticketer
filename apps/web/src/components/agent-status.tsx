import type { AgentRun } from "@/lib/types";

/** Says which agent was started on a ticket and how to see it, or why none was. */
export function AgentStatus({ run }: { run: AgentRun }) {
  const when = new Date(run.created_at).toLocaleString(undefined, {
    dateStyle: "medium",
    timeStyle: "short",
  });
  if (run.status === "failed") {
    return (
      <div
        role="status"
        className="rounded-lg bg-warning/8 px-3 py-2 text-sm text-warning-foreground"
      >
        <p>Claude wasn’t started, {when}</p>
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
        <p>Claude is being started…</p>
      ) : (
        <>
          <p>
            Claude was started
            {run.purpose === "refine" && " to refine this"}
            {how.length > 0 && ` with ${how.join(", ")}`}, {when}
          </p>
          <p className="text-muted-foreground">
            To see it:{" "}
            <code className="select-all font-mono">
              claude attach {run.session}
            </code>
          </p>
        </>
      )}
    </div>
  );
}
