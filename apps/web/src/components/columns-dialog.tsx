import * as React from "react";
import { ArrowDown, ArrowUp, Check, Eye, EyeOff, Trash2 } from "lucide-react";
import { errorMessage } from "@/api/client";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import type { Column, Ticket } from "@/lib/types";
import type { ProjectStore } from "@/store/project";

interface ColumnsProps {
  store: ProjectStore;
  columns: Column[];
  tickets: Ticket[];
}

/** Adds, renames, reorders, shows, hides and deletes a project's columns. */
export function ColumnsDialog({
  open,
  onClose,
  ...props
}: ColumnsProps & { open: boolean; onClose: () => void }) {
  return (
    <Dialog open={open} onClose={onClose} title="Columns">
      <ColumnsEditor {...props} />
    </Dialog>
  );
}

function ColumnsEditor({ store, columns, tickets }: ColumnsProps) {
  const [newName, setNewName] = React.useState("");
  const [toDelete, setToDelete] = React.useState<string | null>(null);
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState("");

  /** Runs a change, shows its error, and says whether it worked. */
  async function run(change: () => Promise<unknown>): Promise<boolean> {
    setBusy(true);
    setError("");
    try {
      await change();
      return true;
    } catch (err) {
      setError(errorMessage(err));
      return false;
    } finally {
      setBusy(false);
    }
  }

  async function add(e: React.FormEvent) {
    e.preventDefault();
    if (busy) return;
    if (await run(() => store.createColumn(newName))) setNewName("");
  }

  function move(index: number, by: -1 | 1, button: HTMLButtonElement) {
    const target = index + by;
    if (target < 0 || target >= columns.length) return;
    const slugs = columns.map((c) => c.slug);
    slugs.splice(target, 0, ...slugs.splice(index, 1));
    void run(() => store.reorderColumns(slugs));
    // The browser drops the focus from a row that is moved in the page.
    requestAnimationFrame(() => button.focus());
  }

  return (
    <div className="space-y-4">
      <ul className="-mx-2 max-h-96 space-y-1 overflow-y-auto px-2 py-1">
        {columns.map((column, i) => (
          <li key={column.slug} aria-label={column.name}>
            <div className="flex items-center gap-1">
              <IconButton
                label={`Move ${column.name} up`}
                aria-disabled={i === 0}
                onClick={(e) => move(i, -1, e.currentTarget)}
              >
                <ArrowUp size={14} />
              </IconButton>
              <IconButton
                label={`Move ${column.name} down`}
                aria-disabled={i === columns.length - 1}
                onClick={(e) => move(i, 1, e.currentTarget)}
              >
                <ArrowDown size={14} />
              </IconButton>
              <NameForm
                column={column}
                onRename={(name) =>
                  run(() => store.updateColumn(column.slug, { name }))
                }
              />
              <IconButton
                label={
                  column.on_board
                    ? `Hide ${column.name} from the board`
                    : `Show ${column.name} on the board`
                }
                onClick={() =>
                  void run(() =>
                    store.updateColumn(column.slug, {
                      on_board: !column.on_board,
                    })
                  )
                }
              >
                {column.on_board ? <Eye size={14} /> : <EyeOff size={14} />}
              </IconButton>
              <IconButton
                label={`Delete ${column.name}`}
                disabled={columns.length === 1}
                onClick={() => {
                  setError("");
                  setToDelete(toDelete === column.slug ? null : column.slug);
                }}
              >
                <Trash2 size={14} />
              </IconButton>
            </div>
            {toDelete === column.slug && (
              <DeleteForm
                column={column}
                others={columns.filter((c) => c !== column)}
                count={tickets.filter((t) => t.status === column.slug).length}
                busy={busy}
                onCancel={() => setToDelete(null)}
                onDelete={async (moveTo) => {
                  if (await run(() => store.deleteColumn(column.slug, moveTo)))
                    setToDelete(null);
                }}
              />
            )}
          </li>
        ))}
      </ul>

      <form onSubmit={add} className="flex gap-2">
        <Input
          value={newName}
          aria-label="New column name"
          placeholder="Add a column"
          onChange={(e) => setNewName(e.target.value)}
        />
        <Button type="submit" variant="outline" disabled={busy}>
          Add
        </Button>
      </form>

      {error && (
        <p role="alert" className="text-sm text-red-600">
          {error}
        </p>
      )}
    </div>
  );
}

/** A column's name. Once edited, Enter or the check mark saves it. */
function NameForm({
  column,
  onRename,
}: {
  column: Column;
  onRename: (name: string) => Promise<boolean>;
}) {
  const [draft, setDraft] = React.useState<string | null>(null);
  const edited = draft !== null && draft !== column.name;

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (edited && (await onRename(draft))) setDraft(null);
  }

  return (
    <form onSubmit={submit} className="flex flex-1 items-center gap-1">
      <Input
        value={draft ?? column.name}
        aria-label={`Name of ${column.name}`}
        className="h-8 px-2"
        onChange={(e) => setDraft(e.target.value)}
      />
      {edited && (
        <IconButton type="submit" label={`Save the name of ${column.name}`}>
          <Check size={14} />
        </IconButton>
      )}
    </form>
  );
}

function DeleteForm({
  column,
  others,
  count,
  busy,
  onCancel,
  onDelete,
}: {
  column: Column;
  others: Column[];
  count: number;
  busy: boolean;
  onCancel: () => void;
  onDelete: (moveTo?: string) => void;
}) {
  const [chosen, setChosen] = React.useState("");
  const moveTo = others.some((c) => c.slug === chosen)
    ? chosen
    : others[0]?.slug;

  return (
    <div className="my-1 space-y-3 rounded-lg bg-brand-50 p-3 text-sm text-foreground">
      {count > 0 ? (
        <label className="block">
          <span className="mb-1.5 block">
            Delete {column.name} and move its {count}{" "}
            {count === 1 ? "ticket" : "tickets"} to
          </span>
          <Select
            value={moveTo}
            onChange={(e) => setChosen(e.target.value)}
            options={others.map((c) => ({ value: c.slug, label: c.name }))}
          />
        </label>
      ) : (
        <p>Delete {column.name}? It has no tickets.</p>
      )}
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" size="sm" onClick={onCancel}>
          Cancel
        </Button>
        <Button
          type="button"
          variant="danger"
          size="sm"
          disabled={busy}
          onClick={() => onDelete(count > 0 ? moveTo : undefined)}
        >
          Delete column
        </Button>
      </div>
    </div>
  );
}

function IconButton({
  label,
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement> & { label: string }) {
  return (
    <button
      type="button"
      title={label}
      aria-label={label}
      className="rounded-lg p-1.5 text-muted outline-brand-500 transition-colors hover:bg-brand-50 hover:text-brand-700 focus-visible:outline-2 disabled:opacity-30 aria-disabled:opacity-30"
      {...props}
    />
  );
}
