import * as React from "react";
import { ArrowDown, ArrowUp, Check, Eye, EyeOff, Trash2 } from "lucide-react";
import { errorMessage } from "@/api/client";
import { FormDialog } from "@/components/form-dialog";
import { ErrorText } from "@/components/message";
import { SelectField } from "@/components/select-field";
import { Button } from "@/components/ui/button";
import { IconButton } from "@/components/ui/icon-button";
import { Input } from "@/components/ui/input";
import { countOf } from "@/lib/tickets";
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
    <FormDialog open={open} onClose={onClose} title="Columns">
      <ColumnsEditor {...props} />
    </FormDialog>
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
      <ul className="space-y-1">
        {columns.map((column, i) => (
          <li key={column.slug} aria-label={column.name}>
            <div className="flex items-center gap-1">
              <IconButton
                size="icon-sm"
                label={`Move ${column.name} up`}
                className="aria-disabled:opacity-40"
                aria-disabled={i === 0}
                onClick={(e) => move(i, -1, e.currentTarget)}
              >
                <ArrowUp />
              </IconButton>
              <IconButton
                size="icon-sm"
                label={`Move ${column.name} down`}
                className="aria-disabled:opacity-40"
                aria-disabled={i === columns.length - 1}
                onClick={(e) => move(i, 1, e.currentTarget)}
              >
                <ArrowDown />
              </IconButton>
              <NameForm
                column={column}
                onRename={(name) =>
                  run(() => store.updateColumn(column.slug, { name }))
                }
              />
              <IconButton
                size="icon-sm"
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
                {column.on_board ? <Eye /> : <EyeOff />}
              </IconButton>
              <IconButton
                size="icon-sm"
                label={`Delete ${column.name}`}
                disabled={columns.length === 1}
                onClick={() => {
                  setError("");
                  setToDelete(toDelete === column.slug ? null : column.slug);
                }}
              >
                <Trash2 />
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
        <Button type="submit" disabled={busy}>
          Add
        </Button>
      </form>

      {error && <ErrorText>{error}</ErrorText>}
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
    <form onSubmit={submit} className="flex min-w-0 flex-1 items-center gap-1">
      <Input
        value={draft ?? column.name}
        aria-label={`Name of ${column.name}`}
        onChange={(e) => setDraft(e.target.value)}
      />
      {edited && (
        <IconButton type="submit" size="icon-sm" label={`Save the name of ${column.name}`}>
          <Check />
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
    <div className="my-1 space-y-3 rounded-lg border bg-muted p-3 text-sm">
      {count > 0 && moveTo !== undefined ? (
        <SelectField
          label={`Delete ${column.name} and move its ${countOf(count, "ticket")} to`}
          value={moveTo}
          onChange={setChosen}
          options={others.map((c) => ({ value: c.slug, label: c.name }))}
        />
      ) : (
        <p>Delete {column.name}? It has no tickets.</p>
      )}
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" size="sm" onClick={onCancel}>
          Cancel
        </Button>
        <Button
          type="button"
          variant="destructive"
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
