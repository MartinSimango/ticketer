import { spawn, type ChildProcess } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { freePort } from "./servers";

/** A daemon that a test can stop and start, and `vite preview` before it. */
export class OwnDaemon {
  baseURL = "";
  private apiPort = "";
  private dir = "";
  private daemon?: ChildProcess;
  private web?: ChildProcess;

  async open() {
    this.dir = mkdtempSync(path.join(tmpdir(), "ticketer-e2e-own-"));
    this.apiPort = await freePort();
    const webPort = await freePort();
    this.baseURL = `http://127.0.0.1:${webPort}`;
    await this.start();
    const web = path.resolve(import.meta.dirname, "../..");
    this.web = spawn(
      path.join(web, "node_modules/.bin/vite"),
      [
        "preview",
        "--outDir",
        `${process.env.E2E_DIR}/dist`,
        "--port",
        webPort,
        "--bypass-lock", // the other tests' one runs at the same time
      ],
      {
        cwd: web,
        env: {
          ...process.env,
          TICKETER_API_URL: `http://127.0.0.1:${this.apiPort}`,
        },
        stdio: "ignore",
      }
    );
    await answers(this.baseURL);
  }

  async start() {
    this.daemon = spawn(`${process.env.E2E_DIR}/ticketer`, ["serve"], {
      env: {
        ...process.env,
        TICKETER_DATA_DIR: this.dir,
        TICKETER_PORT: this.apiPort,
        TICKETER_DATABASE: "",
        TICKETER_ALLOWED_ORIGINS: "",
      },
      stdio: "ignore",
    });
    await answers(`http://127.0.0.1:${this.apiPort}/health`);
  }

  /** Stops the daemon and returns its exit code. */
  async stop(signal: "SIGTERM" | "SIGKILL"): Promise<number | null> {
    const code = await end(this.daemon, signal);
    this.daemon = undefined;
    return code;
  }

  async close() {
    await end(this.web, "SIGKILL");
    await end(this.daemon, "SIGKILL");
    if (this.dir) rmSync(this.dir, { recursive: true, force: true });
  }
}

async function end(child: ChildProcess | undefined, signal: NodeJS.Signals) {
  if (!child || child.exitCode !== null) return child?.exitCode ?? null;
  const exited = new Promise<number | null>((resolve) =>
    child.once("exit", resolve)
  );
  child.kill(signal);
  return exited;
}

async function answers(url: string) {
  for (const deadline = Date.now() + 20_000; ; ) {
    try {
      if ((await fetch(url)).ok) return;
    } catch {
      // not yet
    }
    if (Date.now() > deadline) throw new Error(`${url} doesn't answer`);
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}
