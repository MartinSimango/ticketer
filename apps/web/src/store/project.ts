import { request, errorMessage } from "@/api/client";
import type { components } from "@/api/schema.gen";
import { isAtWork } from "@/lib/agents";
import { inColumn, placeTicket } from "@/lib/tickets";
import type { AgentRun, Column, Project, Source, Ticket } from "@/lib/types";
import { ServerStore } from "./server-store";

type Schemas = components["schemas"];

export interface ProjectData {
  project: Project;
  /** In board order. */
  columns: Column[];
  /** By name. */
  sources: Source[];
  tickets: Ticket[];
  /** What the API tells about agents, newest first. agentOf picks that of a ticket. */
  agentRuns: AgentRun[];
}

/** A project with its columns, sources and tickets, shared by all of its pages. */
export class ProjectStore extends ServerStore<ProjectData> {
  private readonly ref: string;

  constructor(ref: string) {
    super();
    this.ref = ref;
  }

  /** The project's key once it is loaded; ref can also be its id. */
  get key() {
    const state = this.getSnapshot();
    return state.status === "ready" ? state.data.project.key : undefined;
  }

  protected async load(): Promise<ProjectData> {
    const path = { project: this.ref };
    const [project, columns, sources, tickets, agentRuns] = await Promise.all([
      request("get", "/api/v1/projects/{project}", { path }),
      request("get", "/api/v1/projects/{project}/columns", { path }),
      request("get", "/api/v1/projects/{project}/sources", { path }),
      request("get", "/api/v1/tickets", { query: path }),
      request("get", "/api/v1/agent-runs", { query: path }),
    ]);
    return { project, columns, sources, tickets, agentRuns };
  }

  createTicket(ticket: Omit<Schemas["TicketCreate"], "project">) {
    return this.write(
      () =>
        request("post", "/api/v1/tickets", {
          body: { ...ticket, project: this.ref },
        }),
      (data, created) => ({ ...data, tickets: [...data.tickets, created] })
    );
  }

  updateTicket(id: string, changes: Schemas["TicketUpdate"]) {
    return this.write(
      () =>
        request("patch", "/api/v1/tickets/{id}", {
          path: { id },
          body: changes,
        }),
      (data, updated) =>
        withTicket(
          updated.status === data.tickets.find((t) => t.id === id)?.status
            ? data
            : { ...data, tickets: placeTicket(data.tickets, id, updated.status) },
          updated
        )
    );
  }

  deleteTicket(id: string) {
    return this.write(
      () => request("delete", "/api/v1/tickets/{id}", { path: { id } }),
      (data) => ({ ...data, tickets: data.tickets.filter((t) => t.id !== id) })
    );
  }

  /**
   * Moves a ticket to a place in a column, or to its end. The move shows at
   * once; if it fails it is undone and the notice says why.
   */
  async moveTicket(id: string, status: string, position?: number) {
    const move = (data: ProjectData): ProjectData => ({
      ...data,
      tickets: placeTicket(data.tickets, id, status, position),
    });
    try {
      await this.write(
        () =>
          request("post", "/api/v1/tickets/{id}/move", {
            path: { id },
            body: { status, position },
          }),
        (data, moved) => withTicket(move(data), moved),
        move
      );
    } catch (err) {
      this.reportSaveError(`Couldn't move ${id}. ${errorMessage(err)}`);
    }
  }

  /** Stops an agent. What it changed stays. */
  stopAgent(id: string) {
    return this.write(
      () => request("post", "/api/v1/agent-runs/{id}/stop", { path: { id } }),
      (data, stopped) => ({
        ...data,
        agentRuns: data.agentRuns.map((r) => (r.id === id ? stopped : r)),
      })
    );
  }

  createColumn(name: string) {
    return this.write(
      () =>
        request("post", "/api/v1/projects/{project}/columns", {
          path: { project: this.ref },
          body: { name },
        }),
      (data, created) => ({ ...data, columns: [...data.columns, created] })
    );
  }

  updateColumn(slug: string, changes: Schemas["ColumnUpdate"]) {
    return this.write(
      () =>
        request("patch", "/api/v1/projects/{project}/columns/{slug}", {
          path: { project: this.ref, slug },
          body: changes,
        }),
      (data, updated) => ({
        ...data,
        columns: data.columns.map((c) => (c.slug === slug ? updated : c)),
      })
    );
  }

  reorderColumns(slugs: string[]) {
    return this.write(
      () =>
        request("put", "/api/v1/projects/{project}/columns/order", {
          path: { project: this.ref },
          body: { slugs },
        }),
      (data, columns) => ({ ...data, columns }),
      (data) => ({
        ...data,
        columns: data.columns.toSorted(
          (a, b) => slugs.indexOf(a.slug) - slugs.indexOf(b.slug)
        ),
      })
    );
  }

  /** Deletes a column. moveTo takes its tickets, and is needed if it has any. */
  deleteColumn(slug: string, moveTo?: string) {
    return this.write(
      () =>
        request("delete", "/api/v1/projects/{project}/columns/{slug}", {
          path: { project: this.ref, slug },
          query: { move_to: moveTo },
        }),
      (data) => ({
        ...data,
        columns: data.columns.filter((c) => c.slug !== slug),
        tickets: moveTo
          ? inColumn(data.tickets, slug).reduce(
              (tickets, t) => placeTicket(tickets, t.id, moveTo),
              data.tickets
            )
          : data.tickets,
      })
    );
  }

  createSource(source: Schemas["SourceCreate"]) {
    return this.write(
      () =>
        request("post", "/api/v1/projects/{project}/sources", {
          path: { project: this.ref },
          body: source,
        }),
      (data, created) => ({
        ...data,
        sources: byName([...data.sources, created]),
      })
    );
  }

  updateSource(slug: string, changes: Schemas["SourceUpdate"]) {
    return this.write(
      () =>
        request("patch", "/api/v1/projects/{project}/sources/{source}", {
          path: { project: this.ref, source: slug },
          body: changes,
        }),
      (data, updated) => ({
        ...data,
        sources: byName(
          data.sources.map((s) => (s.slug === slug ? updated : s))
        ),
      })
    );
  }

  /** Forgets a source. The tickets that named it then name none. */
  deleteSource(slug: string) {
    return this.write(
      () =>
        request("delete", "/api/v1/projects/{project}/sources/{source}", {
          path: { project: this.ref, source: slug },
        }),
      (data) => ({
        ...data,
        sources: data.sources.filter((s) => s.slug !== slug),
        tickets: data.tickets.map((t) =>
          t.source === slug ? { ...t, source: "" } : t
        ),
      })
    );
  }
}

const byName = (sources: Source[]) =>
  sources.toSorted((a, b) => a.name.localeCompare(b.name));

function withTicket(data: ProjectData, ticket: Ticket): ProjectData {
  return {
    ...data,
    tickets: data.tickets.map((t) => (t.id === ticket.id ? ticket : t)),
  };
}

const stores = new Map<string, ProjectStore>();

/** The store of the project with this key. It outlives the pages that use it. */
export function getProjectStore(key: string): ProjectStore {
  const ref = key.toUpperCase();
  let store = stores.get(ref);
  if (!store) {
    store = new ProjectStore(ref);
    stores.set(ref, store);
  }
  return store;
}

/** Drops a deleted project's store, so a new one with its key starts clean. */
export function forgetProjectStore(key: string) {
  stores.delete(key.toUpperCase());
}

/**
 * Refreshes the project with this key, or all of them, if a page shows it. The
 * others are read again when a page does.
 */
export function refreshShownProjects(key?: string) {
  for (const [ref, store] of stores) {
    if (store.inUse && (!key || ref === key || store.key === key)) {
      void store.refresh();
    }
  }
}

/** Refreshes the projects that a page shows and where an agent is at work. */
export function refreshWorkingProjects() {
  for (const store of stores.values()) {
    const state = store.getSnapshot();
    if (store.inUse && state.status === "ready" && state.data.agentRuns.some(isAtWork)) {
      void store.refresh();
    }
  }
}
