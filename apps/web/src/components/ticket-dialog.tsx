import * as React from "react";
import { Trash2 } from "lucide-react";
import { Dialog } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Input, Textarea, Label } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { LabelChip } from "@/components/ui/badge";
import { errorMessage } from "@/api/client";
import {
  PRIORITIES,
  TYPES,
  PRIORITY_LABELS,
  TYPE_LABELS,
  type Column,
  type Priority,
  type Ticket,
  type TicketType,
} from "@/lib/types";

const FIELDS = [
  "title",
  "description",
  "type",
  "status",
  "priority",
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
  onClose,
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
  onClose: () => void;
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

  const draft = { ...pick(saved, FIELDS), ...edits } as TicketFields;
  const edited = FIELDS.filter((f) => f in edits);
  const conflicts = edited.filter(
    (f) => !isSame(saved[f], before[f]) && !isSame(saved[f], edits[f])
  );
  // While busy, it may be this dialog that changes or deletes it.
  const isDeleted = id !== undefined && !current && !busy;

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
    <Dialog
      open={open}
      onClose={() => {
        if (!busy) onClose();
      }}
      title={id ? `Edit ${id}` : "New ticket"}
    >
      <form onSubmit={submit} className="space-y-4">
        <div>
          <Label htmlFor="title">Title</Label>
          <Input
            id="title"
            value={draft.title}
            placeholder="What needs doing?"
            onChange={(e) => edit({ title: e.target.value })}
          />
        </div>

        <div>
          <Label htmlFor="description">Description</Label>
          <Textarea
            id="description"
            value={draft.description}
            placeholder="Add more detail…"
            onChange={(e) => edit({ description: e.target.value })}
          />
        </div>

        <div className="grid grid-cols-2 gap-3">
          <div>
            <Label htmlFor="type">Type</Label>
            <Select
              id="type"
              value={draft.type}
              onChange={(e) => edit({ type: e.target.value as TicketType })}
              options={TYPES.map((t) => ({ value: t, label: TYPE_LABELS[t] }))}
            />
          </div>
          <div>
            <Label htmlFor="priority">Priority</Label>
            <Select
              id="priority"
              value={draft.priority}
              onChange={(e) =>
                edit({ priority: e.target.value as Priority })
              }
              options={PRIORITIES.map((p) => ({
                value: p,
                label: PRIORITY_LABELS[p],
              }))}
            />
          </div>
        </div>

        <div className="grid grid-cols-2 gap-3">
          <div>
            <Label htmlFor="status">Status</Label>
            <Select
              id="status"
              value={draft.status}
              onChange={(e) => edit({ status: e.target.value })}
              options={columns.map((c) => ({
                value: c.slug,
                label: c.name,
              }))}
            />
          </div>
          <div>
            <Label htmlFor="assignee">Assignee</Label>
            <Input
              id="assignee"
              value={draft.assignee}
              placeholder="Who owns this?"
              onChange={(e) => edit({ assignee: e.target.value })}
            />
          </div>
        </div>

        <div>
          <Label htmlFor="labels">Labels</Label>
          <div className="flex gap-2">
            <Input
              id="labels"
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
            <Button type="button" variant="outline" onClick={addLabel}>
              Add
            </Button>
          </div>
          {draft.labels.length > 0 && (
            <div className="mt-2 flex flex-wrap gap-1.5">
              {draft.labels.map((l) => (
                <LabelChip key={l} label={l} onRemove={() => removeLabel(l)} />
              ))}
            </div>
          )}
        </div>

        {(isDeleted || conflicts.length > 0) && !busy && (
          <p
            role="status"
            className="rounded-lg bg-amber-50 px-3 py-2 text-sm text-amber-800"
          >
            {isDeleted
              ? "This ticket was deleted elsewhere. You can save what you have here as a new one."
              : `Changed elsewhere while you were editing: ${conflicts.join(", ")}. Saving replaces that with yours.`}
          </p>
        )}

        {error && (
          <p role="alert" className="text-sm text-red-600">
            {error}
          </p>
        )}

        <div className="flex items-center justify-between pt-2">
          {id && !isDeleted ? (
            <Button
              type="button"
              variant="danger"
              size="sm"
              disabled={busy}
              onClick={() => void run(() => onDelete(id))}
            >
              <Trash2 size={15} />
              Delete
            </Button>
          ) : (
            <span />
          )}
          <div className="flex gap-2">
            <Button
              type="button"
              variant="outline"
              disabled={busy}
              onClick={onClose}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={busy}>
              {isDeleted ? "Save as new" : id ? "Save" : "Create"}
            </Button>
          </div>
        </div>
      </form>
    </Dialog>
  );
}
