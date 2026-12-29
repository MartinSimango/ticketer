import * as React from "react";
import { motion, AnimatePresence, useReducedMotion } from "motion/react";
import { Plus, ArrowUp } from "lucide-react";
import { Button } from "@/components/ui/button";
import { PriorityBadge, TypeIcon, LabelChip } from "@/components/ui/badge";
import { springSnappy } from "@/lib/motion";
import { inColumn } from "@/lib/tickets";
import { useProject } from "./project-layout";
import { useTicketDialog } from "./use-ticket-dialog";

/** The columns that aren't on the board, usually just Backlog. */
export function Backlog() {
  const { store, project, columns, tickets } = useProject();
  const { openNew, openEdit, dialog } = useTicketDialog(store, columns);

  const reduceMotion = useReducedMotion();

  const lists = columns
    .filter((c) => !c.on_board)
    .map((column) => ({ column, items: inColumn(tickets, column.slug) }));
  const count = lists.reduce((sum, { items }) => sum + items.length, 0);
  const firstOnBoard = columns.find((c) => c.on_board);

  return (
    <div className="flex h-screen flex-col">
      <header className="material-chrome flex items-center justify-between border-b border-[var(--material-chrome-edge)] px-6 py-4">
        <div>
          <h1 className="text-base font-semibold text-foreground">
            {project.name} · Backlog
          </h1>
          <p className="text-xs text-muted">{count} tickets</p>
        </div>
        <Button
          onClick={() => openNew((lists[0]?.column ?? columns[0])?.slug ?? "")}
          size="icon" aria-label="New ticket">
          <Plus size={18} />
        </Button>
      </header>

      <main className="flex-1 overflow-auto p-6">
        <div className="mx-auto max-w-3xl space-y-2">
          {count === 0 && (
            <p className="py-16 text-center text-sm text-muted">
              The backlog is empty.
            </p>
          )}
          {lists.map(({ column, items }) => (
            <React.Fragment key={column.slug}>
              {lists.length > 1 && items.length > 0 && (
                <h2 className="px-1 pt-4 text-sm font-semibold text-foreground first:pt-0">
                  {column.name}
                </h2>
              )}
              <AnimatePresence initial={false}>
                {items.map((t) => (
                  <motion.div
                    key={t.id}
                    layout={!reduceMotion}
                    initial={{ opacity: 0, y: 6 }}
                    animate={{ opacity: 1, y: 0 }}
                    exit={{ opacity: 0, scale: 0.98 }}
                    transition={springSnappy}
                    whileTap={reduceMotion ? undefined : { scale: 0.99 }}
                    onClick={() => openEdit(t)}
                    className="flex cursor-pointer items-center gap-3 rounded-xl border border-border bg-surface px-4 py-3 shadow-sm transition-colors hover:border-brand-200"
                  >
                    <TypeIcon type={t.type} />
                    <span className="w-20 shrink-0 text-xs font-medium text-brand-600">
                      {t.id}
                    </span>
                    {/* Opens the ticket for the keyboard; a click reaches the row. */}
                    <button className="flex-1 truncate rounded text-left text-sm font-medium text-foreground outline-brand-500 focus-visible:outline-2">
                      {t.title}
                    </button>
                    {t.labels.map((l) => (
                      <LabelChip key={l} label={l} />
                    ))}
                    <PriorityBadge priority={t.priority} />
                    {firstOnBoard && (
                      <Button
                        variant="ghost"
                        size="sm"
                        title={`Move to ${firstOnBoard.name}`}
                        onClick={(e) => {
                          e.stopPropagation();
                          void store.moveTicket(t.id, firstOnBoard.slug);
                        }}
                      >
                        <ArrowUp size={15} />
                        {firstOnBoard.name}
                      </Button>
                    )}
                  </motion.div>
                ))}
              </AnimatePresence>
            </React.Fragment>
          ))}
        </div>
      </main>

      {dialog}
    </div>
  );
}
