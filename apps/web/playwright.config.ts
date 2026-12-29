import { defineConfig, devices } from "@playwright/test";
import { startLocally } from "./e2e/support/servers";

// E2E_BASE_URL runs the same tests against a server that is already up, such as
// the ticketer binary with the UI embedded. It must be a throwaway one: the
// tests create projects and change settings. Without it, a fresh daemon and the
// built UI are started on free ports.
const target = process.env.E2E_BASE_URL;
const local = target ? undefined : await startLocally();

export default defineConfig({
  testDir: "./e2e",
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  reporter: [["list"]],
  outputDir: "e2e/.state/results",
  use: {
    ...devices["Desktop Chrome"],
    viewport: { width: 1600, height: 900 }, // fits a new project's board
    baseURL: target ?? local?.baseURL,
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
  },
  globalTeardown: local && "./e2e/support/teardown.ts",
  webServer: local?.webServer,
});
