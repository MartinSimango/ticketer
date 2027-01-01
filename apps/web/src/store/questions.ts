import { request } from "@/api/client";
import type { Spec, Waiting } from "@/lib/types";
import { refreshShownProjects } from "./project";
import { ServerStore } from "./server-store";

/**
 * What agents asked and proposed, for all tickets, with the answers given so
 * far. Specs are only those that wait for approval.
 */
class QuestionsStore extends ServerStore<Waiting> {
  protected load() {
    return request("get", "/api/v1/questions", { query: { all: true } });
  }

  answer(ticket: string, question: string, answer: string) {
    return this.write(
      () =>
        request("post", "/api/v1/tickets/{id}/answers", {
          path: { id: ticket },
          body: { answers: [{ question, answer }] },
        }),
      (data, now) => withTicket(data, ticket, now)
    );
  }

  /** Adds the spec to the ticket. text is what the user made of it, if they changed it. */
  async approve(spec: Spec, text?: string) {
    await this.write(
      () =>
        request("post", "/api/v1/tickets/{id}/spec/approve", {
          path: { id: spec.ticket },
          body: { spec: spec.id, text },
        }),
      (data) => ({
        ...data,
        specs: data.specs.filter((s) => s.id !== spec.id),
      })
    );
    refreshShownProjects(); // the ticket changed, and may have moved
  }

  reject(spec: Spec, feedback: string) {
    return this.write(
      () =>
        request("post", "/api/v1/tickets/{id}/spec/reject", {
          path: { id: spec.ticket },
          body: { spec: spec.id, feedback },
        }),
      (data, now) => withTicket(data, spec.ticket, now)
    );
  }
}

/** Replaces all that is about one ticket. */
function withTicket(data: Waiting, ticket: string, now: Waiting): Waiting {
  return {
    questions: [
      ...data.questions.filter((q) => q.ticket !== ticket),
      ...now.questions,
    ],
    specs: [...data.specs.filter((s) => s.ticket !== ticket), ...now.specs],
  };
}

export const questionsStore = new QuestionsStore();
