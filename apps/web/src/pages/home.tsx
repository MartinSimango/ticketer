import { Navigate } from "react-router";
import { projectsStore } from "@/store/projects";
import { useStore } from "@/store/server-store";

export function HomePage() {
  const projects = useStore(projectsStore);
  if (projects.status !== "ready") return null;
  const first = projects.data[0];
  return <Navigate to={first ? `/projects/${first.key}` : "/projects"} replace />;
}
