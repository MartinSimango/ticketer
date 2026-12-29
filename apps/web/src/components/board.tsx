import * as React from "react";
import {
  DndContext,
  PointerSensor,
  useSensor,
  useSensors,
  type DragEndEvent,
  type DragMoveEvent,
} from "@dnd-kit/core";
import { Columns3, Plus } from "lucide-react";
import { Button } from "@/components/ui/button";
import { LabelChip, CountBadge } from "@/components/ui/badge";
import { findDrop, dropOf, type Drop } from "@/lib/drag";
import { fullPosition, groupByLabel, inColumn } from "@/lib/tickets";
import type { Ticket } from "@/lib/types";
import { Column } from "./column";
import { ColumnsDialog } from "./columns-dialog";
import { useProject } from "./project-layout";
import { TicketCard } from "./ticket-card";
import { useTicketDialog } from "./use-ticket-dialog";

const dragInstructions = {
  draggable: "Press Enter to open the ticket. Its status is its column.",
};

export function Board() {
  const live = useProject();
  // A drag happens on the board as it was when it began: cards that others
  // move would make it miss.
  const [held, setHeld] = React.useState<typeof live | null>(null);
  const { store, project, columns, tickets } = held ?? live;
  const { openNew, openEdit, dialog } = useTicketDialog();
  const [grouped, setGrouped] = React.useState(false);
  const [chosenLabel, setChosenLabel] = React.useState<string | null>(null);
  const [columnsOpen, setColumnsOpen] = React.useState(false);
  const [drop, setDrop] = React.useState<Drop | null>(null);

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 5 } })
  );

  const boardColumns = React.useMemo(
    () => columns.filter((c) => c.on_board),
    [columns]
  );

  const allLabels = React.useMemo(
    () => [...new Set(tickets.flatMap((t) => t.labels))].sort(),
    [tickets]
  );

  // A filter whose last ticket is gone has no chip left to turn it off with.
  const labelFilter =
    chosenLabel !== null && allLabels.includes(chosenLabel)
      ? chosenLabel
      : null;

  // Board shows everything except the columns kept off it, like the backlog.
  const boardTickets = React.useMemo(() => {
    const slugs = new Set(boardColumns.map((c) => c.slug));
    return tickets.filter(
      (t) =>
        slugs.has(t.status) && (!labelFilter || t.labels.includes(labelFilter))
    );
  }, [tickets, boardColumns, labelFilter]);

  const byLabel = React.useMemo(
    () => groupByLabel(boardTickets).sort((a, b) => a[0].localeCompare(b[0])),
    [boardTickets]
  );

  /** Where a drag would put its ticket, or null if that changes nothing. */
  function findMove(event: DragMoveEvent | DragEndEvent): Drop | null {
    const target = dropOf(event);
    if (!target) return null;
    const current = inColumn(boardTickets, target.column).findIndex(
      (t) => t.id === event.active.id
    );
    return current === target.index ? null : target;
  }

  function handleDragMove(event: DragMoveEvent) {
    const next = findMove(event);
    setDrop((prev) =>
      prev?.column === next?.column && prev?.index === next?.index ? prev : next
    );
  }

  function handleDragEnd(event: DragEndEvent) {
    setDrop(null);
    setHeld(null);
    const target = findMove(event);
    if (!target) return;
    const id = String(event.active.id);
    const others = (list: Ticket[]) =>
      inColumn(list, target.column).filter((t) => t.id !== id);
    void store.moveTicket(
      id,
      target.column,
      fullPosition(others(live.tickets), others(boardTickets), target.index)
    );
  }

  return (
    <div className="flex h-screen flex-col">
      <header className="material-chrome sticky top-0 z-20 flex items-center justify-between border-b border-[var(--material-chrome-edge)] px-6 py-4">
        <div>
          <h1 className="text-base font-semibold text-foreground">
            {project.name} · Board
          </h1>
          <p className="text-xs text-muted">{boardTickets.length} tickets</p>
        </div>
        <div className="flex items-center gap-2">
          <Button
            variant="ghost"
            size="sm"
            className="w-8 px-0"
            title="Manage columns"
            aria-label="Manage columns"
            onClick={() => setColumnsOpen(true)}
          >
            <Columns3 size={16} />
          </Button>
          <Button
            variant={grouped ? "primary" : "outline"}
            size="sm"
            aria-pressed={grouped}
            onClick={() => setGrouped((v) => !v)}
          >
            Group by label
          </Button>
          <Button
            onClick={() => openNew((boardColumns[0] ?? columns[0])?.slug ?? "")}
            size="icon"
            aria-label="New ticket"
          >
            <Plus size={18} />
          </Button>
        </div>
      </header>

      {allLabels.length > 0 && (
        <div className="material-chrome sticky top-[57px] z-10 flex flex-wrap items-center gap-1.5 border-b border-[var(--material-chrome-edge)] px-6 py-2">
          <span className="mr-1 text-xs font-medium text-muted">Filter:</span>
          <button
            onClick={() => setChosenLabel(null)}
            aria-pressed={labelFilter === null}
            className="transition-transform active:scale-95"
          >
            <span
              className={
                labelFilter === null
                  ? "rounded-full bg-brand-600 px-2 py-0.5 text-xs font-medium text-white"
                  : "rounded-full bg-slate-100 px-2 py-0.5 text-xs font-medium text-slate-600 transition-colors hover:bg-brand-50"
              }
            >
              All
            </span>
          </button>
          {allLabels.map((l) => (
            <button
              key={l}
              onClick={() => setChosenLabel(l)}
              aria-pressed={labelFilter === l}
              className="transition-transform active:scale-95"
            >
              <span
                className={
                  labelFilter === l
                    ? "rounded-full bg-brand-600 px-2 py-0.5 text-xs font-medium text-white"
                    : "rounded-full bg-slate-100 px-2 py-0.5 text-xs font-medium text-slate-600 transition-colors hover:bg-brand-50"
                }
              >
                {l}
              </span>
            </button>
          ))}
        </div>
      )}

      <main className="flex-1 overflow-auto p-6">
        <DndContext
          sensors={sensors}
          collisionDetection={findDrop}
          accessibility={{ screenReaderInstructions: dragInstructions }}
          onDragStart={() => setHeld(live)}
          onDragMove={handleDragMove}
          onDragEnd={handleDragEnd}
          onDragCancel={() => {
            setDrop(null);
            setHeld(null);
          }}
        >
          {grouped ? (
            <div className="space-y-6">
              {byLabel.map(([label, group]) => (
                <section key={label}>
                  <div className="mb-2 flex items-center gap-2">
                    <LabelChip label={label} />
                    <CountBadge count={group.length} />
                  </div>
                  <div className="flex flex-wrap gap-2">
                    {group.map((t) => (
                      <div key={t.id} className="w-64">
                        <TicketCard
                          ticket={t}
                          onOpen={openEdit}
                          draggable={false}
                        />
                      </div>
                    ))}
                  </div>
                </section>
              ))}
            </div>
          ) : (
            <div className="flex gap-4">
              {boardColumns.map((column) => (
                <Column
                  key={column.slug}
                  column={column}
                  tickets={inColumn(boardTickets, column.slug)}
                  dropIndex={
                    drop?.column === column.slug ? drop.index : undefined
                  }
                  onOpen={openEdit}
                />
              ))}
              {boardColumns.length === 0 && (
                <p className="flex-1 py-16 text-center text-sm text-muted">
                  No columns are shown on the board.
                </p>
              )}
            </div>
          )}
        </DndContext>
      </main>

      {dialog}
      <ColumnsDialog
        open={columnsOpen}
        onClose={() => setColumnsOpen(false)}
        store={store}
        columns={columns}
        tickets={tickets}
      />
    </div>
  );
}
