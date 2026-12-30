import * as React from "react";
import { Link, useLocation, useSearchParams } from "react-router";
import { SearchX } from "lucide-react";
import { errorMessage, request } from "@/api/client";
import { ErrorText, NothingHere } from "@/components/message";
import { Page } from "@/components/page";
import { ticketRow, TicketSummary } from "@/components/ticket-row";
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

  let subtitle: string;
  if (!q) {
    subtitle = "Enter a query in the sidebar.";
  } else if (matches) {
    const where = scoped ? ` in ${scoped.name}` : " across all projects";
    subtitle = `${matches.length} match${matches.length === 1 ? "" : "es"} for “${q}”${where}`;
  } else {
    subtitle = error ? "Search failed" : "Searching…";
  }

  return (
    <Page title="Search results" subtitle={subtitle}>
      <div className="mx-auto max-w-4xl">
        {matches && matches.length > 0 && (
          <ul className="divide-y overflow-hidden rounded-xl border bg-card">
            {matches.map(({ ticket: t, onBoard }) => {
              // The API takes an id where a key goes, for a project not listed
              // yet.
              const key =
                projects.find((p) => p.id === t.project_id)?.key ??
                t.project_id;
              return (
                <li key={t.id} className={ticketRow}>
                  <TicketSummary
                    ticket={t}
                    title={
                      <Link
                        to={
                          onBoard
                            ? `/projects/${key}`
                            : `/projects/${key}/backlog`
                        }
                        className="outline-none after:absolute after:inset-0 focus-visible:after:ring-2 focus-visible:after:ring-ring focus-visible:after:ring-inset"
                      >
                        {t.title}
                      </Link>
                    }
                  />
                </li>
              );
            })}
          </ul>
        )}
        {error && <ErrorText>{error}</ErrorText>}
      </div>
      {q && matches?.length === 0 && (
        <NothingHere icon={<SearchX />} title="No tickets matched your search.">
          Try fewer or other words.
        </NothingHere>
      )}
    </Page>
  );
}
