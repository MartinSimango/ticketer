import * as React from "react";
import { Outlet } from "react-router";
import { ErrorMessage } from "@/components/message";
import { AppSidebar } from "@/components/app-sidebar";
import { SidebarProvider } from "@/components/ui/sidebar";
import { followEvents } from "@/store/live";
import { projectsStore } from "@/store/projects";
import { questionsStore } from "@/store/questions";
import { useStore } from "@/store/server-store";

export function AppLayout() {
  const projects = useStore(projectsStore);
  React.useEffect(() => void projectsStore.refresh(), []);
  React.useEffect(() => void questionsStore.refresh(), []);
  React.useEffect(followEvents, []);

  return (
    <SidebarProvider>
      <AppSidebar projects={projects.status === "ready" ? projects.data : []} />
      {/* min-w-0: a wide board scrolls inside its page, not with the sidebar. */}
      <div className="h-full min-w-0 flex-1">
        {projects.status === "failed" ? (
          <ErrorMessage
            message={projects.message}
            onRetry={() => projectsStore.refresh()}
          />
        ) : (
          <Outlet />
        )}
      </div>
    </SidebarProvider>
  );
}
