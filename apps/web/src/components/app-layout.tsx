import * as React from "react";
import { Outlet } from "react-router";
import { ErrorMessage } from "@/components/message";
import { Sidebar } from "@/components/sidebar";
import { followEvents } from "@/store/live";
import { projectsStore } from "@/store/projects";
import { useStore } from "@/store/server-store";

export function AppLayout() {
  const projects = useStore(projectsStore);
  React.useEffect(() => void projectsStore.refresh(), []);
  React.useEffect(followEvents, []);

  return (
    <div className="flex">
      <Sidebar projects={projects.status === "ready" ? projects.data : []} />
      {/* min-w-0: a wide board scrolls inside its page, not with the sidebar. */}
      <div className="min-w-0 flex-1">
        {projects.status === "failed" ? (
          <ErrorMessage
            message={projects.message}
            onRetry={() => projectsStore.refresh()}
          />
        ) : (
          <Outlet />
        )}
      </div>
    </div>
  );
}
