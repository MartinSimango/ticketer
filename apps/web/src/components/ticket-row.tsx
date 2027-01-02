import { AgentBadge } from "@/components/agent-status";
import {
  Assignee,
  LabelBadge,
  EffortBadge,
  PriorityIcon,
  RefinedIcon,
  TypeIcon,
  WaitingIcon,
} from "@/components/ticket-badges";
import type { AgentRun, Ticket } from "@/lib/types";

/** The look of a row that holds a TicketSummary. */
export const ticketRow =
  "group/row relative flex min-h-11 items-center gap-3 px-3 py-2 transition-colors hover:bg-accent sm:px-4";

/** A ticket on one line. The title is what opens it. */
export function TicketSummary({
  ticket: t,
  title,
  agentRun,
}: {
  ticket: Ticket;
  /** Of the agent on it, where that is known. */
  agentRun?: AgentRun;
  title: React.ReactNode;
}) {
  return (
    <>
      <span className="flex shrink-0 items-center gap-2 text-muted-foreground text-xs">
        <TypeIcon type={t.type} />
        <span className="min-w-16 tabular-nums">{t.id}</span>
      </span>
      <span className="min-w-0 flex-1 truncate font-medium text-sm">
        {title}
      </span>
      <span className="flex shrink-0 items-center gap-2 text-muted-foreground text-xs">
        <span className="flex items-center gap-1 max-lg:hidden">
          {t.labels.map((l) => (
            <LabelBadge key={l} label={l} />
          ))}
        </span>
        <PriorityIcon priority={t.priority} />
        <EffortBadge effort={t.effort} />
        <RefinedIcon refined={t.refined} />
        <AgentBadge run={agentRun} />
        <WaitingIcon ticket={t.id} />
        {t.assignee && <Assignee name={t.assignee} />}
      </span>
    </>
  );
}
