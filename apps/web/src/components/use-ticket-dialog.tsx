import * as React from "react";
import { TicketDialog, type DraftTicket } from "@/components/ticket-dialog";
import type { Column, Ticket } from "@/lib/types";
import type { ProjectStore } from "@/store/project";

/** The dialog that creates, edits and deletes a project's tickets. */
export function useTicketDialog(store: ProjectStore, columns: Column[]) {
  const [open, setOpen] = React.useState(false);
  const [opened, setOpened] = React.useState(0);
  const [initial, setInitial] = React.useState<DraftTicket>(() =>
    emptyDraft("")
  );

  function openWith(draft: DraftTicket) {
    setInitial(draft);
    setOpened((n) => n + 1);
    setOpen(true);
  }

  function openNew(status: string) {
    openWith(emptyDraft(status));
  }

  function openEdit(t: Ticket) {
    openWith({
      id: t.id,
      title: t.title,
      description: t.description,
      type: t.type,
      status: t.status,
      priority: t.priority,
      assignee: t.assignee,
      labels: t.labels,
    });
  }

  async function save({ id, ...draft }: DraftTicket) {
    if (!id) {
      await store.createTicket(draft);
      return;
    }
    // Only what was edited, so a change made elsewhere meanwhile isn't undone.
    const changes = Object.fromEntries(
      Object.entries(draft).filter(
        ([field, value]) => value !== initial[field as keyof typeof draft]
      )
    ) as Partial<typeof draft>;
    if (Object.keys(changes).length > 0) await store.updateTicket(id, changes);
  }

  const dialog = (
    <TicketDialog
      key={opened}
      open={open}
      initial={initial}
      columns={columns}
      onClose={() => setOpen(false)}
      onSave={save}
      onDelete={(id) => store.deleteTicket(id)}
    />
  );
  return { openNew, openEdit, dialog };
}

function emptyDraft(status: string): DraftTicket {
  return {
    title: "",
    description: "",
    type: "task",
    status,
    priority: "medium",
    assignee: "",
    labels: [],
  };
}
