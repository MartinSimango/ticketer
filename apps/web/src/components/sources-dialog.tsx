import * as React from "react";
import { Pencil, Trash2 } from "lucide-react";
import { errorMessage } from "@/api/client";
import { FormDialog } from "@/components/form-dialog";
import { ErrorText } from "@/components/message";
import { Button } from "@/components/ui/button";
import { Field, FieldLabel } from "@/components/ui/field";
import { IconButton } from "@/components/ui/icon-button";
import { Input } from "@/components/ui/input";
import type { Source } from "@/lib/types";
import type { ProjectStore } from "@/store/project";

interface SourcesProps {
  store: ProjectStore;
  sources: Source[];
}

type Fields = Pick<Source, "path" | "name" | "git_url">;

const emptySource: Fields = { path: "", name: "", git_url: "" };

/** Adds, changes and forgets the folders with a project's code. */
export function SourcesDialog({
  open,
  onClose,
  ...props
}: SourcesProps & { open: boolean; onClose: () => void }) {
  return (
    <FormDialog open={open} onClose={onClose} title="Sources">
      <SourcesEditor {...props} />
    </FormDialog>
  );
}

function SourcesEditor({ store, sources }: SourcesProps) {
  const [changing, setChanging] = React.useState<{
    slug: string;
    how: "edit" | "delete";
  } | null>(null);
  const [added, setAdded] = React.useState(0);

  const toggle = (slug: string, how: "edit" | "delete") =>
    setChanging(
      changing?.slug === slug && changing.how === how ? null : { slug, how }
    );

  return (
    <div className="space-y-4">
      <p className="text-muted-foreground text-sm">
        Where this project’s code is, so that agents don’t have to look for it.
        Ticketer changes nothing in these folders.
      </p>
      {sources.length > 0 && (
        <ul className="space-y-2">
          {sources.map((source) => (
            <li
              key={source.slug}
              aria-label={source.name}
              className="rounded-lg border p-3"
            >
              <div className="flex items-start gap-1">
                <div className="wrap-anywhere min-w-0 flex-1 text-sm">
                  <p className="font-medium">{source.name}</p>
                  <p className="text-muted-foreground">{source.path}</p>
                  {!source.found && (
                    <p className="text-warning-foreground">
                      This folder isn’t there now.
                    </p>
                  )}
                  {source.git_url && (
                    <p className="text-muted-foreground">{source.git_url}</p>
                  )}
                </div>
                <IconButton
                  size="icon-sm"
                  label={`Edit ${source.name}`}
                  aria-expanded={
                    changing?.slug === source.slug && changing.how === "edit"
                  }
                  onClick={() => toggle(source.slug, "edit")}
                >
                  <Pencil />
                </IconButton>
                <IconButton
                  size="icon-sm"
                  label={`Delete ${source.name}`}
                  aria-expanded={
                    changing?.slug === source.slug && changing.how === "delete"
                  }
                  onClick={() => toggle(source.slug, "delete")}
                >
                  <Trash2 />
                </IconButton>
              </div>
              {changing?.slug === source.slug &&
                (changing.how === "edit" ? (
                  <SourceForm
                    className="mt-3"
                    initial={source}
                    action="Save"
                    onCancel={() => setChanging(null)}
                    onSubmit={async (changes) => {
                      await store.updateSource(source.slug, changes);
                      setChanging(null);
                    }}
                  />
                ) : (
                  <DeleteForm
                    source={source}
                    onCancel={() => setChanging(null)}
                    onDelete={() => store.deleteSource(source.slug)}
                  />
                ))}
            </li>
          ))}
        </ul>
      )}
      <SourceForm
        key={added}
        initial={emptySource}
        action="Add source"
        onSubmit={async (fields) => {
          await store.createSource({ path: "", ...fields });
          setAdded((n) => n + 1);
        }}
      />
    </div>
  );
}

/** Keeps only what was edited, and that until it is saved. */
function SourceForm({
  initial,
  action,
  className,
  onSubmit,
  onCancel,
}: {
  initial: Fields;
  action: string;
  className?: string;
  onSubmit: (edits: Partial<Fields>) => Promise<unknown>;
  onCancel?: () => void;
}) {
  const [edits, setEdits] = React.useState<Partial<Fields>>({});
  const { busy, error, run } = useRun();
  const isNew = initial === emptySource;

  const field = (name: keyof Fields, label: string, placeholder?: string) => (
    <Field>
      <FieldLabel>{label}</FieldLabel>
      <Input
        value={edits[name] ?? initial[name]}
        placeholder={placeholder}
        spellCheck={false}
        autoCapitalize="off"
        onChange={(e) => setEdits({ ...edits, [name]: e.target.value })}
      />
    </Field>
  );

  return (
    <form
      aria-label={isNew ? "New source" : `Edit ${initial.name}`}
      className={className}
      onSubmit={(e) => {
        e.preventDefault();
        if (!busy) void run(() => onSubmit(edits));
      }}
    >
      <div className="space-y-3">
        {field("path", "Folder", "~/code/shop")}
        {field("name", "Name", isNew ? "The folder’s name" : undefined)}
        {field("git_url", "Git address (optional)", "git@github.com:ada/shop.git")}
        {error && <ErrorText>{error}</ErrorText>}
        <div className="flex justify-end gap-2">
          {onCancel && (
            <Button type="button" variant="outline" size="sm" onClick={onCancel}>
              Cancel
            </Button>
          )}
          <Button type="submit" size="sm" loading={busy}>
            {action}
          </Button>
        </div>
      </div>
    </form>
  );
}

function DeleteForm({
  source,
  onCancel,
  onDelete,
}: {
  source: Source;
  onCancel: () => void;
  onDelete: () => Promise<unknown>;
}) {
  const { busy, error, run } = useRun();
  return (
    <div className="mt-3 space-y-3 text-sm">
      <p>Forget {source.name}? The folder and its files stay as they are.</p>
      {error && <ErrorText>{error}</ErrorText>}
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" size="sm" onClick={onCancel}>
          Cancel
        </Button>
        <Button
          type="button"
          variant="destructive"
          size="sm"
          loading={busy}
          onClick={() => void run(onDelete)}
        >
          Forget source
        </Button>
      </div>
    </div>
  );
}

/** Runs a change, and holds its error. */
function useRun() {
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState("");
  async function run(change: () => Promise<unknown>) {
    setBusy(true);
    setError("");
    try {
      await change();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }
  return { busy, error, run };
}
