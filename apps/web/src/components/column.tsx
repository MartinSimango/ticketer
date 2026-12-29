import * as React from "react";
import { useDroppable } from "@dnd-kit/core";
import { motion, AnimatePresence, useReducedMotion } from "motion/react";
import { CountBadge } from "@/components/ui/badge";
import type { DropData } from "@/lib/drag";
import { springSnappy } from "@/lib/motion";
import type { Column as ColumnType, Ticket } from "@/lib/types";
import { cn } from "@/lib/utils";
import { TicketCard } from "./ticket-card";

export function Column({
  column,
  tickets,
  dropIndex,
  onOpen,
}: {
  column: ColumnType;
  tickets: Ticket[];
  /** Where a dragged ticket would land, counted without that ticket. */
  dropIndex?: number;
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
    <section aria-label={column.name} className="flex w-72 shrink-0 flex-col">
      <div className="mb-3 flex items-center gap-2 px-1">
        <h2 className="text-sm font-semibold text-foreground">{column.name}</h2>
        <CountBadge count={tickets.length} />
      </div>
      <motion.div
        ref={setNodeRef}
        animate={{
          backgroundColor: isOver
            ? "rgba(191, 219, 254, 0.7)"
            : "rgba(239, 246, 255, 0.6)",
          borderColor: isOver ? "rgb(147, 197, 253)" : "rgba(0, 0, 0, 0)",
          scale: isOver && !reduceMotion ? 1.01 : 1,
        }}
        transition={springSnappy}
        className="flex min-h-24 flex-1 flex-col gap-2 rounded-2xl border border-dashed p-2"
      >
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
                <TicketCard ticket={t} onOpen={onOpen} />
              </DropSlot>
            </motion.div>
          ))}
        </AnimatePresence>
        {tickets.length === 0 && (
          <p className="px-2 py-6 text-center text-xs text-muted">No tickets</p>
        )}
      </motion.div>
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
            "absolute inset-x-1 h-0.5 rounded-full bg-brand-500",
            line === "above" ? "-top-[5px]" : "-bottom-[5px]"
          )}
        />
      )}
      {children}
    </div>
  );
}
