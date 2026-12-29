import * as React from "react";
import { Outlet, useLocation, useOutletContext, useParams } from "react-router";
import { ErrorMessage } from "@/components/message";
import { NotFound } from "@/components/not-found";
import { Notice } from "@/components/notice";
import {
  getProjectStore,
  type ProjectData,
  type ProjectStore,
} from "@/store/project";
import { useStore } from "@/store/server-store";

type ProjectContext = ProjectData & { store: ProjectStore };

/** Loads the project in the URL for the pages below it. */
export function ProjectLayout() {
  const { key = "" } = useParams();
  const { pathname } = useLocation();
  const store = getProjectStore(key);
  const state = useStore(store);

  // Every page change picks up what other clients did in the meantime.
  React.useEffect(() => void store.refresh(), [store, pathname]);

  if (state.status === "loading") return null;
  if (state.status === "failed") {
    return state.code === "not_found" ? (
      <NotFound />
    ) : (
      <ErrorMessage message={state.message} onRetry={() => store.refresh()} />
    );
  }
  return (
    <>
      <Outlet
        key={state.data.project.id}
        context={{ store, ...state.data } satisfies ProjectContext}
      />
      <Notice
        message={state.notice}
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
