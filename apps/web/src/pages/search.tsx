import * as React from "react";
import { Link, useLocation, useSearchParams } from "react-router";
import { errorMessage, request } from "@/api/client";
import { PriorityBadge, TypeIcon, LabelChip } from "@/components/ui/badge";
import type { Ticket } from "@/lib/types";
import { projectsStore } from "@/store/projects";
import { useStore } from "@/store/server-store";

interface Match {
  ticket: Ticket;
  onBoard: boolean;
}

/** Finds tickets, and whether each is on its project's board or its backlog. */
async function search(q: string, project?: string): Promise<Match[]> {
  const tickets = await request("get", "/api/v1/tickets", {
    query: { q, project },
  });
  const projectIds = [...new Set(tickets.map((t) => t.project_id))];
  const columns = new Map(
    await Promise.all(
      projectIds.map(async (id) => {
        const list = await request("get", "/api/v1/projects/{project}/columns", {
          path: { project: id },
        });
        return [id, list] as const;
      })
    )
  );
  return tickets.map((ticket) => ({
    ticket,
    onBoard:
      columns
        .get(ticket.project_id)
        ?.some((c) => c.slug === ticket.status && c.on_board) ?? true,
  }));
}

export function SearchPage() {
  const [params] = useSearchParams();
  const location = useLocation();
  const q = params.get("q") ?? "";
  const project = params.get("project") || undefined;

  const projectList = useStore(projectsStore);
  const projects = projectList.status === "ready" ? projectList.data : [];
  const scoped = projects.find((p) => p.key === project);

  // The answer belongs to one navigation, so submitting a search again repeats
  // it, and a late answer to an earlier one isn't shown.
  const visit = location.key;
  const [answer, setAnswer] = React.useState<{
    visit: string;
    matches?: Match[];
    error?: string;
  }>();
  const { matches, error } = answer?.visit === visit ? answer : {};

  React.useEffect(() => {
    if (!q) return;
    let current = true;
    search(q, project).then(
      (found) => current && setAnswer({ visit, matches: found }),
      (err: unknown) =>
        current && setAnswer({ visit, error: errorMessage(err) })
    );
    return () => {
      current = false;
    };
  }, [q, project, visit]);

  return (
    <div className="flex h-screen flex-col">
      <header className="border-b border-border bg-surface px-6 py-4">
        <h1 className="text-base font-semibold text-foreground">
          Search results
        </h1>
        <p className="text-xs text-muted">
          {!q ? (
            "Enter a query in the sidebar."
          ) : matches ? (
            <>
              {matches.length} match{matches.length === 1 ? "" : "es"} for “{q}”
              {scoped ? ` in ${scoped.name}` : " across all projects"}
            </>
          ) : error ? (
            "Search failed"
          ) : (
            "Searching…"
          )}
        </p>
      </header>

      <main className="flex-1 overflow-auto p-6">
        <div className="mx-auto max-w-3xl space-y-2">
          {matches?.map(({ ticket: t, onBoard }) => {
            // The API takes an id where a key goes, for a project not listed yet.
            const key =
              projects.find((p) => p.id === t.project_id)?.key ?? t.project_id;
            return (
              <Link
                key={t.id}
                to={onBoard ? `/projects/${key}` : `/projects/${key}/backlog`}
                className="flex items-center gap-3 rounded-xl border border-border bg-surface px-4 py-3 shadow-sm hover:border-brand-200 hover:shadow-md"
              >
                <TypeIcon type={t.type} />
                <span className="w-20 shrink-0 text-xs font-medium text-brand-600">
                  {t.id}
                </span>
                <span className="flex-1 truncate text-sm font-medium text-foreground">
                  {t.title}
                </span>
                {t.labels.map((l) => (
                  <LabelChip key={l} label={l} />
                ))}
                <PriorityBadge priority={t.priority} />
              </Link>
            );
          })}
          {q && matches?.length === 0 && (
            <p className="py-16 text-center text-sm text-muted">
              No tickets matched your search.
            </p>
          )}
          {error && (
            <p
              role="alert"
              className="py-16 text-center text-sm text-red-600"
            >
              {error}
            </p>
          )}
        </div>
      </main>
    </div>
  );
}
