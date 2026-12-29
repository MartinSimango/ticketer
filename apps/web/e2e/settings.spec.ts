import { expect, failRequests, test } from "./support/fixtures";

// The settings belong to the whole server, so this is the only test that
// changes them, and it puts them back.
test("shows and changes the settings", async ({ page, request }) => {
  const url = "/api/v1/settings";
  const before = await (await request.get(url)).json();
  await page.goto("/settings");
  await expect(page.getByLabel("Port")).toHaveValue(String(before.port));
  await expect(page.getByLabel("Port")).toBeEnabled({
    enabled: !before.fixed_by_env.includes("port"),
  });
  await expect(page.getByLabel("Database file")).toHaveValue(
    before.database_path
  );

  const origins = page.getByLabel("Allowed origins");
  const save = page.getByRole("button", { name: "Save" });
  await origins.fill("not an origin");
  await save.click();
  await expect(page.getByRole("alert")).toContainText(
    "allowed_origins must hold origins"
  );
  await expect(origins).toHaveValue("not an origin");

  await origins.fill("http://localhost:3999\nhttps://example.com");
  await save.click();
  await expect(page.getByRole("status")).toHaveText("Saved. Restart to apply.");
  expect((await (await request.get(url)).json()).allowed_origins).toEqual([
    "http://localhost:3999",
    "https://example.com",
  ]);

  await origins.fill(before.allowed_origins.join("\n"));
  await save.click();
  await expect(page.getByRole("status")).toHaveText("Saved.");

  await failRequests(page, /\/api\/v1\/settings$/, "GET");
  await page.reload();
  await expect(page.getByRole("alert")).toHaveText("the disk is full");
});
