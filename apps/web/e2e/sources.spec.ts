import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { basename, join } from "node:path";
import { card, choose, expect, failRequests, test } from "./support/fixtures";

const folder = () => mkdtemp(join(tmpdir(), "ticketer-source-"));

test("adds, changes and forgets sources", async ({ page, project }) => {
  const [one, two] = [await folder(), await folder()];
  await project.ticket({ title: "A", status: "todo" });
  await page.goto(`/projects/${project.key}`);
  await page.getByRole("button", { name: "Manage sources" }).click();
  const dialog = page.getByRole("dialog", { name: "Sources" });
  const added = dialog.getByRole("form", { name: "New source" });

  await added.getByLabel("Folder").fill("code/shop");
  await added.getByRole("button", { name: "Add source" }).click();
  await expect(dialog.getByRole("alert")).toContainText("must be a full path");
  await expect(added.getByLabel("Folder")).toHaveValue("code/shop");
  await added.getByLabel("Folder").fill(one);
  await added.getByRole("button", { name: "Add source" }).click();
  await expect(dialog.getByRole("listitem")).toHaveCount(1);
  await expect(dialog.getByRole("listitem")).toContainText(one);
  await expect(added.getByLabel("Folder")).toHaveValue("");

  const first = dialog.getByRole("listitem").first();
  await first.getByRole("button", { name: /^Edit / }).click();
  await first.getByLabel("Name").fill("Shop");
  await first.getByLabel("Git address").fill("https://ada:secret@example.com/shop.git");
  await first.getByRole("button", { name: "Save" }).click();
  await expect(first.getByRole("alert")).toContainText("can't contain");
  await first.getByLabel("Git address").fill("git@example.com:ada/shop.git");
  await first.getByRole("button", { name: "Save" }).click();
  await expect(first.getByRole("form")).toHaveCount(0);
  await expect(first).toContainText("Shop");
  await expect(first).toContainText("git@example.com:ada/shop.git");

  await added.getByLabel("Folder").fill(two);
  await added.getByLabel("Name").fill("API");
  await added.getByRole("button", { name: "Add source" }).click();
  await expect(dialog.getByRole("listitem")).toHaveCount(2);
  await rm(two, { recursive: true });
  await page.reload();

  // With two of them, a ticket can say which.
  await card(page, "A").click();
  const ticket = page.getByRole("dialog", { name: /^Edit / });
  await expect(ticket.getByLabel("Source")).toHaveText("Not set");
  await choose(ticket, "Source", "API");
  await ticket.getByRole("button", { name: "Save" }).click();
  await expect(ticket).toBeHidden();
  const [{ id, source }] = await project.send("get", `/tickets?project=${project.key}`);
  expect(source).toBe("api");

  await page.getByRole("button", { name: "Manage sources" }).click();
  const api = dialog.getByRole("listitem", { name: "API" });
  await expect(api).toContainText("isn’t there now");
  await api.getByRole("button", { name: "Delete API" }).click();
  await api.getByRole("button", { name: "Forget source" }).click();
  await expect(dialog.getByRole("listitem")).toHaveCount(1);
  expect(await project.send("get", `/tickets/${id}`)).toMatchObject({ source: "" });
  const sources = await project.send("get", `/projects/${project.key}/sources`);
  expect(sources).toMatchObject([{ slug: slugOf(one), name: "Shop", found: true }]);

  // With one, there is nothing to choose.
  await dialog.getByRole("button", { name: "Close" }).click();
  await card(page, "A").click();
  await expect(ticket.getByLabel("Priority")).toBeVisible();
  await expect(ticket.getByLabel("Source")).toHaveCount(0);
  await rm(one, { recursive: true });
});

test("keeps the text when a source can't be saved", async ({ page, project }) => {
  await page.goto(`/projects/${project.key}`);
  await page.getByRole("button", { name: "Manage sources" }).click();
  const dialog = page.getByRole("dialog", { name: "Sources" });
  await failRequests(page, /\/sources$/, "POST");
  await dialog.getByLabel("Folder").fill(tmpdir());
  await dialog.getByRole("button", { name: "Add source" }).click();
  await expect(dialog.getByRole("alert")).toBeVisible();
  await expect(dialog.getByLabel("Folder")).toHaveValue(tmpdir());
});

/** What the daemon makes of a folder's name. */
const slugOf = (path: string) =>
  basename(path)
    .toLowerCase()
    .split(/[^a-z0-9]+/)
    .filter(Boolean)
    .join("_");
