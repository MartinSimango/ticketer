import type { components } from "../src/api/schema.gen";
import { card, expect, test } from "./support/fixtures";

type AgentRun = components["schemas"]["AgentRun"];

// Nothing here starts a real agent, so the answer about them is made up.
const tokens = { input: 16389, cached: 97834, output: 802, counted: true };

test("shows which agent was started on a ticket, or why none was", async ({ page, project }) => {
  const { id } = await project.ticket({ title: "A", status: "in_progress" });
  await project.ticket({ title: "B", status: "todo" });
  let run: AgentRun = {
    id: "1", ticket: id, started_by: "plugin:start-agent", agent: "claude", purpose: "work", status: "starting", state: "starting", model: "opus", effort: "high",
    folder: "/code", session: "", command: "", error: "", created_at: "2026-05-01T10:00:00.000Z", ended_at: "", tokens, ticket_tokens: tokens,
  };
  await page.route(/\/api\/v1\/agent-runs/, (route) => route.fulfill({ json: [run] }));
  await page.goto(`/projects/${project.key}`);
  await card(page, "A").click();
  const dialog = page.getByRole("dialog", { name: `Edit ${id}` });
  await expect(dialog.getByRole("status")).toHaveText("Claude is being started…");

  // It follows what happens while the dialog is open.
  await dialog.getByLabel("Title").fill("A, still typing");
  run = { ...run, status: "started", state: "working", session: "ab12cd34", command: "claude attach ab12cd34" };
  await project.ticket({ title: "C" });
  await expect(dialog.getByRole("status")).toContainText("Claude was started with opus, high effort");
  await expect(dialog.getByRole("status")).toContainText("claude attach ab12cd34");
  run = { ...run, status: "failed", state: "failed", session: "", command: "", error: "Claude is still at work on this ticket. To see it: `claude attach ab12cd34`" };
  await project.ticket({ title: "D" });
  await expect(dialog.getByRole("status")).toContainText("Claude wasn’t started");
  await expect(dialog.getByRole("status")).toContainText("To see it: claude attach ab12cd34");
  await expect(dialog.getByRole("status").locator("code")).toHaveText("claude attach ab12cd34");
  await expect(dialog.getByLabel("Title")).toHaveValue("A, still typing");

  // Another agent is named, with its own command.
  run = { ...run, agent: "codex", status: "started", state: "finished", ended_at: "2026-05-01T10:05:00.000Z", session: "th1", command: "cd /code && codex resume th1", error: "" };
  await project.ticket({ title: "E" });
  await expect(dialog.getByRole("status")).toContainText("Codex was started");
  await expect(dialog.getByRole("status").locator("code")).toHaveText("cd /code && codex resume th1");
  await expect(dialog.getByRole("status")).not.toContainText("Claude");

  await page.keyboard.press("Escape");
  await card(page, "B").click();
  const other = page.getByRole("dialog", { name: /^Edit / });
  await expect(other).toBeVisible();
  await expect(other.getByRole("status")).toHaveCount(0);
});

test("shows agents at work on the board, and stops one", async ({ page, project }) => {
  const { id } = await project.ticket({ title: "A", status: "in_progress" });
  const other = await project.ticket({ title: "B", status: "in_progress" });
  const later = await project.ticket({ title: "C", status: "backlog" });
  const base = {
    started_by: "plugin:refine", purpose: "refine", status: "started", model: "", effort: "", folder: "/code", session: "th1",
    command: "cd /code && codex resume th1", error: "", created_at: "2026-05-01T10:00:00.000Z", ended_at: "", tokens, ticket_tokens: tokens,
  } as const;
  // A start that failed is newer than the agent at work, and doesn't hide it.
  let runs: AgentRun[] = [
    { ...base, id: "9", ticket: id, agent: "gemini", status: "failed", state: "failed", error: "Codex is still at work" },
    { ...base, id: "7", ticket: id, agent: "codex", state: "working", ticket_tokens: { ...tokens, input: 30000, counted: false } },
    { ...base, id: "5", ticket: other.id, agent: "codex", state: "waiting", ended_at: "2026-05-01T10:05:00.000Z" },
    { ...base, id: "4", ticket: later.id, agent: "opencode", state: "working" },
  ];
  let refuse = true;
  await page.route(/\/api\/v1\/agent-runs/, (route) => {
    if (route.request().method() !== "POST") return route.fulfill({ json: runs });
    expect(route.request().url()).toContain("/agent-runs/7/stop");
    if (refuse) return route.fulfill({ status: 409, json: { code: "conflict", message: "Its process doesn't end" } });
    runs = runs.map((r) => (r.id === "7" ? { ...r, state: "stopped" as const, ended_at: "2026-05-01T10:06:00.000Z" } : r));
    return route.fulfill({ json: runs[1] });
  });
  await page.goto(`/projects/${project.key}/backlog`);
  await expect(page.getByRole("img", { name: "opencode refines this" })).toBeVisible();
  await page.goto(`/projects/${project.key}`);
  await expect(card(page, "A").getByRole("img", { name: "Codex refines this" })).toBeVisible();
  await expect(card(page, "B").getByRole("img", { name: "Codex needs you" })).toBeVisible();

  await card(page, "B").click();
  const waiting = page.getByRole("dialog", { name: `Edit ${other.id}` });
  await expect(waiting.getByRole("status")).toContainText("It waits for your answer.");
  await expect(waiting.getByRole("button", { name: /^Stop/ })).toHaveCount(0);
  await page.keyboard.press("Escape");

  await card(page, "A").click();
  const dialog = page.getByRole("dialog", { name: `Edit ${id}` });
  await expect(dialog.getByRole("status")).toContainText("It used 17,191 tokens (16,389 new input, 802 output), and 97,834 from the cache.");
  await expect(dialog.getByRole("status")).toContainText("All agents on this ticket used at least 30,802 tokens");
  await expect(dialog.getByRole("status")).toContainText("To open its session, once it has ended: cd /code && codex resume th1");
  await dialog.getByRole("button", { name: "Stop Codex" }).click();
  await expect(dialog.getByRole("alert")).toContainText("It wasn’t stopped. Its process doesn't end");
  refuse = false;
  await dialog.getByRole("button", { name: "Stop Codex" }).click();
  await expect(dialog.getByRole("status")).toContainText("It was stopped.");
  await expect(dialog.getByRole("button", { name: /^Stop/ })).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(card(page, "A").getByRole("img", { name: /Codex/ })).toHaveCount(0);
});

test("marks a ticket as refined once its spec is approved", async ({ page, project }) => {
  const { id } = await project.ticket({ title: "A", status: "todo" });
  await page.goto(`/projects/${project.key}`);
  await expect(card(page, "A")).toBeVisible();
  await expect(page.getByRole("img", { name: "Refined" })).toHaveCount(0);
  await project.callTool("propose_spec", { id, text: "Do it" });
  const { specs } = await (await page.request.get(`/api/v1/questions?ticket=${id}`)).json();
  const approved = await page.request.post(`/api/v1/tickets/${id}/spec/approve`, { data: { spec: specs[0].id } });
  expect(approved.ok(), await approved.text()).toBe(true);
  await expect(card(page, "A").getByRole("img", { name: "Refined" })).toBeVisible();
});

test("counts tokens while an agent is at work", async ({ page, project }) => {
  const { id } = await project.ticket({ title: "A", status: "in_progress" });
  let run: AgentRun = {
    id: "7", ticket: id, agent: "codex", started_by: "plugin:refine", purpose: "work", status: "started", state: "working", model: "", effort: "",
    folder: "/code", session: "th1", command: "codex resume th1", error: "", created_at: "2026-05-01T10:00:00.000Z", ended_at: "",
    tokens: { input: 0, cached: 0, output: 0, counted: false }, ticket_tokens: { input: 0, cached: 0, output: 0, counted: true },
  };
  await page.route(/\/api\/v1\/agent-runs/, (route) => route.fulfill({ json: [run] }));
  await page.clock.install();
  await page.goto(`/projects/${project.key}`);
  await card(page, "A").click();
  const status = page.getByRole("dialog").getByRole("status");
  await expect(status).toContainText("It is at work.");
  await expect(status).not.toContainText("tokens");
  run = { ...run, tokens, ticket_tokens: tokens };
  await page.clock.fastForward(11_000);
  await expect(status).toContainText("It used 17,191 tokens");
  await expect(status).not.toContainText("All agents");
  run = { ...run, state: "finished", ended_at: "2026-05-01T10:06:00.000Z", tokens: { input: 0, cached: 0, output: 0, counted: false } };
  await page.clock.fastForward(11_000);
  await expect(status).toContainText("Its tokens weren’t counted.");
});
