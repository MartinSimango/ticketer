import * as React from "react";
import { CSPProvider } from "@base-ui/react/csp-provider";
import { createBrowserRouter, RouterProvider, useRouteError } from "react-router";
import { AppLayout } from "@/components/app-layout";
import { Backlog } from "@/components/backlog";
import { Board } from "@/components/board";
import { LabelsView } from "@/components/labels-view";
import { ErrorMessage } from "@/components/message";
import { NotFound } from "@/components/not-found";
import { ProjectLayout } from "@/components/project-layout";
import { TooltipProvider } from "@/components/ui/tooltip";
import { HomePage } from "@/pages/home";
import { ProjectsPage } from "@/pages/projects";
import { QuestionsPage } from "@/pages/questions";
import { SearchPage } from "@/pages/search";
import { SettingsPage } from "@/pages/settings";

function RouteError() {
  const error = useRouteError();
  React.useEffect(() => console.error(error), [error]);
  return (
    <ErrorMessage
      message="An unexpected error occurred. You can try again."
      onRetry={() => window.location.reload()}
    />
  );
}

const router = createBrowserRouter([
  {
    element: <AppLayout />,
    errorElement: <RouteError />,
    children: [
      { path: "/", element: <HomePage /> },
      { path: "/projects", element: <ProjectsPage /> },
      {
        path: "/projects/:key",
        element: <ProjectLayout />,
        children: [
          { index: true, element: <Board /> },
          { path: "backlog", element: <Backlog /> },
          { path: "labels", element: <LabelsView /> },
        ],
      },
      { path: "/search", element: <SearchPage /> },
      { path: "/questions", element: <QuestionsPage /> },
      { path: "/settings", element: <SettingsPage /> },
    ],
  },
  { path: "*", element: <NotFound /> },
]);

export function App() {
  return (
    // The Content-Security-Policy allows no <style> elements; index.css has the
    // one that Base UI would add.
    <CSPProvider disableStyleElements>
      <TooltipProvider>
        <RouterProvider router={router} />
      </TooltipProvider>
    </CSPProvider>
  );
}
