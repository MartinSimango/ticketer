import * as React from "react";
import { Link, Outlet, useLocation, useOutletContext, useParams } from "react-router";
import { ErrorMessage } from "@/components/message";
import { NotFound } from "@/components/not-found";
import { Notice } from "@/components/notice";
import {
  getProjectStore,
  type ProjectData,
  type ProjectStore,
} from "@/store/project";
import { useStore } from "@/store/server-store";

type ProjectContext = ProjectData & {
  store: ProjectStore;
  /** Someone else deleted the project; the data is what it was last. */
  deleted: boolean;
};

/** Loads the project in the URL for the pages below it. */
export function ProjectLayout() {
  const { key = "" } = useParams();
  const { pathname } = useLocation();
  const store = getProjectStore(key);
  const state = useStore(store);

  // Every page change picks up what other clients did in the meantime.
  React.useEffect(() => void store.refresh(), [store, pathname]);

  if (state.status === "loading") return null;
  // Deleted while open: the page stays, so that an open dialog keeps its text.
  const deleted =
    state.status === "failed" && state.code === "not_found" ? state.last : null;
  if (state.status === "failed" && !deleted) {
    return state.code === "not_found" ? (
      <NotFound />
    ) : (
      <ErrorMessage message={state.message} onRetry={() => store.refresh()} />
    );
  }
  const data = state.status === "ready" ? state.data : deleted!;
  return (
    <>
      <div inert={deleted !== null} className="inert:opacity-50">
        <Outlet
          key={data.project.id}
          context={
            { store, ...data, deleted: deleted !== null } satisfies ProjectContext
          }
        />
      </div>
      {deleted && (
        <p
          role="status"
          className="fixed bottom-6 right-6 z-40 max-w-sm rounded-xl border border-border bg-surface px-4 py-3 text-sm text-foreground shadow-xl"
        >
          {data.project.name} was deleted.{" "}
          <Link to="/projects" className="font-medium text-brand-700">
            Pick another project
          </Link>
        </p>
      )}
      <Notice
        message={state.status === "ready" ? state.notice : null}
        onDismiss={() => store.dismissNotice()}
      />
    </>
  );
}

/** The current project, for pages under ProjectLayout. */
// oxlint-disable-next-line react/only-export-components
export function useProject() {
  return useOutletContext<ProjectContext>();
}
