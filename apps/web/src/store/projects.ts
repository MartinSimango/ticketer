import { request } from "@/api/client";
import type { components } from "@/api/schema.gen";
import type { Project } from "@/lib/types";
import { forgetProjectStore } from "./project";
import { ServerStore } from "./server-store";

/** The list of projects. */
class ProjectsStore extends ServerStore<Project[]> {
  protected load() {
    return request("get", "/api/v1/projects");
  }

  create(project: components["schemas"]["ProjectCreate"]) {
    return this.write(
      () => request("post", "/api/v1/projects", { body: project }),
      (projects, created) => [...projects, created]
    );
  }

  async remove(project: Project) {
    await this.write(
      () =>
        request("delete", "/api/v1/projects/{project}", {
          path: { project: project.id },
        }),
      (projects) => projects.filter((p) => p.id !== project.id)
    );
    forgetProjectStore(project.key);
  }
}

export const projectsStore = new ProjectsStore();
