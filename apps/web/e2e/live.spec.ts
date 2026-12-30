import type { BrowserContext, Page, Request } from "@playwright/test";
import {
  card,
  cards,
  column,
  expect,
  filterBy,
  randomKey,
  test,
  TestProject,
} from "./support/fixtures";
import { OwnDaemon } from "./support/own-daemon";

/** Opens a page and waits until it hears of changes. */
async function openLive(page: Page, path: string) {
  const streaming = page.waitForResponse(/\/events\/stream$/);
  await page.goto(path);
  await streaming;
}

test("shows what an agent does over MCP", async ({ page, project }) => {
  await project.ticket({ title: "One", status: "todo" });
  await openLive(page, `/projects/${project.key}`);
  await expect(cards(page, "Todo")).toHaveText(["One"]);

  const id = `${project.key}-001`;
  await project.callTool("update_ticket", { id, status: "in_progress" });
  await expect(cards(page, "In Progress")).toHaveText(["One"]);
  await expect(cards(page, "Todo")).toHaveCount(0);
  await project.callTool("create_ticket", {
    project: project.key,
    title: "Two",
    status: "todo",
    labels: ["agent"],
  });
  await expect(cards(page, "Todo")).toHaveText(["Two"]);
  await filterBy(page, "agent");
  await expect(page.getByText("1 ticket with the label agent")).toBeVisible();
  await project.callTool("create_column", {
    project: project.key,
    name: "Blocked",
  });
  await expect(column(page, "Blocked")).toBeVisible();
  await project.callTool("delete_ticket", { id });
  await expect(cards(page, "In Progress")).toHaveCount(0);
});

test("updates the backlog, the labels and the sidebar", async ({
  page,
  project,
  request,
}) => {
  await openLive(page, `/projects/${project.key}/backlog`);
  await project.ticket({ title: "Later", labels: ["web"] });
  await expect(page.getByRole("button", { name: "Later" })).toBeVisible();

  await page.getByRole("link", { name: "Labels" }).click();
  await expect(page.getByText("1 label")).toBeVisible();
  await project.ticket({ title: "Other", labels: ["ui"] });
  await expect(page.getByText("2 labels")).toBeVisible();

  const other = new TestProject(request, randomKey());
  await other.create();
  const link = (name: string) => page.getByRole("link", { name });
  await expect(link(other.name)).toBeVisible();
  await other.send("patch", `/projects/${other.key}`, {
    name: `Renamed ${other.key}`,
  });
  await expect(link(`Renamed ${other.key}`)).toBeVisible();
  await other.send("delete", `/projects/${other.key}`);
  await expect(link(other.key)).toHaveCount(0);
});

test("says that the open project was deleted, and keeps the text", async ({
  page,
  project,
}) => {
  await project.ticket({ title: "One", status: "todo" });
  await openLive(page, `/projects/${project.key}`);
  await page.getByRole("button", { name: "New ticket" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Title").fill("A long thought");
  await project.send("delete", `/projects/${project.key}`);
  await expect(page.getByText(`${project.name} was deleted.`)).toBeVisible();
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(dialog.getByRole("alert")).toContainText("Project not found");
  await expect(dialog.getByLabel("Title")).toHaveValue("A long thought");

  await dialog.getByRole("button", { name: "Cancel" }).click();
  await page.getByRole("link", { name: "Pick another project" }).click();
  await expect(page).toHaveURL("/projects");
});

test("merges changes made elsewhere into an open ticket", async ({
  page,
  project,
}) => {
  const { id } = await project.ticket({ title: "One", status: "todo" });
  await openLive(page, `/projects/${project.key}`);
  await card(page, "One").click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Description").pressSequentially("My te");

  await project.send("patch", `/tickets/${id}`, {
    assignee: "Ada",
    status: "done",
  });
  await expect(dialog.getByLabel("Assignee")).toHaveValue("Ada");
  await expect(dialog.getByLabel("Status")).toHaveText("Done");
  await expect(dialog.getByLabel("Description")).toBeFocused();
  await page.keyboard.type("xt");
  await expect(dialog.getByLabel("Description")).toHaveValue("My text");
  await expect(dialog.getByRole("status")).toHaveCount(0);

  await project.send("patch", `/tickets/${id}`, { description: "Theirs" });
  await expect(dialog.getByRole("status")).toContainText(
    "Changed elsewhere while you were editing: description."
  );
  await expect(dialog.getByLabel("Description")).toHaveValue("My text");
  // A field that wasn't touched when it changed is no conflict.
  await dialog.getByLabel("Assignee").fill("Grace");
  await expect(dialog.getByRole("status")).not.toContainText("assignee");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog).toBeHidden();
  expect(await project.send("get", `/tickets/${id}`)).toMatchObject({
    description: "My text",
    assignee: "Grace",
    status: "done",
  });
});

test("keeps the text of a ticket that was deleted elsewhere", async ({
  page,
  project,
}) => {
  const { id } = await project.ticket({
    title: "One",
    status: "todo",
    priority: "high",
  });
  await openLive(page, `/projects/${project.key}`);
  await card(page, "One").click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Description").fill("My text");
  await project.send("delete", `/tickets/${id}`);
  await expect(dialog.getByRole("status")).toContainText("deleted elsewhere");
  await expect(dialog.getByLabel("Description")).toHaveValue("My text");
  await expect(dialog.getByRole("button", { name: "Delete" })).toHaveCount(0);
  await dialog.getByRole("button", { name: "Save as new" }).click();
  await expect(dialog).toBeHidden();
  await expect(cards(page, "Todo")).toHaveText(["One"]);
  expect(
    await project.send("get", `/tickets/${project.key}-002`)
  ).toMatchObject({ title: "One", description: "My text", priority: "high" });
});

test("doesn't disturb a drag in progress", async ({ page, project }) => {
  const ids: Record<string, string> = {};
  for (const title of ["A", "B", "C"]) {
    ids[title] = (await project.ticket({ title, status: "todo" })).id;
  }
  await openLive(page, `/projects/${project.key}`);
  const from = (await card(page, "C").boundingBox())!;
  const to = (await card(page, "B").boundingBox())!;
  const x = from.x + from.width / 2;
  await page.mouse.move(x, from.y + from.height / 2);
  await page.mouse.down();
  await page.mouse.move(x, from.y, { steps: 3 });

  // Refreshed after the last change, but not shown yet.
  const refreshed = page.waitForResponse(async (res) => {
    if (!res.url().includes("/api/v1/tickets?")) return false;
    const tickets: { id: string; status: string }[] = await res.json();
    return tickets.some((t) => t.id === ids.A && t.status === "done");
  });
  await project.ticket({ title: "New", status: "done" });
  await project.send("post", `/tickets/${ids.C}/move`, { status: "done" });
  await project.send("post", `/tickets/${ids.A}/move`, { status: "done" });
  await refreshed;
  await page.waitForTimeout(300);
  await expect(cards(page, "Todo")).toHaveText(["A", "B", "C"]);
  await expect(cards(page, "Done")).toHaveCount(0);

  await page.mouse.move(x, to.y + 4, { steps: 10 });
  await page.mouse.up();
  await expect(cards(page, "Todo")).toHaveText(["C", "B"]);
  await expect(cards(page, "Done")).toHaveText(["New", "A"]);
  await expect.poll(() => project.titles("todo")).toEqual(["C", "B"]);
});

test("doesn't flicker when the user's own change comes back", async ({
  page,
  project,
}) => {
  await project.ticket({ title: "A", status: "todo" });
  // Answers come late: after the event, and with what was true before.
  await page.route(/\/api\/v1\/tickets/, async (route) => {
    const response = await route.fetch();
    await new Promise((resolve) => setTimeout(resolve, 250));
    await route.fulfill({ response }).catch(() => {}); // the test may be over
  });
  await openLive(page, `/projects/${project.key}/backlog`);
  await page.getByRole("link", { name: "Board" }).click();
  await expect(cards(page, "Todo")).toHaveText(["A"]);

  // Where the card is, each time that changes.
  await page.evaluate(() => {
    const seen: string[] = ((window as unknown as { seen: string[] }).seen = []);
    const look = () => {
      const places = Array.from(document.querySelectorAll("main section"))
        .filter((s) => s.querySelector("article"))
        .map((s) => s.getAttribute("aria-label"))
        .join("+");
      if (seen.at(-1) !== places) seen.push(places);
      requestAnimationFrame(look);
    };
    look();
  });
  await project.send("patch", `/projects/${project.key}`, { name: "Refresh" });
  const a = (await card(page, "A").boundingBox())!;
  const done = (await column(page, "Done").boundingBox())!;
  await page.mouse.move(a.x + 50, a.y + 20);
  await page.mouse.down();
  await page.mouse.move(done.x + 100, done.y + 80, { steps: 5 });
  await page.mouse.up();
  await expect.poll(() => project.titles("done")).toEqual(["A"]);
  await page.waitForTimeout(1500); // for the answers, the event and refreshes
  const seen = await page.evaluate(
    () => (window as unknown as { seen: string[] }).seen
  );
  // In both while it fades out of the first.
  expect(seen.filter((s) => s !== "Todo+Done")).toEqual(["Todo", "Done"]);
});

/** Records the event streams that a context's tabs open. */
function watchStreams(context: BrowserContext) {
  const open = new Set<Request>();
  let most = 0;
  context.on("request", (request) => {
    if (!request.url().endsWith("/events/stream")) return;
    open.add(request);
    most = Math.max(most, open.size);
  });
  context.on("requestfailed", (request) => open.delete(request));
  context.on("requestfinished", (request) => open.delete(request));
  return {
    most: () => most,
    tab: () => [...open].at(-1)?.frame().page(),
  };
}

test("8 tabs share one connection", async ({ context, page, project }) => {
  await project.ticket({ title: "One", status: "todo" });
  const streams = watchStreams(context);
  const tabs = [page];
  while (tabs.length < 8) tabs.push(await context.newPage());
  // One after the other, since each needs to load with the others open.
  for (const tab of tabs) {
    await tab.goto(`/projects/${project.key}`);
    await expect(cards(tab, "Todo")).toHaveText(["One"]);
  }
  await project.ticket({ title: "Two", status: "todo" });
  for (const tab of tabs) {
    await expect(cards(tab, "Todo")).toHaveText(["One", "Two"]);
  }
  expect(streams.most()).toBe(1);

  // Another tab takes over from the one that is closed.
  const first = streams.tab()!;
  await first.close();
  const rest = tabs.filter((tab) => tab !== first);
  await expect.poll(() => rest.includes(streams.tab()!)).toBe(true);
  await project.ticket({ title: "Three", status: "todo" });
  for (const tab of rest) {
    await expect(cards(tab, "Todo")).toHaveText(["One", "Two", "Three"]);
  }
});

/** Headless pages are always visible, so this only pretends. */
function setVisibility(page: Page, state: "visible" | "hidden") {
  return page.evaluate((state) => {
    Object.defineProperty(document, "visibilityState", {
      configurable: true,
      value: state,
    });
    document.dispatchEvent(new Event("visibilitychange"));
  }, state);
}

test("a hidden tab hands over, and catches up when it is shown", async ({
  context,
  page,
  project,
}) => {
  await openLive(page, `/projects/${project.key}`);
  const other = await context.newPage();
  await other.goto(`/projects/${project.key}`);
  const takesOver = other.waitForResponse(/\/events\/stream$/);
  await setVisibility(page, "hidden");
  await takesOver;
  await project.ticket({ title: "One", status: "todo" });
  await expect(cards(other, "Todo")).toHaveText(["One"]);
  await expect(cards(page, "Todo")).toHaveCount(0);
  await setVisibility(page, "visible");
  await expect(cards(page, "Todo")).toHaveText(["One"]);
  await project.ticket({ title: "Two", status: "todo" });
  await expect(cards(page, "Todo")).toHaveText(["One", "Two"]);
});

test.describe("when the daemon goes away", () => {
  test.skip(!!process.env.E2E_BASE_URL, "needs a daemon it can stop");
  const daemon = new OwnDaemon();
  test.beforeAll(() => daemon.open());
  test.afterAll(() => daemon.close());

  for (const signal of ["SIGTERM", "SIGKILL"] as const) {
    test(`reconnects and catches up after ${signal}`, async ({
      page,
      playwright,
    }) => {
      const request = await playwright.request.newContext({
        baseURL: daemon.baseURL,
      });
      const project = new TestProject(request, randomKey());
      await project.create();
      await openLive(page, `${daemon.baseURL}/projects/${project.key}`);
      await page.getByRole("button", { name: "New ticket" }).click();
      const title = page.getByRole("dialog").getByLabel("Title");
      await title.fill("Unsaved");

      const status = page.getByText("Reconnecting…");
      const code = await daemon.stop(signal);
      if (signal === "SIGTERM") expect(code).toBe(0);
      await expect(status).toBeVisible();
      await daemon.start();
      await project.ticket({ title: "Missed", status: "todo" });
      await expect(status).toHaveCount(0);
      await expect(title).toHaveValue("Unsaved");
      await page.getByRole("button", { name: "Cancel" }).click();
      await expect(cards(page, "Todo")).toHaveText(["Missed"]);
      await project.ticket({ title: "Live", status: "todo" });
      await expect(cards(page, "Todo")).toHaveText(["Missed", "Live"]);
      await request.dispose();
    });
  }

  test("recovers a page that was opened meanwhile", async ({ page }) => {
    await daemon.stop("SIGTERM");
    await page.goto(daemon.baseURL);
    await expect(page.getByRole("alert")).toBeVisible();
    await daemon.start();
    await expect(page.getByRole("alert")).toHaveCount(0);
  });
});
