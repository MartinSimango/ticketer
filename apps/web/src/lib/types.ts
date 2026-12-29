import type { components } from "@/api/schema.gen";

type Schemas = components["schemas"];

export type Project = Schemas["Project"];
export type Column = Schemas["Column"];
export type Ticket = Schemas["Ticket"];
export type Priority = Schemas["TicketPriority"];
export type TicketType = Schemas["TicketType"];

export const PRIORITY_LABELS: Record<Priority, string> = {
  low: "Low",
  medium: "Medium",
  high: "High",
  urgent: "Urgent",
};

export const TYPE_LABELS: Record<TicketType, string> = {
  story: "Story",
  task: "Task",
  bug: "Bug",
  epic: "Epic",
};

export const PRIORITIES = Object.keys(PRIORITY_LABELS) as Priority[];
export const TYPES = Object.keys(TYPE_LABELS) as TicketType[];
