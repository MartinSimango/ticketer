import * as React from "react";
import { LabelChip, CountBadge } from "@/components/ui/badge";
import { groupByLabel } from "@/lib/tickets";
import { useProject } from "./project-layout";
import { TicketCard } from "./ticket-card";
import { useTicketDialog } from "./use-ticket-dialog";

export function LabelsView() {
  const { store, project, columns, tickets } = useProject();
  const { openEdit, dialog } = useTicketDialog(store, columns);

  const groups = React.useMemo(
    () =>
      groupByLabel(tickets).sort(
        (a, b) => b[1].length - a[1].length || a[0].localeCompare(b[0])
      ),
    [tickets]
  );

  return (
    <div className="flex h-screen flex-col">
      <header className="border-b border-border bg-surface px-6 py-4">
        <h1 className="text-base font-semibold text-foreground">
          {project.name} · Labels
        </h1>
        <p className="text-xs text-muted">{groups.length} labels</p>
      </header>

      <main className="flex-1 overflow-auto p-6">
        <div className="space-y-6">
          {groups.map(([label, group]) => (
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
      </main>

      {dialog}
    </div>
  );
}
