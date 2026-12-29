import { mkdtempSync } from "node:fs";
import { createServer, type AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import path from "node:path";
import type { PlaywrightTestConfig } from "@playwright/test";

export async function freePort(): Promise<string> {
  const server = createServer();
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const { port } = server.address() as AddressInfo;
  await new Promise((resolve) => server.close(resolve));
  return String(port);
}

/**
 * A daemon with an empty data directory, and `vite preview` in front of it.
 * Playwright loads its config again in each worker, so what is picked here is
 * kept in the environment, which workers inherit.
 */
export async function startLocally() {
  const env = process.env;
  const dir = (env.E2E_DIR ??= mkdtempSync(path.join(tmpdir(), "ticketer-e2e-")));
  const apiURL = `http://127.0.0.1:${(env.E2E_API_PORT ??= await freePort())}`;
  const webPort = (env.E2E_WEB_PORT ??= await freePort());
  const baseURL = `http://127.0.0.1:${webPort}`;
  const gracefulShutdown = { signal: "SIGTERM", timeout: 5_000 } as const;
  const webServer: PlaywrightTestConfig["webServer"] = [
    {
      command: `go build -o "${dir}/ticketer" ./cmd/ticketer && exec "${dir}/ticketer" serve`,
      cwd: path.resolve(import.meta.dirname, "../../../.."),
      url: `${apiURL}/health`,
      env: {
        TICKETER_DATA_DIR: path.join(dir, "data"),
        TICKETER_CONFIG_DIR: path.join(dir, "config"),
        TICKETER_PORT: env.E2E_API_PORT,
        // Whatever the developer has set for their own daemon.
        TICKETER_DATABASE: "",
        TICKETER_ALLOWED_ORIGINS: "",
        TICKETER_LOG_LEVEL: "warn",
      },
      timeout: 180_000, // the first Go build is slow
      gracefulShutdown,
    },
    {
      // The build is in the same directory, so it can't disturb dist.
      command:
        `pnpm exec vite build --outDir "${dir}/dist" --emptyOutDir --logLevel warn && ` +
        `exec pnpm exec vite preview --outDir "${dir}/dist" --port ${webPort}`,
      cwd: path.resolve(import.meta.dirname, "../.."),
      url: baseURL,
      env: { TICKETER_API_URL: apiURL },
      gracefulShutdown,
    },
  ];
  return { baseURL, webServer };
}
