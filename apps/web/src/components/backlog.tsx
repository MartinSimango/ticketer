import { ArrowUp, Inbox, Plus } from "lucide-react";
import { motion, AnimatePresence, useReducedMotion } from "motion/react";
import { Button } from "@/components/ui/button";
import { agentOf } from "@/lib/agents";
import { springSnappy } from "@/lib/motion";
import { countOf, inColumn } from "@/lib/tickets";
import { NothingHere } from "./message";
import { Page } from "./page";
import { useProject } from "./project-layout";
import { ticketRow, TicketSummary } from "./ticket-row";
import { useTicketDialog } from "./use-ticket-dialog";

/** The columns that aren't on the board, usually just Backlog. */
export function Backlog() {
  const { store, project, columns, tickets, agentRuns } = useProject();
  const { openNew, openEdit, dialog } = useTicketDialog();
  const reduceMotion = useReducedMotion();

  const lists = columns
    .filter((c) => !c.on_board)
    .map((column) => ({ column, items: inColumn(tickets, column.slug) }));
  const count = lists.reduce((sum, { items }) => sum + items.length, 0);
  const firstOnBoard = columns.find((c) => c.on_board);

  return (
    <Page
      title={`${project.name} · Backlog`}
      subtitle={countOf(count, "ticket")}
      actions={
        <Button
          onClick={() => openNew((lists[0]?.column ?? columns[0])?.slug ?? "")}
        >
          <Plus />
          New ticket
        </Button>
      }
    >
      {count === 0 && (
        <NothingHere icon={<Inbox />} title="The backlog is empty">
          Tickets that aren&apos;t on the board yet wait here.
        </NothingHere>
      )}
      <div className="mx-auto max-w-4xl space-y-6">
        {lists
          .filter(({ items }) => items.length > 0)
          .map(({ column, items }) => (
            <section key={column.slug} aria-label={column.name}>
              {lists.length > 1 && (
                <h2 className="mb-2 px-1 font-medium text-sm">{column.name}</h2>
              )}
              <ul className="divide-y overflow-hidden rounded-xl border bg-card">
                <AnimatePresence initial={false}>
                  {items.map((t) => (
                    <motion.li
                      key={t.id}
                      layout={reduceMotion ? false : "position"}
                      initial={{ opacity: 0 }}
                      animate={{ opacity: 1 }}
                      exit={{ opacity: 0 }}
                      transition={springSnappy}
                      className={ticketRow}
                    >
                      <TicketSummary
                        agentRun={agentOf(agentRuns, t.id)}
                        ticket={t}
                        title={
                          <button
                            type="button"
                            onClick={() => openEdit(t)}
                            className="max-w-full cursor-pointer truncate text-left align-bottom outline-none after:absolute after:inset-0 focus-visible:after:ring-2 focus-visible:after:ring-ring focus-visible:after:ring-inset"
                          >
                            {t.title}
                          </button>
                        }
                      />
                      {firstOnBoard && (
                        <Button
                          variant="outline"
                          size="sm"
                          title={`Move to ${firstOnBoard.name}`}
                          className="z-1"
                          onClick={() =>
                            void store.moveTicket(t.id, firstOnBoard.slug)
                          }
                        >
                          <ArrowUp />
                          {firstOnBoard.name}
                        </Button>
                      )}
                    </motion.li>
                  ))}
                </AnimatePresence>
              </ul>
            </section>
          ))}
      </div>
      {dialog}
    </Page>
  );
}
