import { card, expect, test } from "./support/fixtures";

test("answers what an agent asks, and approves its spec", async ({ page, project }) => {
  const { id } = await project.ticket({ title: "Export orders", description: "My idea", status: "backlog" });
  await project.ticket({ title: "Other", status: "todo" });
  await page.goto("/questions");
  const section = page.getByRole("region", { name: id });
  await expect(page.getByRole("heading", { name: "Questions" })).toBeVisible();
  await expect(section).toHaveCount(0);

  await project.callTool("ask_questions", {
    id,
    questions: [
      { question: "Which orders?", choices: ["All", "New ones"], suggestion: "All" },
      { question: "What is the file called?" },
    ],
  });
  const which = section.getByLabel("Which orders?");
  const name = section.getByLabel("What is the file called?");
  await expect(which).toBeVisible();
  await expect(page.getByRole("link", { name: /^Questions \d+ waiting$/ })).toBeVisible();
  const answer = section.getByRole("button", { name: "Answer" });
  await expect(answer.first()).toBeDisabled();
  await name.fill("orders.csv, still typing");
  await section.getByRole("button", { name: "New ones" }).click();
  await expect(which).toHaveValue("New ones");
  await answer.first().click();
  await expect(which).toHaveCount(0);
  await expect(name).toHaveValue("orders.csv, still typing");

  // The ticket has them too, and doesn't drop an answer that isn't sent.
  await page.goto(`/projects/${project.key}/backlog`);
  await expect(page.getByRole("img", { name: "Waiting for you" })).toHaveCount(1);
  await page.getByRole("button", { name: "Export orders" }).click();
  const dialog = page.getByRole("dialog", { name: `Edit ${id}` });
  await dialog.getByLabel("What is the file called?").fill("orders.csv");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog.getByRole("alert")).toContainText("isn’t sent yet");
  await dialog.getByRole("button", { name: "Answer" }).click();
  await expect(dialog.getByLabel("What is the file called?")).toHaveCount(0);
  await dialog.getByText("Answered questions (2)").click();
  await expect(dialog.getByText("New ones")).toBeVisible();

  await project.callTool("propose_spec", { id, text: "First try" });
  const spec = dialog.getByLabel("Proposed spec");
  await expect(spec).toHaveValue("First try");
  await dialog.getByRole("button", { name: "Ask for changes" }).click();
  await dialog.getByLabel("What should be different?").fill("Say where the button is");
  await dialog.getByRole("button", { name: "Send" }).click();
  await expect(spec).toHaveCount(0);

  // Another one comes while the user changes this one.
  await project.callTool("propose_spec", { id, text: "Second try" });
  await spec.fill("Second try, changed");
  await project.callTool("propose_spec", { id, text: "Third try" });
  await expect(dialog.getByText("proposed another one")).toBeVisible();
  await expect(spec).toHaveValue("Second try, changed");
  await expect(dialog.getByRole("button", { name: "Approve" })).toBeDisabled();
  await dialog.getByRole("button", { name: "Show the new one" }).click();
  await expect(spec).toHaveValue("Third try");
  await spec.fill("Third try, by me");
  await dialog.getByRole("button", { name: "Approve" }).click();
  await expect(spec).toHaveCount(0);
  await expect(dialog.getByLabel("Description")).toHaveValue("My idea\n\n## Spec\n\nThird try, by me");
  await expect.poll(() => project.titles("todo")).toEqual(["Other", "Export orders"]);
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog).toHaveCount(0);
});

test("keeps an answer that couldn't be saved", async ({ page, project }) => {
  const { id } = await project.ticket({ title: "A", status: "todo" });
  await project.callTool("ask_questions", { id, questions: [{ question: "Why?" }] });
  await page.goto(`/projects/${project.key}`);
  await expect(card(page, "A").getByRole("img", { name: "Waiting for you" })).toBeVisible();
  await page.goto("/questions");
  await page.route(/\/answers$/, (route) =>
    route.fulfill({ status: 500, json: { code: "internal", message: "the disk is full" } })
  );
  const section = page.getByRole("region", { name: id });
  await section.getByLabel("Why?").fill("Because");
  await section.getByRole("button", { name: "Answer" }).click();
  await expect(section.getByRole("alert")).toContainText("the disk is full");
  await expect(section.getByLabel("Why?")).toHaveValue("Because");
});
