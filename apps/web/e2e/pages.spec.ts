import {
  card,
  cards,
  expect,
  failRequests,
  randomKey,
  test,
} from "./support/fixtures";

test("filters and groups the board by label", async ({ page, project }) => {
  await project.ticket({ title: "A", status: "todo", labels: ["web", "ui"] });
  await project.ticket({ title: "B", status: "done", labels: ["web"] });
  await project.ticket({ title: "C", status: "done" });
  await project.ticket({ title: "Later", labels: ["web"] });
  await page.goto(`/projects/${project.key}`);
  await expect(page.getByText("3 tickets")).toBeVisible();

  await page.getByRole("button", { name: "web", exact: true }).click();
  await expect(cards(page, "Done")).toHaveText(["B"]);
  await expect(page.getByText("2 tickets")).toBeVisible();
  await page.getByRole("button", { name: "All", exact: true }).click();
  await expect(cards(page, "Done")).toHaveText(["B", "C"]);

  await page.getByRole("button", { name: "Group by label" }).click();
  const group = (label: string) =>
    page
      .locator("section")
      .filter({ has: page.locator("div:first-child", { hasText: label }) })
      .first();
  await expect(group("(no label)").locator("p")).toHaveText(["C"]);
  await expect(card(page, "A")).toHaveCount(2);
  await card(page, "B").click();
  await expect(page.getByRole("dialog").getByLabel("Title")).toHaveValue("B");
});

test("shows the backlog and moves tickets to the board", async ({
  page,
  project,
}) => {
  await project.ticket({ title: "First", status: "todo" });
  await project.ticket({ title: "Later" });
  await page.goto(`/projects/${project.key}`);
  await page.getByRole("link", { name: "Backlog" }).click();
  await expect(page.getByText("1 tickets")).toBeVisible();

  await page.getByRole("button", { name: "New ticket" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByLabel("Status")).toHaveValue("backlog");
  await dialog.getByLabel("Title").fill("Much later");
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(page.getByText("2 tickets")).toBeVisible();

  await page.getByRole("button", { name: "Todo" }).first().click();
  await expect(page.getByText("1 tickets")).toBeVisible();
  await page.getByRole("link", { name: "Board" }).click();
  await expect(cards(page, "Todo")).toHaveText(["First", "Later"]);
  // The board shows a move before it is saved.
  await expect.poll(() => project.titles("todo")).toEqual(["First", "Later"]);

  await failRequests(page, /\/move$/, "POST");
  await page.getByRole("link", { name: "Backlog" }).click();
  await page.getByRole("button", { name: "Todo" }).click();
  await expect(page.getByRole("alert")).toContainText("the disk is full");
  await expect(page.getByRole("button", { name: "Much later" })).toBeVisible();
});

test("lists tickets by label and edits them", async ({ page, project }) => {
  await project.ticket({ title: "A", status: "todo", labels: ["web"] });
  await project.ticket({ title: "B", labels: ["web", "ui"] });
  await page.goto(`/projects/${project.key}/labels`);
  await expect(page.getByText("2 labels")).toBeVisible();
  await expect(card(page, "B")).toHaveCount(2);
  await card(page, "A").press("Enter");
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "Remove web" }).click();
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("3 labels")).toBeVisible();
});

test("searches one project or all of them", async ({ page, project }) => {
  // The key is random, so it is also a word no other test uses.
  const word = `needle${project.key}`;
  await project.ticket({ title: `On the board ${word}`, status: "todo" });
  await project.ticket({ title: `Not yet ${word}` });
  await page.goto(`/projects/${project.key}`);
  const box = page.getByPlaceholder("Search tickets…");
  await box.fill(word);
  await box.press("Enter");
  await expect(
    page.getByText(`2 matches for “${word}” in ${project.name}`)
  ).toBeVisible();

  await page.getByRole("link", { name: "Not yet" }).click();
  await expect(page).toHaveURL(`/projects/${project.key}/backlog`);
  await page.goto(`/search?q=${word}`);
  await expect(page.getByText("2 matches")).toContainText("across all projects");
  await page.getByRole("link", { name: "On the board" }).click();
  await expect(page).toHaveURL(`/projects/${project.key}`);

  await page.goto(`/search?q=no-such-${word}`);
  await expect(page.getByText("No tickets matched your search.")).toBeVisible();
  await page.goto("/search?q=x&project=NOPE");
  await expect(page.getByRole("alert")).toHaveText("Project not found: NOPE");
});

test("creates and deletes a project", async ({ page }) => {
  const key = randomKey();
  await page.goto("/projects");
  await page.getByRole("button", { name: "New project" }).click();
  const dialog = page.getByRole("dialog", { name: "New project" });
  await dialog.getByLabel("Key").fill("1");
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(dialog.getByRole("alert")).toContainText("key must be 2-10");
  await expect(dialog.getByRole("alert")).toContainText("name is required");
  await dialog.getByLabel("Key").fill(key.toLowerCase());
  await dialog.getByLabel("Name").fill(`New ${key}`);
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(page).toHaveURL(`/projects/${key}`);
  await expect(
    page.getByRole("heading", { name: `New ${key} · Board` })
  ).toBeVisible();

  const remove = page.getByRole("dialog", { name: "Delete project" });
  await failRequests(page, /\/api\/v1\/projects\//, "DELETE");
  await page.getByRole("button", { name: `Delete project New ${key}` }).click();
  await remove.getByRole("button", { name: "Delete project" }).click();
  await expect(remove.getByRole("alert")).toHaveText("the disk is full");
  await page.unrouteAll();
  await remove.getByRole("button", { name: "Delete project" }).click();
  await expect(remove).toBeHidden();
  await expect(page).not.toHaveURL(`/projects/${key}`);
  await expect(page.getByRole("link", { name: `New ${key}` })).toHaveCount(0);

  await page.goto(`/projects/${key}`);
  await expect(page.getByRole("heading", { name: "Not found" })).toBeVisible();
});

test("opens a project from the home page", async ({ page, project }) => {
  await page.goto("/");
  await expect(page).toHaveURL(/\/projects\/\w+$/);
  await page.getByRole("link", { name: project.name }).click();
  await expect(
    page.getByRole("heading", { name: `${project.name} · Board` })
  ).toBeVisible();
  await page.goto("/no/such/page");
  await expect(page.getByRole("heading", { name: "Not found" })).toBeVisible();
});

test("offers to try again when the server can't be reached", async ({
  page,
  project,
}) => {
  let down = true;
  await page.route(/\/api\/v1\//, (route) =>
    // Never the event stream: with it, the page recovers by itself.
    down || route.request().url().includes("/events/")
      ? route.abort()
      : route.fallback()
  );
  await page.goto(`/projects/${project.key}`);
  await expect(page.getByRole("alert")).toContainText("Can't reach Ticketer");
  down = false;
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(
    page.getByRole("heading", { name: `${project.name} · Board` })
  ).toBeVisible();
});
