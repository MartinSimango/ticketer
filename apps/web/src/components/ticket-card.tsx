import * as React from "react";
import { useDraggable } from "@dnd-kit/core";
import { ArrowDown, ArrowUp, Ellipsis } from "lucide-react";
import { motion, useReducedMotion } from "motion/react";
import { AgentBadge } from "@/components/agent-status";
import { useProject } from "@/components/project-layout";
import {
  Assignee,
  LabelBadge,
  EffortBadge,
  PriorityIcon,
  RefinedIcon,
  TypeIcon,
  WaitingIcon,
} from "@/components/ticket-badges";
import { Button } from "@/components/ui/button";
import {
  Menu,
  MenuGroup,
  MenuGroupLabel,
  MenuItem,
  MenuPopup,
  MenuSeparator,
  MenuTrigger,
} from "@/components/ui/menu";
import { agentOf } from "@/lib/agents";
import { springMomentum } from "@/lib/motion";
import type { Column, Ticket } from "@/lib/types";
import { cn } from "@/lib/utils";

/** Where a card's menu can move it. Each must see to where the focus goes. */
export interface CardMoves {
  columns: Column[];
  onMoveTo: (column: Column) => void;
  /** Undefined at the top of its column. */
  onMoveUp?: () => void;
  /** Undefined at the bottom of its column. */
  onMoveDown?: () => void;
}

export function TicketCard({
  ticket,
  onOpen,
  moves,
  draggable = false,
}: {
  ticket: Ticket;
  onOpen: (t: Ticket) => void;
  moves?: CardMoves;
  draggable?: boolean;
}) {
  const reduceMotion = useReducedMotion();
  const { agentRuns } = useProject();
  const { attributes, listeners, setNodeRef, transform, isDragging } =
    useDraggable({ id: ticket.id, disabled: !draggable });

  return (
    <motion.article
      ref={setNodeRef}
      {...(draggable && listeners)}
      data-ticket={ticket.id}
      // Tracks the pointer 1:1 while dragging; springs back on release.
      animate={{ x: transform?.x ?? 0, y: transform?.y ?? 0 }}
      transition={
        isDragging
          ? { duration: 0 }
          : reduceMotion
            ? { duration: 0.2 }
            : springMomentum
      }
      className={cn(
        "group/card relative rounded-lg border bg-card p-3 text-card-foreground shadow-xs/5 transition-[border-color,box-shadow] duration-150 hover:border-foreground/20",
        draggable && "cursor-grab active:cursor-grabbing",
        isDragging && "z-50 border-foreground/20 shadow-lg/15"
      )}
    >
      <div className="flex items-start gap-1">
        <h3 className="min-w-0 flex-1 font-medium text-sm leading-snug">
          {/* Covers the card, so that all of it opens the ticket. */}
          <button
            type="button"
            aria-describedby={
              draggable ? attributes["aria-describedby"] : undefined
            }
            onClick={() => onOpen(ticket)}
            className="wrap-anywhere cursor-[inherit] text-left outline-none after:absolute after:inset-0 after:rounded-[calc(var(--radius-lg)-1px)] focus-visible:after:ring-2 focus-visible:after:ring-ring"
          >
            {ticket.title}
          </button>
        </h3>
        {moves && <MoveMenu ticket={ticket} moves={moves} />}
      </div>
      {ticket.description && (
        <p className="wrap-anywhere mt-1 line-clamp-2 text-muted-foreground text-xs">
          {ticket.description}
        </p>
      )}
      {ticket.labels.length > 0 && (
        <div className="mt-2.5 flex flex-wrap gap-1">
          {ticket.labels.map((l) => (
            <LabelBadge key={l} label={l} />
          ))}
        </div>
      )}
      <div className="mt-2 flex h-5 items-center gap-2 text-muted-foreground text-xs">
        <TypeIcon type={ticket.type} />
        <span className="tabular-nums">{ticket.id}</span>
        <PriorityIcon priority={ticket.priority} />
        <EffortBadge effort={ticket.effort} />
        <RefinedIcon refined={ticket.refined} />
        <AgentBadge run={agentOf(agentRuns, ticket.id)} />
        <WaitingIcon ticket={ticket.id} />
        {ticket.assignee && (
          <Assignee name={ticket.assignee} className="ml-auto" />
        )}
      </div>
    </motion.article>
  );
}

/** What dragging does, for the keyboard and for touch. */
function MoveMenu({ ticket, moves }: { ticket: Ticket; moves: CardMoves }) {
  const moved = React.useRef(false);
  const run = (move: () => void) => () => {
    moved.current = true;
    move();
  };
  const { onMoveUp, onMoveDown, onMoveTo } = moves;
  return (
    // The menu is in the card for React, so pressing it would drag the card.
    <div className="relative z-1" onPointerDown={(e) => e.stopPropagation()}>
      <Menu
        onOpenChange={(open) => {
          if (open) moved.current = false;
        }}
      >
        <MenuTrigger
          render={
            <Button
              variant="ghost"
              size="icon-xs"
              aria-label={`Move ${ticket.id}`}
              title="Move"
              className="-mt-1 -mr-1.5 text-muted-foreground opacity-0 focus-visible:opacity-100 group-focus-within/card:opacity-100 group-hover/card:opacity-100 data-popup-open:opacity-100 pointer-coarse:opacity-100"
            />
          }
        >
          <Ellipsis />
        </MenuTrigger>
        <MenuPopup
          align="end"
          className="min-w-44"
          finalFocus={() => !moved.current}
        >
          {(onMoveUp || onMoveDown) && (
            <>
              <MenuItem
                disabled={!onMoveUp}
                onClick={onMoveUp && run(onMoveUp)}
              >
                <ArrowUp />
                Move up
              </MenuItem>
              <MenuItem
                disabled={!onMoveDown}
                onClick={onMoveDown && run(onMoveDown)}
              >
                <ArrowDown />
                Move down
              </MenuItem>
              <MenuSeparator />
            </>
          )}
          <MenuGroup>
            <MenuGroupLabel>Move to</MenuGroupLabel>
            {moves.columns
              .filter((c) => c.slug !== ticket.status)
              .map((c) => (
                <MenuItem key={c.slug} onClick={run(() => onMoveTo(c))}>
                  {c.name}
                </MenuItem>
              ))}
          </MenuGroup>
        </MenuPopup>
      </Menu>
    </div>
  );
}
