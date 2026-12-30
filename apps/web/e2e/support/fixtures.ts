import {
  expect,
  test as base,
  type APIRequestContext,
  type Locator,
  type Page,
} from "@playwright/test";
import type { components } from "../../src/api/schema.gen";

/** The daemon itself, without `vite preview` in front of it. */
const daemonURL =
  process.env.E2E_BASE_URL ?? `http://127.0.0.1:${process.env.E2E_API_PORT}`;

type Schemas = components["schemas"];
type NewTicket = Omit<Schemas["TicketCreate"], "project">;

/** A project of the test's own, so that tests can run at the same time. */
export class TestProject {
  readonly key: string;
  readonly name: string;
  private readonly api: APIRequestContext;

  constructor(api: APIRequestContext, key: string) {
    this.api = api;
    this.key = key;
    this.name = `Project ${key}`;
  }

  async create() {
    await this.send("post", "/projects", { key: this.key, name: this.name });
  }

  ticket(ticket: NewTicket): Promise<Schemas["Ticket"]> {
    return this.send("post", "/tickets", { ...ticket, project: this.key });
  }

  /** The titles in a column, in the server's order. */
  async titles(status: string): Promise<string[]> {
    const tickets: Schemas["Ticket"][] = await this.send(
      "get",
      `/tickets?project=${this.key}&status=${status}`
    );
    return tickets.map((t) => t.title);
  }

  columns(): Promise<Schemas["Column"][]> {
    return this.send("get", `/projects/${this.key}/columns`);
  }

  async send(method: "get" | "post" | "patch" | "delete", path: string, data?: object) {
    const res = await this.api[method](`/api/v1${path}`, { data });
    expect(res.ok(), `${method} ${path}: ${await res.text()}`).toBe(true);
    return res.status() === 204 ? undefined : res.json();
  }

  /** Changes something the way an AI agent does. */
  async callTool(name: string, args: object) {
    const res = await this.api.post(`${daemonURL}/mcp`, {
      headers: { Accept: "application/json, text/event-stream" },
      data: {
        jsonrpc: "2.0",
        id: 1,
        method: "tools/call",
        params: { name, arguments: args },
      },
    });
    const { result } = await res.json();
    expect(result?.isError ?? !result, JSON.stringify(result)).toBe(false);
  }
}

export function randomKey(): string {
  const random = Math.random().toString(36).slice(2, 9).padEnd(7, "0");
  return `E${random.toUpperCase()}`;
}

export const test = base.extend<{ project: TestProject; noErrors: void }>({
  project: async ({ request }, use) => {
    const project = new TestProject(request, randomKey());
    await project.create();
    await use(project);
  },

  // Uncaught errors, and anything the Content-Security-Policy blocks.
  noErrors: [
    async ({ page }, use) => {
      const errors: string[] = [];
      page.on("pageerror", (err) => errors.push(err.message));
      page.on("console", (msg) => {
        if (msg.text().includes("Content Security Policy")) {
          errors.push(msg.text());
        }
      });
      await use();
      expect(errors).toEqual([]);
    },
    { auto: true },
  ],
});

export { expect };

export const column = (page: Page, name: string) =>
  page.getByRole("region", { name, exact: true });

/** The titles of the cards in a board column, in order. */
export const cards = (page: Page, name: string) =>
  column(page, name).getByRole("article").getByRole("heading");

/** A ticket's card, by its title or id. */
export const card = (page: Page, text: string) =>
  page
    .getByRole("main")
    .getByRole("article")
    .filter({ has: page.getByText(text, { exact: true }) });

/** The button that covers a card and opens its ticket. */
export const opener = (card: Locator) =>
  card.getByRole("heading").getByRole("button");

/** Shows only the tickets with a label, or all of them. */
export async function filterBy(page: Page, label: string) {
  await page.getByRole("button", { name: "Filter", exact: true }).click();
  await page.getByRole("menuitemradio", { name: label, exact: true }).click();
}

/** Picks a value in a dialog's select. */
export async function choose(dialog: Locator, label: string, value: string) {
  await dialog.getByLabel(label).click();
  await dialog
    .page()
    .getByRole("option", { name: value, exact: true })
    .click();
}

/** The values that a dialog's select offers. */
export async function expectOptions(
  dialog: Locator,
  label: string,
  values: string[]
) {
  await dialog.getByLabel(label).click();
  await expect(dialog.page().getByRole("option")).toHaveText(values);
  await dialog.page().keyboard.press("Escape");
  await expect(dialog.page().getByRole("option")).toHaveCount(0);
}

/** Drags a card and drops it near the top or bottom edge of a target. */
export async function drag(
  page: Page,
  from: Locator,
  to: Locator,
  edge: "top" | "bottom" = "bottom"
) {
  const a = await box(from);
  const b = await box(to);
  // The dragged card's middle decides, and it moves with the pointer.
  const x = a.x + a.width / 2;
  const y = a.y + a.height / 2;
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x, y + 8, { steps: 3 });
  await page.mouse.move(
    b.x + b.width / 2,
    edge === "top" ? b.y + 4 : b.y + b.height - 4,
    { steps: 10 }
  );
  await page.mouse.up();
}

/** Where an element is, once it has stopped moving. */
async function box(locator: Locator) {
  await locator.click({ trial: true });
  const found = await locator.boundingBox();
  if (!found) throw new Error("not visible");
  return found;
}

/** Makes matching API requests fail the way the daemon reports a failure. */
export function failRequests(page: Page, url: RegExp, method: string) {
  return page.route(url, (route) =>
    route.request().method() === method
      ? route.fulfill({
          status: 500,
          json: { code: "internal", message: "the disk is full" },
        })
      : route.fallback()
  );
}
