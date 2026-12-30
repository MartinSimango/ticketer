import * as React from "react";
import { errorMessage } from "@/api/client";
import { ErrorText } from "@/components/message";
import { Page } from "@/components/page";
import { Button } from "@/components/ui/button";
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { ThemeSetting } from "./theme-setting";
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
    <Page title="Settings" subtitle="App configuration" className="p-4 sm:p-6">
      <div className="mx-auto max-w-xl space-y-8">
        <Section
          title="Appearance"
          description="Only for this browser, and used at once."
        >
          <ThemeSetting />
        </Section>

        <Section
          title="Server"
          description="Restart Ticketer for a change to take effect."
        >
          <form onSubmit={save} className="space-y-5">
            <Field disabled={isFixed("port")}>
              <FieldLabel>Port</FieldLabel>
              <Input
                type="number"
                min={1024}
                max={65535}
                value={port}
                onChange={(e) => setPort(e.target.value)}
              />
              <Hint fixed={isFixed("port")}>
                Port Ticketer runs on (default 7331).
              </Hint>
            </Field>

            <Field disabled={isFixed("database_path")}>
              <FieldLabel>Database file</FieldLabel>
              <Input
                value={databasePath}
                onChange={(e) => setDatabasePath(e.target.value)}
              />
              <Hint fixed={isFixed("database_path")}>
                Absolute path to the SQLite database. Changing this points
                Ticketer at a different set of tickets.
              </Hint>
            </Field>

            <Field disabled={isFixed("allowed_origins")}>
              <FieldLabel>Allowed origins</FieldLabel>
              <Textarea
                value={origins}
                placeholder="http://localhost:3000"
                onChange={(e) => setOrigins(e.target.value)}
              />
              <Hint fixed={isFixed("allowed_origins")}>
                Other websites that may use Ticketer&apos;s API, one per line.
                Usually none.
              </Hint>
            </Field>

            {error && <ErrorText>{error}</ErrorText>}
            <div className="flex items-center gap-3">
              <Button type="submit" loading={saving}>
                Save
              </Button>
              {!error && (
                <span role="status" className="text-sm text-success-foreground">
                  {saved && "Saved. "}
                  {settings.restart_required && "Restart to apply."}
                </span>
              )}
            </div>
          </form>
        </Section>
      </div>
    </Page>
  );
}

function Section({
  title,
  description,
  children,
}: {
  title: string;
  description: string;
  children: React.ReactNode;
}) {
  return (
    <section className="rounded-xl border bg-card p-4 sm:p-6">
      <h2 className="font-semibold text-sm">{title}</h2>
      <p className="mt-1 mb-5 text-muted-foreground text-xs">{description}</p>
      {children}
    </section>
  );
}

function Hint({
  fixed,
  children,
}: {
  fixed: boolean;
  children: React.ReactNode;
}) {
  return (
    <FieldDescription>
      {fixed
        ? "Set by an environment variable, so it can't be changed here."
        : children}
    </FieldDescription>
  );
}
