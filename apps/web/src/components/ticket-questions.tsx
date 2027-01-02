import * as React from "react";
import { errorMessage } from "@/api/client";
import { ErrorText } from "@/components/message";
import { Button } from "@/components/ui/button";
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field";
import { Textarea } from "@/components/ui/textarea";
import { isOpen, type Drafts } from "@/components/use-waiting";
import { hasTokens, tokensText } from "@/lib/agents";
import type { Question, Spec, Waiting } from "@/lib/types";
import { questionsStore } from "@/store/questions";

/**
 * What an agent waits for about one ticket: answers, or approval of a spec. It
 * may be inside another form, so it has none of its own.
 */
export function TicketQuestions({
  waiting,
  drafts,
  onDrafts,
  withAnswered = false,
}: {
  waiting: Waiting;
  drafts: Drafts;
  onDrafts: React.Dispatch<React.SetStateAction<Drafts>>;
  /** Shows the earlier answers too. */
  withAnswered?: boolean;
}) {
  const open = waiting.questions.filter(isOpen);
  const answered = withAnswered
    ? waiting.questions.filter((q) => !isOpen(q))
    : [];
  return (
    <>
      {open.map((q) => (
        <OpenQuestion
          key={q.id}
          question={q}
          draft={drafts.answers[q.id] ?? ""}
          onDraft={(text) =>
            onDrafts((d) => ({ ...d, answers: { ...d.answers, [q.id]: text } }))
          }
        />
      ))}
      {waiting.specs.map((s) => (
        <ProposedSpec
          key={s.ticket}
          spec={s}
          drafts={drafts}
          onDrafts={onDrafts}
        />
      ))}
      {answered.length > 0 && (
        <details className="text-sm">
          <summary className="cursor-pointer rounded-sm text-muted-foreground outline-none focus-visible:ring-2 focus-visible:ring-ring">
            Answered questions ({answered.length})
          </summary>
          <dl className="mt-2 space-y-2">
            {answered.map((q) => (
              <div key={q.id}>
                <dt className="wrap-anywhere whitespace-pre-wrap text-muted-foreground">
                  {q.question}
                </dt>
                <dd className="wrap-anywhere whitespace-pre-wrap">{q.answer}</dd>
              </div>
            ))}
          </dl>
        </details>
      )}
    </>
  );
}

/** Runs one request at a time, and keeps why it failed. */
function useSend() {
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState("");
  async function send(action: () => Promise<unknown>) {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      await action();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }
  return { busy, error, send };
}

const box = "grid gap-3 rounded-lg border bg-muted/40 p-3";

function OpenQuestion({
  question: q,
  draft,
  onDraft,
}: {
  question: Question;
  draft: string;
  onDraft: (text: string) => void;
}) {
  const { busy, error, send } = useSend();
  const offers = [
    ...q.choices,
    ...(q.suggestion && !q.choices.includes(q.suggestion)
      ? [q.suggestion]
      : []),
  ];
  return (
    <div className={box} data-question={q.id}>
      <Field>
        <FieldLabel className="wrap-anywhere whitespace-pre-wrap leading-snug">
          {q.question}
        </FieldLabel>
        {offers.length > 0 && (
          <div className="flex max-w-full flex-wrap gap-1.5">
            {offers.map((text) => (
              <Button
                key={text}
                variant="outline"
                size="sm"
                aria-pressed={draft === text}
                data-pressed={draft === text ? "" : undefined}
                className="h-auto! max-w-full whitespace-normal py-1 text-left"
                onClick={() => onDraft(text)}
              >
                <span className="wrap-anywhere">{text}</span>
                {text === q.suggestion && (
                  <span className="text-muted-foreground text-xs">
                    Suggested
                  </span>
                )}
              </Button>
            ))}
          </div>
        )}
        <Textarea
          value={draft}
          placeholder="Your answer…"
          onChange={(e) => onDraft(e.target.value)}
        />
      </Field>
      {error && <ErrorText>{error}</ErrorText>}
      <Button
        size="sm"
        className="justify-self-end"
        disabled={!draft.trim()}
        loading={busy}
        onClick={() =>
          void send(() => questionsStore.answer(q.ticket, q.id, draft))
        }
      >
        Answer
      </Button>
    </div>
  );
}

function ProposedSpec({
  spec,
  drafts,
  onDrafts,
}: {
  spec: Spec;
  drafts: Drafts;
  onDrafts: React.Dispatch<React.SetStateAction<Drafts>>;
}) {
  const { busy, error, send } = useSend();
  const mine = drafts.spec;
  // The agent proposed another one while the user was changing this one.
  const isReplaced = mine !== undefined && mine.id !== spec.id;
  const text = mine?.text ?? spec.text;
  const { feedback } = drafts;
  return (
    <div className={box} data-spec={spec.id}>
      <Field>
        <FieldLabel>Proposed spec</FieldLabel>
        <Textarea
          value={text}
          onChange={(e) => {
            const text = e.target.value;
            onDrafts((d) => ({ ...d, spec: { id: d.spec?.id ?? spec.id, text } }));
          }}
        />
        <FieldDescription>
          An agent wrote this. Approving adds it to the description, and moves
          the ticket to Todo if it isn’t that far yet. You can change it first.
          {hasTokens(spec.tokens) && ` Refining this took ${tokensText(spec.tokens)}.`}
        </FieldDescription>
      </Field>
      {isReplaced && (
        <div
          role="status"
          className="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-warning/8 px-3 py-2 text-sm text-warning-foreground"
        >
          The agent proposed another one while you were changing this.
          <Button
            variant="outline"
            size="sm"
            onClick={() => onDrafts((d) => ({ ...d, spec: undefined }))}
          >
            Show the new one
          </Button>
        </div>
      )}
      {feedback !== undefined && (
        <Field>
          <FieldLabel>What should be different?</FieldLabel>
          <Textarea
            autoFocus
            value={feedback}
            onChange={(e) => {
              const feedback = e.target.value;
              onDrafts((d) => ({ ...d, feedback }));
            }}
          />
        </Field>
      )}
      {error && <ErrorText>{error}</ErrorText>}
      <div className="flex flex-wrap justify-end gap-2">
        {feedback === undefined ? (
          <>
            <Button
              variant="outline"
              size="sm"
              disabled={busy || isReplaced}
              onClick={() => onDrafts((d) => ({ ...d, feedback: "" }))}
            >
              Ask for changes
            </Button>
            <Button
              size="sm"
              disabled={!text.trim() || isReplaced}
              loading={busy}
              onClick={() =>
                void send(async () => {
                  await questionsStore.approve(
                    spec,
                    text === spec.text ? undefined : text
                  );
                  onDrafts((d) => ({ ...d, spec: undefined }));
                })
              }
            >
              Approve
            </Button>
          </>
        ) : (
          <>
            <Button
              variant="outline"
              size="sm"
              disabled={busy}
              onClick={() => onDrafts((d) => ({ ...d, feedback: undefined }))}
            >
              Back
            </Button>
            <Button
              size="sm"
              disabled={!feedback.trim() || isReplaced}
              loading={busy}
              onClick={() =>
                void send(async () => {
                  await questionsStore.reject(spec, feedback);
                  onDrafts((d) => ({
                    ...d,
                    spec: undefined,
                    feedback: undefined,
                  }));
                })
              }
            >
              Send
            </Button>
          </>
        )}
      </div>
    </div>
  );
}
