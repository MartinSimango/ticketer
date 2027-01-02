import type * as React from "react";
import {
  BookOpen,
  Bug,
  CircleAlert,
  FileCheck,
  Gauge,
  Layers,
  MessageCircleQuestion,
  SquareCheck,
  type LucideIcon,
} from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { aboutTicket, countWaiting, useQuestions } from "@/components/use-waiting";
import {
  EFFORT_LABELS,
  PRIORITY_LABELS,
  TYPE_LABELS,
  type Effort,
  type Priority,
  type TicketType,
} from "@/lib/types";
import { cn } from "@/lib/utils";

const typeIcons: Record<TicketType, LucideIcon> = {
  story: BookOpen,
  task: SquareCheck,
  bug: Bug,
  epic: Layers,
};

/** Quiet, so that only an urgent ticket stands out. */
export function PriorityIcon({ priority }: { priority: Priority }) {
  if (priority === "urgent") {
    return (
      <Badge variant="error" className="h-4.5 text-xs">
        <CircleAlert aria-hidden />
        {PRIORITY_LABELS.urgent}
      </Badge>
    );
  }
  const bars = { low: 1, medium: 2, high: 3 }[priority];
  return (
    <Named name={`${PRIORITY_LABELS[priority]} priority`}>
      <svg aria-hidden viewBox="0 0 14 14" className="size-3.5 fill-current">
        {[0, 1, 2].map((i) => (
          <rect
            key={i}
            x={1 + i * 4.5}
            y={9 - i * 3.5}
            width="3"
            height={4 + i * 3.5}
            rx="1"
            opacity={i < bars ? 1 : 0.25}
          />
        ))}
      </svg>
    </Named>
  );
}

/** Nothing if nobody said how much work it is. */
export function EffortBadge({ effort }: { effort: Effort }) {
  if (effort === "none") return null;
  return (
    <Named name={`${EFFORT_LABELS[effort]} effort`}>
      <span aria-hidden className="flex items-center gap-1">
        <Gauge className="size-3.5" />
        {EFFORT_LABELS[effort]}
      </span>
    </Named>
  );
}

/** Says that the user approved a spec for it. */
export function RefinedIcon({ refined }: { refined: boolean }) {
  if (!refined) return null;
  return (
    <Named name="Refined">
      <FileCheck aria-hidden className="size-3.5" />
    </Named>
  );
}

/** Says that an agent waits for the user. Nothing if none does. */
export function WaitingIcon({ ticket }: { ticket: string }) {
  if (countWaiting(aboutTicket(useQuestions(), ticket)) === 0) return null;
  return (
    <Named name="Waiting for you">
      <MessageCircleQuestion aria-hidden className="size-3.5 text-info-foreground" />
    </Named>
  );
}

export function TypeIcon({ type }: { type: TicketType }) {
  const Icon = typeIcons[type];
  return (
    <Named name={TYPE_LABELS[type]}>
      <Icon aria-hidden className="size-3.5" />
    </Named>
  );
}

function Named({ name, children }: { name: string; children: React.ReactNode }) {
  return (
    <span role="img" aria-label={name} title={name} className="shrink-0">
      {children}
    </span>
  );
}

export function LabelBadge({
  label,
  className,
}: {
  label: string;
  className?: string;
}) {
  return (
    <Badge
      variant="outline"
      title={label}
      className={cn("h-4.5 min-w-0 shrink font-normal text-muted-foreground text-xs", className)}
    >
      <span className="max-w-40 truncate">{label}</span>
    </Badge>
  );
}

export function Count({ count }: { count: number }) {
  return (
    <span className="text-muted-foreground text-xs tabular-nums">{count}</span>
  );
}

export function Assignee({
  name,
  className,
}: {
  name: string;
  className?: string;
}) {
  return (
    <span
      role="img"
      aria-label={`Assigned to ${name}`}
      title={name}
      className={cn(
        "flex size-5 shrink-0 items-center justify-center rounded-full bg-secondary font-medium text-[.625rem] text-secondary-foreground",
        className
      )}
    >
      {name.slice(0, 2).toUpperCase()}
    </span>
  );
}
