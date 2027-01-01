import {
  card,
  cards,
  choose,
  column,
  drag,
  expect,
  expectOptions,
  failRequests,
  filterBy,
  opener,
  test,
} from "./support/fixtures";

test("creates, edits and deletes a ticket", async ({ page, project }) => {
  await page.goto(`/projects/${project.key}`);
  await page.getByRole("button", { name: "New ticket" }).click();
  const dialog = page.getByRole("dialog", { name: "New ticket" });
  await expectOptions(dialog, "Status", [
    "Backlog",
    "Todo",
    "In Progress",
    "Under Review",
    "Done",
  ]);
  await expect(dialog.getByLabel("Status")).toHaveText("Todo");
  await dialog.getByLabel("Title").fill("Write the docs");
  await dialog.getByLabel("Description").fill("All of them");
  await choose(dialog, "Type", "Story");
  await choose(dialog, "Priority", "High");
  await expect(dialog.getByLabel("Effort")).toHaveText("Not set");
  await choose(dialog, "Effort", "Medium");
  await dialog.getByLabel("Assignee").fill("Ada");
  await dialog.getByLabel("Labels").fill("docs");
  await dialog.getByLabel("Labels").press("Enter");
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(dialog).toBeHidden();

  const id = `${project.key}-001`;
  await expect(cards(page, "Todo")).toHaveText(["Write the docs"]);
  await expect(card(page, id)).toContainText("All of them");
  await expect(
    card(page, id).getByRole("img", { name: "Medium effort" })
  ).toBeVisible();

  await card(page, id).click();
  const edit = page.getByRole("dialog", { name: `Edit ${id}` });
  await expect(edit.getByLabel("Description")).toHaveValue("All of them");
  await edit.getByLabel("Title").fill("Write the manual");
  await choose(edit, "Status", "Done");
  await edit.getByRole("button", { name: "Remove docs" }).click();
  await edit.getByRole("button", { name: "Save" }).click();
  await expect(edit).toBeHidden();
  await expect(cards(page, "Todo")).toHaveCount(0);
  await expect(cards(page, "Done")).toHaveText(["Write the manual"]);
  expect(await project.send("get", `/tickets/${id}`)).toMatchObject({
    title: "Write the manual",
    description: "All of them",
    type: "story",
    status: "done",
    priority: "high",
    effort: "medium",
    assignee: "Ada",
    labels: [],
  });

  await card(page, id).click();
  await edit.getByRole("button", { name: "Delete" }).click();
  await expect(edit).toBeHidden();
  await expect(cards(page, "Done")).toHaveCount(0);
  expect(await project.titles("done")).toEqual([]);
});

test("saves only what was edited", async ({ page, project }) => {
  const { id } = await project.ticket({ title: "One", status: "todo" });
  await page.goto(`/projects/${project.key}`);
  await card(page, "One").click();
  await project.send("patch", `/tickets/${id}`, { status: "done" });
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Assignee").fill("Ada");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(cards(page, "Done")).toHaveText(["One"]);
});

test("drags tickets within and between columns", async ({ page, project }) => {
  for (const title of ["A", "B", "C"]) {
    await project.ticket({ title, status: "todo" });
  }
  await project.ticket({ title: "X", status: "done" });
  await project.ticket({ title: "Y", status: "done" });
  await page.goto(`/projects/${project.key}`);

  await drag(page, card(page, "C"), card(page, "A"), "top");
  await expect(cards(page, "Todo")).toHaveText(["C", "A", "B"]);
  await expect.poll(() => project.titles("todo")).toEqual(["C", "A", "B"]);

  await drag(page, card(page, "A"), card(page, "Y"), "top");
  await expect(cards(page, "Todo")).toHaveText(["C", "B"]);
  await expect(cards(page, "Done")).toHaveText(["X", "A", "Y"]);
  await expect.poll(() => project.titles("done")).toEqual(["X", "A", "Y"]);

  await drag(page, card(page, "B"), column(page, "In Progress"));
  await expect(cards(page, "In Progress")).toHaveText(["B"]);
  await expect.poll(() => project.titles("in_progress")).toEqual(["B"]);

  await page.reload();
  await expect(cards(page, "Done")).toHaveText(["X", "A", "Y"]);
});

test("drops next to the right card when a filter hides others", async ({
  page,
  project,
}) => {
  await project.ticket({ title: "A", status: "todo", labels: ["web"] });
  await project.ticket({ title: "Hidden", status: "todo" });
  await project.ticket({ title: "B", status: "todo", labels: ["web"] });
  await project.ticket({ title: "C", status: "done", labels: ["web"] });
  await page.goto(`/projects/${project.key}`);
  await filterBy(page, "web");
  await expect(cards(page, "Todo")).toHaveText(["A", "B"]);

  await drag(page, card(page, "C"), card(page, "B"), "top");
  await expect(cards(page, "Todo")).toHaveText(["A", "C", "B"]);
  await expect
    .poll(() => project.titles("todo"))
    .toEqual(["A", "Hidden", "C", "B"]);
});

test("puts a card back when its move can't be saved", async ({
  page,
  project,
}) => {
  await project.ticket({ title: "A", status: "todo" });
  await project.ticket({ title: "B", status: "todo" });
  await failRequests(page, /\/move$/, "POST");
  await page.goto(`/projects/${project.key}`);

  await drag(page, card(page, "A"), column(page, "Done"));
  await expect(page.getByRole("alert")).toHaveText(
    `Couldn't move ${project.key}-001. the disk is full`
  );
  await expect(cards(page, "Todo")).toHaveText(["A", "B"]);
  await expect(cards(page, "Done")).toHaveCount(0);

  await page.getByRole("button", { name: "Dismiss" }).click();
  await expect(page.getByRole("alert")).toBeHidden();
});

test("keeps the text when a ticket can't be saved", async ({
  page,
  project,
}) => {
  await project.ticket({ title: "One", status: "todo" });
  await failRequests(page, /\/api\/v1\/tickets/, "POST");
  await failRequests(page, /\/api\/v1\/tickets/, "PATCH");
  await failRequests(page, /\/api\/v1\/tickets/, "DELETE");
  await page.goto(`/projects/${project.key}`);
  const dialog = page.getByRole("dialog");

  await page.getByRole("button", { name: "New ticket" }).click();
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(dialog.getByRole("alert")).toHaveText("Title is required");
  await dialog.getByLabel("Title").fill("A long thought");
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(dialog.getByRole("alert")).toHaveText("the disk is full");
  await expect(dialog.getByLabel("Title")).toHaveValue("A long thought");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();

  await card(page, "One").click();
  await dialog.getByLabel("Description").fill("More");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog.getByRole("alert")).toHaveText("the disk is full");
  await expect(dialog.getByLabel("Description")).toHaveValue("More");
  await dialog.getByRole("button", { name: "Delete" }).click();
  await expect(dialog.getByRole("alert")).toHaveText("the disk is full");
  await dialog.getByRole("button", { name: "Close" }).click();
  await expect(cards(page, "Todo")).toHaveText(["One"]);

  // The daemon stopped.
  await page.route(/\/api\/v1\/tickets/, (route) => route.abort());
  await card(page, "One").click();
  await dialog.getByLabel("Title").fill("Two");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog.getByRole("alert")).toContainText("Can't reach Ticketer");
  await expect(dialog.getByLabel("Title")).toHaveValue("Two");
});

test("works with the keyboard alone", async ({ page, project }) => {
  await project.ticket({ title: "One", status: "todo" });
  await page.goto(`/projects/${project.key}`);
  await opener(card(page, "One")).focus();
  await page.keyboard.press("Enter");
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByLabel("Title")).toBeFocused();

  // Tab stays inside, in both directions.
  for (const key of ["Tab", "Shift+Tab"]) {
    for (let i = 0; i < 15; i++) {
      await page.keyboard.press(key);
      await expect(dialog.locator(":focus")).toHaveCount(1);
    }
  }

  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(opener(card(page, "One"))).toBeFocused();

  await page.keyboard.press("Space");
  await expect(dialog.getByLabel("Title")).toBeFocused();
  await dialog.getByLabel("Title").fill("Two");
  await page.keyboard.press("Enter");
  await expect(cards(page, "Todo")).toHaveText(["Two"]);
});

test("closes the dialog with a click outside", async ({ page, project }) => {
  await project.ticket({ title: "One", status: "todo" });
  await page.goto(`/projects/${project.key}`);
  await card(page, "One").click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await page.mouse.click(5, 5);
  await expect(page.getByRole("dialog")).toBeHidden();
});

test("adds a ticket to a column", async ({ page, project }) => {
  await page.goto(`/projects/${project.key}`);
  await page
    .getByRole("button", { name: "Add a ticket to In Progress" })
    .click();
  const dialog = page.getByRole("dialog", { name: "New ticket" });
  await expect(dialog.getByLabel("Status")).toHaveText("In Progress");
  await dialog.getByLabel("Title").fill("One");
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(cards(page, "In Progress")).toHaveText(["One"]);
});

test("moves tickets with the keyboard", async ({ page, project }) => {
  await project.ticket({ title: "A", status: "todo", labels: ["web"] });
  await project.ticket({ title: "Hidden", status: "todo" });
  await project.ticket({ title: "B", status: "todo", labels: ["web"] });
  await page.goto(`/projects/${project.key}`);
  await filterBy(page, "web");
  await expect(cards(page, "Todo")).toHaveText(["A", "B"]);
  const menu = (title: string) =>
    card(page, title).getByRole("button", { name: /^Move / });
  const pick = async (item: string) => {
    await page.keyboard.press("Enter");
    const option = page.getByRole("menuitem", { name: item, exact: true });
    // Typing its name goes to it, as in any menu.
    await expect(page.getByRole("menu")).toBeVisible();
    await page.keyboard.type(item);
    await expect(option).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(page.getByRole("menu")).toHaveCount(0);
  };

  // The first card has nowhere to go up to.
  await opener(card(page, "A")).focus();
  await page.keyboard.press("Tab");
  await expect(menu("A")).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(
    page.getByRole("menuitem", { name: "Move up" })
  ).toHaveAttribute("aria-disabled", "true");
  await page.keyboard.press("Escape");
  await expect(menu("A")).toBeFocused();

  await pick("Move down");
  await expect(cards(page, "Todo")).toHaveText(["B", "A"]);
  await expect(menu("A")).toBeFocused();
  await expect
    .poll(() => project.titles("todo"))
    .toEqual(["Hidden", "B", "A"]);

  await pick("Done");
  await expect(cards(page, "Done")).toHaveText(["A"]);
  await expect(cards(page, "Todo")).toHaveText(["B"]);
  await expect(menu("A")).toBeFocused();
  await expect.poll(() => project.titles("done")).toEqual(["A"]);

  // It leaves the board, so the focus stays where it was.
  await pick("Backlog");
  await expect(cards(page, "Done")).toHaveCount(0);
  await expect(
    page.getByRole("button", { name: "Add a ticket to Done" })
  ).toBeFocused();
  await expect.poll(() => project.titles("backlog")).toEqual(["A"]);
});
