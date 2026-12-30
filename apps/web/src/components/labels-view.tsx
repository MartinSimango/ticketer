import * as React from "react";
import { Tag } from "lucide-react";
import { countOf, groupByLabel } from "@/lib/tickets";
import { LabelGroups } from "./label-groups";
import { NothingHere } from "./message";
import { Page } from "./page";
import { useProject } from "./project-layout";
import { useTicketDialog } from "./use-ticket-dialog";

export function LabelsView() {
  const { project, tickets } = useProject();
  const { openEdit, dialog } = useTicketDialog();

  const groups = React.useMemo(
    () =>
      groupByLabel(tickets).sort(
        (a, b) => b[1].length - a[1].length || a[0].localeCompare(b[0])
      ),
    [tickets]
  );

  return (
    <Page
      title={`${project.name} · Labels`}
      subtitle={countOf(groups.length, "label")}
    >
      {groups.length === 0 ? (
        <NothingHere icon={<Tag />} title="No tickets yet">
          Tickets show here under their labels.
        </NothingHere>
      ) : (
        <LabelGroups groups={groups} onOpen={openEdit} />
      )}
      {dialog}
    </Page>
  );
}
