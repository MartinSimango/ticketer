import * as React from "react";
import type { Question, Spec, Waiting } from "@/lib/types";
import { questionsStore } from "@/store/questions";
import { useStore } from "@/store/server-store";

const nothing: Waiting = { questions: [], specs: [] };

/** What agents asked and proposed about all tickets, also what is answered. */
export function useQuestions(): Waiting {
  const state = useStore(questionsStore);
  return state.status === "ready" ? state.data : nothing;
}

export const isOpen = (q: Question) => q.answer === "";

/** How many answers and approvals agents wait for. */
export const countWaiting = ({ questions, specs }: Waiting) =>
  questions.filter(isOpen).length + specs.length;

/** The part that is about one ticket. */
export const aboutTicket = (
  { questions, specs }: Waiting,
  ticket: string
): Waiting => ({
  questions: questions.filter((q) => q.ticket === ticket),
  specs: specs.filter((s) => s.ticket === ticket),
});

/** What the user typed and didn't send yet. */
export interface Drafts {
  /** By the question's id. */
  answers: Record<string, string>;
  /** The spec as the user changed it. */
  spec?: { id: string; text: string };
  /** What is wrong with the spec, if the user is saying that. */
  feedback?: string;
}

/** Keeps the drafts, and knows whether one of them would be lost. */
export function useDrafts({ questions, specs }: Waiting) {
  const [drafts, setDrafts] = React.useState<Drafts>({ answers: {} });
  const spec: Spec | undefined = specs[0];
  return {
    drafts,
    setDrafts,
    unsent:
      questions.some((q) => isOpen(q) && drafts.answers[q.id]?.trim()) ||
      (spec !== undefined &&
        (Boolean(drafts.feedback?.trim()) ||
          (drafts.spec !== undefined && drafts.spec.text !== spec.text))),
  };
}
