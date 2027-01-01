import { Link } from "react-router";
import { MessageCircleQuestion } from "lucide-react";
import { ErrorMessage, NothingHere } from "@/components/message";
import { Notice } from "@/components/notice";
import { Page } from "@/components/page";
import { TicketQuestions } from "@/components/ticket-questions";
import {
  aboutTicket,
  countWaiting,
  isOpen,
  useDrafts,
} from "@/components/use-waiting";
import type { Waiting } from "@/lib/types";
import { questionsStore } from "@/store/questions";
import { useStore } from "@/store/server-store";

/** All that agents wait for, by ticket, the oldest first. */
export function QuestionsPage() {
  const state = useStore(questionsStore);
  if (state.status === "failed") {
    return (
      <ErrorMessage
        message={state.message}
        onRetry={() => questionsStore.refresh()}
      />
    );
  }
  if (state.status === "loading") return <Page title="Questions">{null}</Page>;

  const { questions, specs } = state.data;
  const count = countWaiting(state.data);
  const titles = new Map(
    [...questions.filter(isOpen), ...specs].map((w) => [
      w.ticket,
      w.ticket_title,
    ])
  );
  return (
    <Page
      title="Questions"
      subtitle={count === 0 ? undefined : `${count} waiting for you`}
    >
      {count === 0 && (
        <NothingHere icon={<MessageCircleQuestion />} title="Nothing waits for you">
          Questions that agents ask about tickets, and the specs they propose,
          show up here.
        </NothingHere>
      )}
      <div className="mx-auto max-w-2xl space-y-6">
        {[...titles].map(([ticket, title]) => (
          <TicketSection
            key={ticket}
            ticket={ticket}
            title={title}
            waiting={aboutTicket(state.data, ticket)}
          />
        ))}
      </div>
      <Notice
        message={state.notice}
        onDismiss={() => questionsStore.dismissNotice()}
      />
    </Page>
  );
}

function TicketSection({
  ticket,
  title,
  waiting,
}: {
  ticket: string;
  title: string;
  waiting: Waiting;
}) {
  const { drafts, setDrafts } = useDrafts(waiting);
  return (
    <section aria-label={ticket} className="grid gap-3">
      <h2 className="wrap-anywhere text-sm">
        <Link
          to={`/projects/${ticket.slice(0, ticket.lastIndexOf("-"))}`}
          className="rounded-sm font-medium outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring"
        >
          <span className="mr-2 text-muted-foreground text-xs tabular-nums">
            {ticket}
          </span>
          {title}
        </Link>
      </h2>
      <TicketQuestions
        waiting={waiting}
        drafts={drafts}
        onDrafts={setDrafts}
      />
    </section>
  );
}
