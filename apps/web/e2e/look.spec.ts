import { tmpdir } from "node:os";
import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { card, expect, test, type TestProject } from "./support/fixtures";

const tokens = { input: 16389, cached: 97834, output: 802, counted: true };

const isDark = (page: Page) =>
  page.evaluate(() => document.documentElement.classList.contains("dark"));

test("follows the system, or this browser's own choice", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "dark" });
  await page.goto("/settings");
  expect(await isDark(page)).toBe(true);
  await page.emulateMedia({ colorScheme: "light" });
  await expect.poll(() => isDark(page)).toBe(false);

  const theme = page.getByRole("radiogroup", { name: "Theme" });
  await expect(theme.getByRole("radio", { name: "System" })).toBeChecked();
  await theme.getByRole("radio", { name: "Dark" }).click();
  await expect.poll(() => isDark(page)).toBe(true);

  // Dark from the first paint, and in every tab.
  await page.reload({ waitUntil: "commit" });
  await page.waitForSelector("body", { state: "attached" });
  expect(await isDark(page)).toBe(true);
  const other = await page.context().newPage();
  await other.goto("/settings");
  await other.getByRole("radio", { name: "Light" }).click();
  await expect.poll(() => isDark(page)).toBe(false);
  await expect(theme.getByRole("radio", { name: "Light" })).toBeChecked();
});

test("folds the sidebar away, and remembers it", async ({ page, project }) => {
  await page.goto(`/projects/${project.key}`);
  const backlog = page.getByRole("link", { name: "Backlog" });
  await expect(backlog).toBeVisible();
  await page.getByRole("button", { name: "Hide the sidebar" }).click();
  await expect(backlog).toHaveCount(0);
  await page.reload();
  await page.getByRole("button", { name: "Show the sidebar" }).click();
  await expect(backlog).toBeVisible();
});

test("fits a phone", async ({ page, project }) => {
  await page.setViewportSize({ width: 375, height: 740 });
  await project.ticket({ title: "One", status: "todo", labels: ["web"] });
  await page.goto(`/projects/${project.key}`);
  await expect(card(page, "One")).toBeVisible();
  await expect(page.getByRole("button", { name: "New ticket" })).toBeInViewport({
    ratio: 1,
  });

  const menu = page.getByRole("dialog", { name: "Menu" });
  const show = page.getByRole("button", { name: "Show the sidebar" });
  await show.click();
  await menu.getByRole("link", { name: "Labels" }).click();
  await expect(menu).toBeHidden();
  await expect(page).toHaveURL(/\/labels$/);
  await show.click();
  await menu.getByRole("button", { name: "New project" }).click();
  await expect(menu).toBeHidden();
  await expect(page.getByRole("dialog", { name: "New project" })).toBeVisible();

  for (const path of ["", "/backlog", "/labels"]) {
    await page.goto(`/projects/${project.key}${path}`);
    const wide = await page.evaluate(
      () => document.documentElement.scrollWidth > innerWidth
    );
    expect(wide, `${path || "board"} is wider than the window`).toBe(false);
  }
});

/** Opens a ticket as if an agent had been started on it. */
async function withAgent(page: Page, run: object) {
  const agents = /\/api\/v1\/agent-runs/;
  await page.route(agents, async (route) => {
    const { id } = (await (await page.request.get("/api/v1/tickets?q=urgent+one")).json())
      .find((t: { id: string }) => page.url().endsWith(`/${t.id.replace(/-\d+$/, "")}`));
    await route.fulfill({
      json: [{ ticket: id, agent: "claude", model: "opus", effort: "high", created_at: "2026-05-01T10:00:00.000Z", ended_at: "", tokens, ticket_tokens: tokens, ...run }],
    });
  });
  await page.reload();
  await card(page, "Urgent one").click();
  await expect(page.getByRole("dialog").getByRole("status")).toContainText("Claude");
  await page.unroute(agents);
}

const screens: [name: string, open: (p: Page, project: TestProject) => unknown][] =
  [
    ["the board", () => {}],
    ["a card's menu", (p) => p.getByRole("button", { name: /^Move / }).first().click()],
    ["the filter", (p) => p.getByRole("button", { name: "Filter" }).click()],
    ["groups", (p) => p.getByRole("button", { name: "Group by label" }).click()],
    ["a ticket", (p) => card(p, "Urgent one").click()],
    ["a ticket with an agent", (p) => withAgent(p, { status: "started", state: "working", session: "ab12cd34", command: "claude attach ab12cd34", error: "" })],
    ["a ticket with an agent that waits", (p) => withAgent(p, { status: "started", state: "waiting", session: "ab12cd34", command: "claude attach ab12cd34", error: "" })],
    ["a ticket without the agent it should have", (p) => withAgent(p, { status: "failed", state: "failed", error: "No folder" })],
    ["a ticket with questions", async (p) => {
      await p.getByRole("link", { name: "Backlog" }).click();
      await p.getByRole("button", { name: "Urgent later" }).click();
      await p.getByRole("button", { name: "Ask for changes" }).click();
      await p.getByText(/^Answered questions/).click();
    }],
    ["questions", (p) => p.getByRole("link", { name: /^Questions/ }).click()],
    ["columns", async (p) => {
      await p.getByRole("button", { name: "Manage columns" }).click();
      await p.getByRole("button", { name: "Delete Todo" }).click();
    }],
    ["sources", async (p) => {
      await p.getByRole("button", { name: "Manage sources" }).click();
      await p.getByRole("button", { name: /^Edit / }).click();
    }],
    ["a new project", (p) => p.getByRole("button", { name: "New project" }).click()],
    ["the backlog", (p) => p.getByRole("link", { name: "Backlog" }).click()],
    ["labels", (p) => p.getByRole("link", { name: "Labels" }).click()],
    ["settings", (p) => p.getByRole("link", { name: "Settings" }).click()],
    ["search", (p, { key }) => p.goto(`/search?q=urgent&project=${key}`)],
    ["not found", (p) => p.goto("/no/such/page")],
  ];

for (const colorScheme of ["light", "dark"] as const) {
  test(`is accessible in ${colorScheme}`, async ({ page, project }) => {
    test.slow();
    // Without animations, whose colours are only on the way.
    await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
    await project.ticket({
      title: "Urgent one",
      description: "Some detail",
      status: "todo",
      priority: "urgent",
      effort: "high",
      assignee: "Ada",
      labels: ["web"],
    });
    const { id } = await project.ticket({ title: "Urgent later", priority: "low" });
    await project.callTool("ask_questions", { id, questions: [{ question: "Earlier?" }] });
    const { questions } = await project.send("get", `/questions?ticket=${id}`);
    await project.send("post", `/tickets/${id}/answers`, {
      answers: [{ question: questions[0].id, answer: "Yes" }],
    });
    await project.callTool("ask_questions", {
      id,
      questions: [{ question: "Which?", choices: ["A", "B"], suggestion: "A" }],
    });
    await project.callTool("propose_spec", { id, text: "Do it" });
    await project.send("post", `/projects/${project.key}/sources`, {
      path: tmpdir(),
      git_url: "git@github.com:ada/shop.git",
    });
    for (const [name, open] of screens) {
      await page.goto(`/projects/${project.key}`);
      await expect(card(page, "Urgent one")).toBeVisible();
      await open(page, project);
      await page.waitForTimeout(400);
      const axe = new AxeBuilder({ page }).withTags([
        "wcag2a",
        "wcag2aa",
        "wcag21a",
        "wcag21aa",
        "best-practice",
      ]);
      // An open menu is at the end of the page, outside its landmarks.
      if (await page.getByRole("menu").count()) axe.disableRules("region");
      const { violations } = await axe.analyze();
      const found = violations.flatMap((v) =>
        v.nodes.map((n) => `${v.id}: ${n.html.slice(0, 200)} ${n.failureSummary}`)
      );
      expect.soft(found, name).toEqual([]);
    }
  });
}
