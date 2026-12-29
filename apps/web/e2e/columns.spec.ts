import { cards, expect, failRequests, test } from "./support/fixtures";

test("adds, renames, reorders, hides and deletes columns", async ({
  page,
  project,
}) => {
  await project.ticket({ title: "A", status: "todo" });
  await project.ticket({ title: "B", status: "done" });
  await page.goto(`/projects/${project.key}`);
  const headings = page.locator("main h2");
  const board = (...names: string[]) => expect(headings).toHaveText(names);
  await board("Todo", "In Progress", "Under Review", "Done");

  await page.getByRole("button", { name: "Manage columns" }).click();
  const dialog = page.getByRole("dialog", { name: "Columns" });
  const nameOf = (column: string) =>
    dialog.getByRole("textbox", { name: `Name of ${column}` });
  const press = (name: string) => dialog.getByRole("button", { name }).click();

  await dialog.getByLabel("New column name").fill("QA & Sign-off");
  await press("Add");
  await board("Todo", "In Progress", "Under Review", "Done", "QA & Sign-off");
  await expect(dialog.getByLabel("New column name")).toHaveValue("");

  await nameOf("QA & Sign-off").fill("QA");
  await nameOf("QA & Sign-off").press("Enter");
  await board("Todo", "In Progress", "Under Review", "Done", "QA");

  await press("Move QA up");
  await board("Todo", "In Progress", "Under Review", "QA", "Done");
  await expect(dialog.getByRole("button", { name: "Move QA up" })).toBeFocused();
  await press("Move Todo down");
  await board("In Progress", "Todo", "Under Review", "QA", "Done");
  await expect(
    dialog.getByRole("button", { name: "Move Todo down" })
  ).toBeFocused();

  await press("Hide Under Review from the board");
  await board("In Progress", "Todo", "QA", "Done");

  // An empty column goes at once; one with tickets needs a place for them.
  await press("Delete In Progress");
  await press("Delete column");
  await board("Todo", "QA", "Done");
  await press("Delete Todo");
  await dialog
    .getByLabel("Delete Todo and move its 1 ticket to")
    .selectOption("Done");
  await press("Delete column");
  await board("QA", "Done");

  await press("Close");
  await expect(dialog).toBeHidden();
  await expect(cards(page, "Done")).toHaveText(["B", "A"]);
  const columns = await project.columns();
  expect(columns.map((c) => [c.slug, c.name, c.on_board])).toEqual([
    ["backlog", "Backlog", false],
    ["under_review", "Under Review", false],
    ["qa_sign_off", "QA", true],
    ["done", "Done", true],
  ]);
  expect(await project.titles("done")).toEqual(["B", "A"]);

  // New tickets, the dialog and the backlog follow the project's own columns.
  await page.getByRole("button", { name: "New ticket" }).click();
  await expect(
    page.getByRole("dialog").getByLabel("Status").locator("option")
  ).toHaveText(["Backlog", "Under Review", "QA", "Done"]);
  await expect(page.getByRole("dialog").getByLabel("Status")).toHaveValue(
    "qa_sign_off"
  );
  await page.keyboard.press("Escape");
  await project.ticket({ title: "C", status: "backlog" });
  await project.ticket({ title: "D", status: "under_review" });
  await page.getByRole("link", { name: "Backlog" }).click();
  await expect(headings).toHaveText(["Backlog", "Under Review"]);
  await page.getByRole("button", { name: "QA" }).last().click();
  await expect.poll(() => project.titles("qa_sign_off")).toEqual(["D"]);
});

test("shows why a column can't be changed", async ({ page, project }) => {
  await page.goto(`/projects/${project.key}`);
  await page.getByRole("button", { name: "Manage columns" }).click();
  const dialog = page.getByRole("dialog", { name: "Columns" });
  const nameOf = (column: string) =>
    dialog.getByRole("textbox", { name: `Name of ${column}` });
  await dialog.getByLabel("New column name").fill("Done");
  await dialog.getByRole("button", { name: "Add" }).click();
  await expect(dialog.getByRole("alert")).toHaveText(
    `${project.key} already has a column done`
  );
  await expect(dialog.getByLabel("New column name")).toHaveValue("Done");

  await failRequests(page, /\/columns\//, "PATCH");
  await failRequests(page, /\/columns\//, "PUT");
  await nameOf("Todo").fill("Next up");
  await dialog
    .getByRole("button", { name: "Save the name of Todo" })
    .click();
  await expect(dialog.getByRole("alert")).toHaveText("the disk is full");
  await expect(nameOf("Todo")).toHaveValue("Next up");

  await dialog.getByRole("button", { name: "Move Todo down" }).click();
  await expect(dialog.getByRole("alert")).toHaveText("the disk is full");
  await expect(dialog.getByRole("listitem").nth(1)).toHaveAccessibleName(
    "Todo"
  );
});
