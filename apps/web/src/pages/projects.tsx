import { Message } from "@/components/message";
import { EmptyDescription } from "@/components/ui/empty";
import { projectsStore } from "@/store/projects";
import { useStore } from "@/store/server-store";

export function ProjectsPage() {
  const projects = useStore(projectsStore);
  if (projects.status !== "ready") return null;
  const any = projects.data.length > 0;
  return (
    <Message title={any ? "Pick a project" : "No projects yet"}>
      <EmptyDescription>
        {any
          ? "Choose a project from the sidebar to see its board."
          : "Create your first project with the + button in the sidebar."}
      </EmptyDescription>
    </Message>
  );
}
