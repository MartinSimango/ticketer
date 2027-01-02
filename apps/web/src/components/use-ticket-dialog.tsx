import * as React from "react";
import { agentOf } from "@/lib/agents";
import { TicketDialog, type TicketFields } from "@/components/ticket-dialog";
import { aboutTicket, useQuestions } from "@/components/use-waiting";
import type { Ticket } from "@/lib/types";
import { useProject } from "./project-layout";

/** The dialog that creates, edits and deletes the project's tickets. */
export function useTicketDialog() {
  const { store, columns, sources, tickets, agentRuns, deleted } = useProject();
  const [open, setOpen] = React.useState(false);
  const [opened, setOpened] = React.useState(0);
  const [initial, setInitial] = React.useState<TicketFields | Ticket>(() =>
    emptyTicket("")
  );
  const id = "id" in initial ? initial.id : undefined;
  const waiting = aboutTicket(useQuestions(), id ?? "");

  function openWith(ticket: TicketFields | Ticket) {
    setInitial(ticket);
    setOpened((n) => n + 1);
    setOpen(true);
  }

  const dialog = (
    <TicketDialog
      key={opened}
      open={open}
      id={id}
      initial={initial}
      current={deleted ? undefined : tickets.find((t) => t.id === id)}
      columns={columns}
      sources={sources}
      agentRun={id ? agentOf(agentRuns, id) : undefined}
      waiting={waiting}
      onClose={() => setOpen(false)}
      onStopAgent={(run) => store.stopAgent(run.id)}
      onCreate={(fields) => store.createTicket(fields)}
      onUpdate={(id, changes) => store.updateTicket(id, changes)}
      onDelete={(id) => store.deleteTicket(id)}
    />
  );
  return {
    openNew: (status: string) => openWith(emptyTicket(status)),
    openEdit: openWith as (ticket: Ticket) => void,
    dialog,
  };
}

function emptyTicket(status: string): TicketFields {
  return {
    title: "",
    description: "",
    type: "task",
    status,
    priority: "medium",
    effort: "none",
    source: "",
    assignee: "",
    labels: [],
  };
}
