import { useDroppable } from "@dnd-kit/core";
import { Plus } from "lucide-react";
import { motion, AnimatePresence, useReducedMotion } from "motion/react";
import { Count } from "@/components/ticket-badges";
import { IconButton } from "@/components/ui/icon-button";
import type { DropData } from "@/lib/drag";
import { springSnappy } from "@/lib/motion";
import type { Column as ColumnType, Ticket } from "@/lib/types";
import { cn } from "@/lib/utils";
import { TicketCard, type CardMoves } from "./ticket-card";

export function Column({
  column,
  tickets,
  dropIndex,
  movesOf,
  onAdd,
  onOpen,
}: {
  column: ColumnType;
  tickets: Ticket[];
  /** Where a dragged ticket would land, counted without that ticket. */
  dropIndex?: number;
  movesOf: (t: Ticket) => CardMoves;
  onAdd: () => void;
  onOpen: (t: Ticket) => void;
}) {
  const reduceMotion = useReducedMotion();
  const { setNodeRef, isOver, active } = useDroppable({
    id: `column:${column.slug}`,
    data: { type: "column", column: column.slug } satisfies DropData,
  });

  // The line goes above the card that would follow the dragged one, or below
  // the last.
  const others = tickets.filter((t) => t.id !== active?.id);
  const next = dropIndex === undefined ? undefined : others[dropIndex];
  const last = dropIndex === others.length ? others.at(-1) : undefined;

  return (
    <section
      ref={setNodeRef}
      aria-label={column.name}
      data-column={column.slug}
      className={cn(
        "flex w-66 max-w-96 shrink-0 grow flex-col rounded-xl bg-column ring-1 ring-transparent transition-shadow duration-150",
        isOver && "ring-ring/50"
      )}
    >
      {/* Stays in sight above a long column. */}
      <div className="sticky top-0 z-10 flex items-center gap-2 rounded-t-xl bg-column py-2 pr-2 pl-3">
        <h2 className="truncate font-medium text-sm">{column.name}</h2>
        <Count count={tickets.length} />
        <IconButton
          label={`Add a ticket to ${column.name}`}
          size="icon-xs"
          className="ml-auto text-muted-foreground"
          onClick={onAdd}
        >
          <Plus />
        </IconButton>
      </div>
      <div className="flex min-h-24 flex-1 flex-col gap-2 px-2 pb-2">
        <AnimatePresence initial={false}>
          {tickets.map((t) => (
            <motion.div
              key={t.id}
              layout={!reduceMotion}
              initial={{ opacity: 0, scale: 0.96 }}
              animate={{ opacity: 1, scale: 1 }}
              exit={{ opacity: 0, scale: 0.96 }}
              transition={springSnappy}
            >
              <DropSlot
                ticket={t}
                line={t === next ? "above" : t === last ? "below" : undefined}
              >
                <TicketCard
                  ticket={t}
                  onOpen={onOpen}
                  moves={movesOf(t)}
                  draggable
                />
              </DropSlot>
            </motion.div>
          ))}
        </AnimatePresence>
        {tickets.length === 0 && (
          <p className="px-4 py-6 text-balance text-center text-muted-foreground text-xs">
            No tickets here. Drop one, or add one with +.
          </p>
        )}
      </div>
    </section>
  );
}

/** Lets a drag find its place around a card, and marks it with a line. */
function DropSlot({
  ticket,
  line,
  children,
}: {
  ticket: Ticket;
  line?: "above" | "below";
  children: React.ReactNode;
}) {
  const { setNodeRef } = useDroppable({
    id: ticket.id,
    data: { type: "card", column: ticket.status } satisfies DropData,
  });
  return (
    <div ref={setNodeRef} className="relative">
      {line && (
        <div
          className={cn(
            "absolute inset-x-1 h-0.5 rounded-full bg-primary",
            line === "above" ? "-top-[5px]" : "-bottom-[5px]"
          )}
        />
      )}
      {children}
    </div>
  );
}
