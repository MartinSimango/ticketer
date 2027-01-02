import type { components } from "@/api/schema.gen";

type Schemas = components["schemas"];

export type Project = Schemas["Project"];
export type Column = Schemas["Column"];
export type Source = Schemas["Source"];
export type AgentRun = Schemas["AgentRun"];
export type Tokens = Schemas["Tokens"];
export type Question = Schemas["Question"];
export type Spec = Schemas["Spec"];
export type Waiting = Schemas["Waiting"];
export type Ticket = Schemas["Ticket"];
export type Priority = Schemas["TicketPriority"];
export type Effort = Schemas["TicketEffort"];
export type TicketType = Schemas["TicketType"];

export const PRIORITY_LABELS: Record<Priority, string> = {
  low: "Low",
  medium: "Medium",
  high: "High",
  urgent: "Urgent",
};

export const EFFORT_LABELS: Record<Effort, string> = {
  none: "Not set",
  low: "Low",
  medium: "Medium",
  high: "High",
};

export const TYPE_LABELS: Record<TicketType, string> = {
  story: "Story",
  task: "Task",
  bug: "Bug",
  epic: "Epic",
};

export const PRIORITIES = Object.keys(PRIORITY_LABELS) as Priority[];
export const EFFORTS = Object.keys(EFFORT_LABELS) as Effort[];
export const TYPES = Object.keys(TYPE_LABELS) as TicketType[];
