import * as React from "react";
import {
  DndContext,
  PointerSensor,
  useSensor,
  useSensors,
  type DragEndEvent,
  type DragMoveEvent,
} from "@dnd-kit/core";
import { Columns3, FolderCode, ListFilter, Plus, Tags, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { IconButton } from "@/components/ui/icon-button";
import {
  Menu,
  MenuGroup,
  MenuGroupLabel,
  MenuPopup,
  MenuRadioGroup,
  MenuRadioItem,
  MenuTrigger,
} from "@/components/ui/menu";
import { Toggle } from "@/components/ui/toggle";
import { findDrop, dropOf, type Drop } from "@/lib/drag";
import { countOf, fullPosition, groupByLabel, inColumn } from "@/lib/tickets";
import type { Column as ColumnType, Ticket } from "@/lib/types";
import { Column } from "./column";
import { ColumnsDialog } from "./columns-dialog";
import { LabelGroups } from "./label-groups";
import { NothingHere } from "./message";
import { Page } from "./page";
import { useProject } from "./project-layout";
import { SourcesDialog } from "./sources-dialog";
import type { CardMoves } from "./ticket-card";
import { useTicketDialog } from "./use-ticket-dialog";

const dragInstructions = {
  draggable: "Press Enter to open the ticket. The button after it moves it.",
};

export function Board() {
  const live = useProject();
  // A drag happens on the board as it was when it began: cards that others
  // move would make it miss.
  const [held, setHeld] = React.useState<typeof live | null>(null);
  const { store, project, columns, sources, tickets } = held ?? live;
  const { openNew, openEdit, dialog } = useTicketDialog();
  const [grouped, setGrouped] = React.useState(false);
  const [chosenLabel, setChosenLabel] = React.useState<string | null>(null);
  const [columnsOpen, setColumnsOpen] = React.useState(false);
  const [sourcesOpen, setSourcesOpen] = React.useState(false);
  const [drop, setDrop] = React.useState<Drop | null>(null);
  const [moved, setMoved] = React.useState("");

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
    moveTo(String(event.active.id), target.column, target.index);
  }

  /** Moves a ticket to a place among the cards that are shown. */
  function moveTo(id: string, column: string, index: number) {
    const others = (list: Ticket[]) =>
      inColumn(list, column).filter((t) => t.id !== id);
    void store.moveTicket(
      id,
      column,
      fullPosition(others(live.tickets), others(boardTickets), index)
    );
  }

  /** The same with the menu, which leaves the focus on the moved card. */
  function moveWithMenu(ticket: Ticket, column: ColumnType, index?: number) {
    if (index === undefined) void store.moveTicket(ticket.id, column.slug);
    else moveTo(ticket.id, column.slug, index);
    setMoved(
      index === undefined
        ? `${ticket.id} moved to ${column.name}`
        : `${ticket.id} moved to place ${index + 1} in ${column.name}`
    );
    // Once the card is in its new place.
    requestAnimationFrame(() =>
      requestAnimationFrame(() => focusCard(ticket, column))
    );
  }

  function movesOf(ticket: Ticket): CardMoves {
    const shown = inColumn(boardTickets, ticket.status);
    const at = shown.findIndex((t) => t.id === ticket.id);
    const column = columns.find((c) => c.slug === ticket.status);
    const step = (by: -1 | 1) =>
      column && shown[at + by]
        ? () => moveWithMenu(ticket, column, at + by)
        : undefined;
    return {
      columns,
      onMoveTo: (to) => moveWithMenu(ticket, to),
      onMoveUp: step(-1),
      onMoveDown: step(1),
    };
  }

  return (
    <Page
      title={`${project.name} · Board`}
      subtitle={
        countOf(boardTickets.length, "ticket") +
        (labelFilter ? ` with the label ${labelFilter}` : "")
      }
      actions={
        <>
          {labelFilter && (
            <Button
              variant="secondary"
              className="max-lg:hidden"
              aria-label={`Stop filtering by ${labelFilter}`}
              onClick={() => setChosenLabel(null)}
            >
              <span className="max-w-40 truncate">{labelFilter}</span>
              <X />
            </Button>
          )}
          {allLabels.length > 0 && (
            <LabelFilter
              labels={allLabels}
              chosen={labelFilter}
              onChoose={setChosenLabel}
            />
          )}
          <Toggle
            variant="outline"
            pressed={grouped}
            onPressedChange={setGrouped}
            title="Group by label"
            className="data-pressed:text-primary-text"
          >
            <Tags />
            <span className="max-lg:sr-only">Group by label</span>
          </Toggle>
          <IconButton
            label="Manage columns"
            variant="outline"
            onClick={() => setColumnsOpen(true)}
          >
            <Columns3 />
          </IconButton>
          <IconButton
            label="Manage sources"
            variant="outline"
            onClick={() => setSourcesOpen(true)}
          >
            <FolderCode />
          </IconButton>
          <Button
            onClick={() => openNew((boardColumns[0] ?? columns[0])?.slug ?? "")}
          >
            <Plus />
            <span className="max-sm:sr-only">New ticket</span>
          </Button>
        </>
      }
      className="p-0"
    >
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
          <div className="p-4">
            <LabelGroups groups={byLabel} onOpen={openEdit} />
          </div>
        ) : boardColumns.length === 0 ? (
          <NothingHere
            icon={<Columns3 />}
            title="No columns are shown on the board."
          >
            Show one with Manage columns.
          </NothingHere>
        ) : (
          // With the page's padding, which would be lost on the right.
          <div className="flex min-h-full w-max min-w-full gap-3 p-4">
            {boardColumns.map((column) => (
              <Column
                key={column.slug}
                column={column}
                tickets={inColumn(boardTickets, column.slug)}
                dropIndex={
                  drop?.column === column.slug ? drop.index : undefined
                }
                movesOf={movesOf}
                onAdd={() => openNew(column.slug)}
                onOpen={openEdit}
              />
            ))}
          </div>
        )}
      </DndContext>
      <p className="sr-only" aria-live="polite">
        {moved}
      </p>

      {dialog}
      <ColumnsDialog
        open={columnsOpen}
        onClose={() => setColumnsOpen(false)}
        store={store}
        columns={columns}
        tickets={tickets}
      />
      <SourcesDialog
        open={sourcesOpen}
        onClose={() => setSourcesOpen(false)}
        store={store}
        sources={sources}
      />
    </Page>
  );
}

/** Puts the focus on a card's menu, or on its old column if it left the board. */
function focusCard(ticket: Ticket, column: ColumnType) {
  const find = (slug: string, inside: string) =>
    document.querySelector<HTMLElement>(
      `[data-column="${CSS.escape(slug)}"] ${inside}`
    );
  const card = `[data-ticket="${CSS.escape(ticket.id)}"] [aria-haspopup]`;
  (find(column.slug, card) ?? find(ticket.status, "button"))?.focus();
}

function LabelFilter({
  labels,
  chosen,
  onChoose,
}: {
  labels: string[];
  chosen: string | null;
  onChoose: (label: string | null) => void;
}) {
  return (
    <Menu>
      <MenuTrigger
        render={
          <Button
            variant="outline"
            title="Filter by label"
            className={chosen ? "text-primary-text" : undefined}
          />
        }
      >
        <ListFilter />
        <span className="max-lg:sr-only">Filter</span>
      </MenuTrigger>
      <MenuPopup align="end" className="min-w-44">
        <MenuGroup>
          <MenuGroupLabel>Label</MenuGroupLabel>
          <MenuRadioGroup value={chosen} onValueChange={onChoose}>
            <MenuRadioItem value={null} closeOnClick>
              All
            </MenuRadioItem>
            {labels.map((l) => (
              <MenuRadioItem key={l} value={l} closeOnClick>
                {l}
              </MenuRadioItem>
            ))}
          </MenuRadioGroup>
        </MenuGroup>
      </MenuPopup>
    </Menu>
  );
}
