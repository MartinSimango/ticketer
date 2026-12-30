import { Count, LabelBadge } from "@/components/ticket-badges";
import type { Ticket } from "@/lib/types";
import { TicketCard } from "./ticket-card";

/** Tickets under their labels. One with several labels is there several times. */
export function LabelGroups({
  groups,
  onOpen,
}: {
  groups: [label: string, tickets: Ticket[]][];
  onOpen: (t: Ticket) => void;
}) {
  return (
    <div className="space-y-6">
      {groups.map(([label, tickets]) => (
        <section key={label} aria-label={label}>
          <h2 className="mb-2 flex items-center gap-2">
            <LabelBadge label={label} className="text-foreground" />
            <Count count={tickets.length} />
          </h2>
          <div className="grid grid-cols-[repeat(auto-fill,minmax(16rem,1fr))] items-start gap-2">
            {tickets.map((t) => (
              <TicketCard key={t.id} ticket={t} onOpen={onOpen} />
            ))}
          </div>
        </section>
      ))}
    </div>
  );
}
