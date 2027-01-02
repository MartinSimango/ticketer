import * as React from "react";
import { Trash2, X } from "lucide-react";
import { AgentStatus } from "@/components/agent-status";
import { FormDialog } from "@/components/form-dialog";
import { SelectField } from "@/components/select-field";
import { TicketQuestions } from "@/components/ticket-questions";
import { useDrafts } from "@/components/use-waiting";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Field, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { errorMessage } from "@/api/client";
import {
  EFFORTS,
  EFFORT_LABELS,
  PRIORITIES,
  TYPES,
  PRIORITY_LABELS,
  TYPE_LABELS,
  type AgentRun,
  type Column,
  type Source,
  type Ticket,
  type Waiting,
} from "@/lib/types";

const FIELDS = [
  "title",
  "description",
  "type",
  "status",
  "priority",
  "effort",
  "source",
  "assignee",
  "labels",
] as const;

/** What the form edits. */
export type TicketFields = Pick<Ticket, (typeof FIELDS)[number]>;

const isSame = (a: unknown, b: unknown) =>
  JSON.stringify(a) === JSON.stringify(b);

const pick = (
  from: Partial<TicketFields>,
  fields: readonly (keyof TicketFields)[]
): Partial<TicketFields> =>
  Object.fromEntries(fields.map((f) => [f, from[f]]));

/**
 * The form starts from `initial` when mounted, so give each opening a new key.
 *
 * It keeps only what the user edits. The other fields follow `current`, the
 * ticket as it is now, which is undefined for a new or a deleted one.
 */
export function TicketDialog({
  open,
  id,
  initial,
  current,
  columns,
  sources,
  agentRun,
  waiting,
  onClose,
  onStopAgent,
  onCreate,
  onUpdate,
  onDelete,
}: {
  open: boolean;
  /** The ticket to edit; undefined for a new one. */
  id?: string;
  initial: TicketFields;
  current?: Ticket;
  columns: Column[];
  sources: Source[];
  /** The agent at work on the ticket, or else the last one, if any. */
  agentRun?: AgentRun;
  /** What agents asked and proposed about it. */
  waiting: Waiting;
  onClose: () => void;
  onStopAgent: (run: AgentRun) => Promise<unknown>;
  onCreate: (fields: TicketFields) => Promise<unknown>;
  onUpdate: (id: string, changes: Partial<TicketFields>) => Promise<unknown>;
  onDelete: (id: string) => Promise<unknown>;
}) {
  const [saved, setSaved] = React.useState(initial);
  if (current && current !== saved) setSaved(current);
  const [edits, setEdits] = React.useState<Partial<TicketFields>>({});
  // What those fields were when the user first touched them.
  const [before, setBefore] = React.useState<Partial<TicketFields>>({});
  const [labelInput, setLabelInput] = React.useState("");
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState("");
  const { drafts, setDrafts, unsent } = useDrafts(waiting);

  const draft = { ...pick(saved, FIELDS), ...edits } as TicketFields;
  const edited = FIELDS.filter((f) => f in edits);
  const conflicts = edited.filter(
    (f) => !isSame(saved[f], before[f]) && !isSame(saved[f], edits[f])
  );
  // While busy, it may be this dialog that changes or deletes it.
  const isDeleted = id !== undefined && !current && !busy;

  // With one source, every ticket is about that.
  const hasChoice = sources.length > 1 || draft.source !== "";

  function edit(changes: Partial<TicketFields>) {
    const fields = Object.keys(changes) as (keyof TicketFields)[];
    setBefore({ ...pick(saved, fields), ...before });
    setEdits({ ...edits, ...changes });
  }

  /** Closes the dialog once the request succeeds; stays open if it fails. */
  async function run(action: () => Promise<unknown>) {
    setBusy(true);
    setError("");
    try {
      await action();
      onClose();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  function addLabel() {
    const value = labelInput.trim();
    if (!value) return;
    if (!draft.labels.some((l) => l.toLowerCase() === value.toLowerCase())) {
      edit({ labels: [...draft.labels, value] });
    }
    setLabelInput("");
  }

  function removeLabel(label: string) {
    edit({ labels: draft.labels.filter((l) => l !== label) });
  }

  function submit(e: React.FormEvent) {
    e.preventDefault();
    if (busy) return;
    if (!draft.title.trim()) {
      setError("Title is required");
      return;
    }
    if (unsent && !isDeleted) {
      setError(
        "What you wrote to the agent isn’t sent yet. Send it first, or empty it."
      );
      return;
    }
    void run(save);
  }

  async function save() {
    if (id === undefined || isDeleted) {
      await onCreate(draft);
      return;
    }
    // Only what was edited, so a change made elsewhere meanwhile isn't undone.
    const changed = edited.filter((f) => !isSame(saved[f], edits[f]));
    if (changed.length > 0) await onUpdate(id, pick(edits, changed));
  }

  return (
    <FormDialog
      open={open}
      onClose={() => {
        if (!busy) onClose();
      }}
      title={id ? `Edit ${id}` : "New ticket"}
      onSubmit={submit}
      error={error}
      footer={
        <>
          {id && !isDeleted && (
            <Button
              variant="destructive-outline"
              className="sm:mr-auto"
              disabled={busy}
              onClick={() => void run(() => onDelete(id))}
            >
              <Trash2 />
              Delete
            </Button>
          )}
          <Button variant="outline" disabled={busy} onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" loading={busy}>
            {isDeleted ? "Save as new" : id ? "Save" : "Create"}
          </Button>
        </>
      }
    >
      {agentRun && !isDeleted && (
        <AgentStatus key={agentRun.id} run={agentRun} onStop={onStopAgent} />
      )}
      {!isDeleted && (
        <TicketQuestions
          waiting={waiting}
          drafts={drafts}
          onDrafts={setDrafts}
          withAnswered
        />
      )}

      <Field>
        <FieldLabel>Title</FieldLabel>
        <Input
          value={draft.title}
          placeholder="What needs doing?"
          onChange={(e) => edit({ title: e.target.value })}
        />
      </Field>

      <Field>
        <FieldLabel>Description</FieldLabel>
        <Textarea
          value={draft.description}
          placeholder="Add more detail…"
          onChange={(e) => edit({ description: e.target.value })}
        />
      </Field>

      <div className="grid grid-cols-2 gap-4">
        <SelectField
          label="Type"
          value={draft.type}
          onChange={(type) => edit({ type })}
          options={TYPES.map((t) => ({ value: t, label: TYPE_LABELS[t] }))}
        />
        <SelectField
          label="Priority"
          value={draft.priority}
          onChange={(priority) => edit({ priority })}
          options={PRIORITIES.map((p) => ({
            value: p,
            label: PRIORITY_LABELS[p],
          }))}
        />
        <SelectField
          label="Effort"
          value={draft.effort}
          onChange={(effort) => edit({ effort })}
          options={EFFORTS.map((e) => ({ value: e, label: EFFORT_LABELS[e] }))}
        />
        <SelectField
          label="Status"
          value={draft.status}
          onChange={(status) => edit({ status })}
          options={columns.map((c) => ({ value: c.slug, label: c.name }))}
        />
        {hasChoice && (
          <SelectField
            label="Source"
            value={draft.source}
            onChange={(source) => edit({ source })}
            options={[
              { value: "", label: "Not set" },
              ...sources.map((s) => ({ value: s.slug, label: s.name })),
            ]}
          />
        )}
        <Field className={hasChoice ? undefined : "col-span-2"}>
          <FieldLabel>Assignee</FieldLabel>
          <Input
            value={draft.assignee}
            placeholder="Who owns this?"
            onChange={(e) => edit({ assignee: e.target.value })}
          />
        </Field>
      </div>

      <Field>
        <FieldLabel>Labels</FieldLabel>
        <div className="flex w-full gap-2">
          <Input
            value={labelInput}
            placeholder="Add a label and press Enter"
            onChange={(e) => setLabelInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                addLabel();
              }
            }}
          />
          <Button variant="outline" onClick={addLabel}>
            Add
          </Button>
        </div>
        {draft.labels.length > 0 && (
          <div className="flex max-w-full flex-wrap gap-1.5">
            {draft.labels.map((l) => (
              <Badge
                key={l}
                variant="secondary"
                size="lg"
                className="max-w-full shrink pr-0 font-normal"
              >
                <span className="truncate">{l}</span>
                <button
                  type="button"
                  aria-label={`Remove ${l}`}
                  onClick={() => removeLabel(l)}
                  className="relative flex h-full cursor-pointer items-center rounded-sm px-1 text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring pointer-coarse:after:absolute pointer-coarse:after:-inset-2.5"
                >
                  <X aria-hidden />
                </button>
              </Badge>
            ))}
          </div>
        )}
      </Field>

      {(isDeleted || conflicts.length > 0) && !busy && (
        <p
          role="status"
          className="rounded-lg bg-warning/8 px-3 py-2 text-sm text-warning-foreground"
        >
          {isDeleted
            ? "This ticket was deleted elsewhere. You can save what you have here as a new one."
            : `Changed elsewhere while you were editing: ${conflicts.join(", ")}. Saving replaces that with yours.`}
        </p>
      )}
    </FormDialog>
  );
}
