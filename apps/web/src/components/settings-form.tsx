import * as React from "react";
import { errorMessage } from "@/api/client";
import { Button } from "@/components/ui/button";
import { Input, Label, Textarea } from "@/components/ui/input";
import type { Settings, SettingsStore } from "@/store/settings";

export function SettingsForm({
  settings,
  store,
}: {
  settings: Settings;
  store: SettingsStore;
}) {
  const [port, setPort] = React.useState(String(settings.port));
  const [databasePath, setDatabasePath] = React.useState(
    settings.database_path
  );
  const [origins, setOrigins] = React.useState(
    settings.allowed_origins.join("\n")
  );
  const [saving, setSaving] = React.useState(false);
  const [saved, setSaved] = React.useState(false);
  const [error, setError] = React.useState("");

  const isFixed = (field: string) => settings.fixed_by_env.includes(field);

  async function save(e: React.FormEvent) {
    e.preventDefault();
    if (saving) return;
    setSaving(true);
    setSaved(false);
    setError("");
    try {
      const next = await store.save({
        port: isFixed("port") ? undefined : Number(port),
        database_path: isFixed("database_path") ? undefined : databasePath,
        allowed_origins: isFixed("allowed_origins")
          ? undefined
          : origins.split(/[\s,]+/).filter(Boolean),
      });
      setPort(String(next.port));
      setDatabasePath(next.database_path);
      setOrigins(next.allowed_origins.join("\n"));
      setSaved(true);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="flex h-screen flex-col">
      <header className="border-b border-border bg-surface px-6 py-4">
        <h1 className="text-base font-semibold text-foreground">Settings</h1>
        <p className="text-xs text-muted">App configuration</p>
      </header>

      <main className="flex-1 overflow-auto p-6">
        <form onSubmit={save} className="mx-auto max-w-lg space-y-5">
          <div>
            <Label htmlFor="port">Port</Label>
            <Input
              id="port"
              type="number"
              min={1024}
              max={65535}
              value={port}
              disabled={isFixed("port")}
              aria-describedby="port-hint"
              className="disabled:opacity-60"
              onChange={(e) => setPort(e.target.value)}
            />
            <Hint id="port-hint" fixed={isFixed("port")}>
              Port Ticketer runs on (default 7331). Restart it for a port change
              to take effect.
            </Hint>
          </div>

          <div>
            <Label htmlFor="database-path">Database file</Label>
            <Input
              id="database-path"
              value={databasePath}
              disabled={isFixed("database_path")}
              aria-describedby="database-path-hint"
              className="disabled:opacity-60"
              onChange={(e) => setDatabasePath(e.target.value)}
            />
            <Hint id="database-path-hint" fixed={isFixed("database_path")}>
              Absolute path to the SQLite database. Changing this points Ticketer
              at a different set of tickets after restart.
            </Hint>
          </div>

          <div>
            <Label htmlFor="allowed-origins">Allowed origins</Label>
            <Textarea
              id="allowed-origins"
              value={origins}
              placeholder="http://localhost:3000"
              disabled={isFixed("allowed_origins")}
              aria-describedby="allowed-origins-hint"
              className="disabled:opacity-60"
              onChange={(e) => setOrigins(e.target.value)}
            />
            <Hint id="allowed-origins-hint" fixed={isFixed("allowed_origins")}>
              Other websites that may use Ticketer&apos;s API, one per line.
              Usually none.
            </Hint>
          </div>

          <div className="flex items-center gap-3">
            <Button type="submit" disabled={saving}>
              {saving ? "Saving…" : "Save"}
            </Button>
            {error ? (
              <span role="alert" className="text-sm text-red-600">
                {error}
              </span>
            ) : (
              <span role="status" className="text-sm text-emerald-600">
                {saved && "Saved. "}
                {settings.restart_required && "Restart to apply."}
              </span>
            )}
          </div>
        </form>
      </main>
    </div>
  );
}

function Hint({
  id,
  fixed,
  children,
}: {
  id: string;
  fixed: boolean;
  children: React.ReactNode;
}) {
  return (
    <p id={id} className="mt-1 text-xs text-muted">
      {fixed
        ? "Set by an environment variable, so it can't be changed here."
        : children}
    </p>
  );
}
