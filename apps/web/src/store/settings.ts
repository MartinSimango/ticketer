import { request } from "@/api/client";
import type { components } from "@/api/schema.gen";
import { ServerStore } from "./server-store";

export type Settings = components["schemas"]["Settings"];

/** The daemon's settings, as its next start will use them. */
export class SettingsStore extends ServerStore<Settings> {
  protected load() {
    return request("get", "/api/v1/settings");
  }

  save(changes: components["schemas"]["SettingsUpdate"]) {
    return this.write(
      () => request("patch", "/api/v1/settings", { body: changes }),
      (_, saved) => saved
    );
  }
}
