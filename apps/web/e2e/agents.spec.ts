import type { components } from "../src/api/schema.gen";
import { card, expect, test } from "./support/fixtures";

type AgentRun = components["schemas"]["AgentRun"];

// Nothing here starts a real agent, so the answer about them is made up.
test("shows which agent was started on a ticket, or why none was", async ({ page, project }) => {
  const { id } = await project.ticket({ title: "A", status: "in_progress" });
  await project.ticket({ title: "B", status: "todo" });
  let run: AgentRun = {
    id: "1", ticket: id, started_by: "plugin:start-agent", purpose: "work", status: "starting", model: "opus", effort: "high",
    folder: "/code", session: "", error: "", created_at: "2026-05-01T10:00:00.000Z",
  };
  await page.route(/\/api\/v1\/agent-runs/, (route) => route.fulfill({ json: [run] }));
  await page.goto(`/projects/${project.key}`);
  await card(page, "A").click();
  const dialog = page.getByRole("dialog", { name: `Edit ${id}` });
  await expect(dialog.getByRole("status")).toHaveText("Claude is being started…");

  // It follows what happens while the dialog is open.
  await dialog.getByLabel("Title").fill("A, still typing");
  run = { ...run, status: "started", session: "ab12cd34" };
  await project.ticket({ title: "C" });
  await expect(dialog.getByRole("status")).toContainText("Claude was started with opus, high effort");
  await expect(dialog.getByRole("status")).toContainText("claude attach ab12cd34");
  run = { ...run, status: "failed", session: "", error: "Claude is still at work on this ticket. To see it: `claude attach ab12cd34`" };
  await project.ticket({ title: "D" });
  await expect(dialog.getByRole("status")).toContainText("Claude wasn’t started");
  await expect(dialog.getByRole("status")).toContainText("To see it: claude attach ab12cd34");
  await expect(dialog.getByRole("status").locator("code")).toHaveText("claude attach ab12cd34");
  await expect(dialog.getByLabel("Title")).toHaveValue("A, still typing");

  await page.keyboard.press("Escape");
  await card(page, "B").click();
  const other = page.getByRole("dialog", { name: /^Edit / });
  await expect(other).toBeVisible();
  await expect(other.getByRole("status")).toHaveCount(0);
});
