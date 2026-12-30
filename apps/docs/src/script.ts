const $ = <T extends Element>(selector: string, root: ParentNode = document) => root.querySelector<T>(selector)!;

// Copy buttons
document.addEventListener("click", async (event) => {
  const button = (event.target as Element).closest<HTMLButtonElement>(".copy");
  if (!button) return;
  await navigator.clipboard.writeText($("code", button.parentElement!).textContent!.trimEnd());
  button.dataset.copied = "";
  button.ariaLabel = "Copied";
  setTimeout(() => {
    delete button.dataset.copied;
    button.ariaLabel = "Copy";
  }, 1500);
});

// The menu, on a narrow screen
const toggle = $<HTMLButtonElement>(".menu-toggle");
const menu = $<HTMLElement>("#menu");
function setMenu(open: boolean) {
  document.documentElement.toggleAttribute("data-menu", open);
  toggle.ariaExpanded = String(open);
}
toggle.addEventListener("click", () => setMenu(toggle.ariaExpanded !== "true"));
menu.addEventListener("click", (event) => {
  if ((event.target as Element).closest("a")) setMenu(false);
});
document.addEventListener("keydown", (event) => {
  if (event.key === "Escape" && toggle.ariaExpanded === "true") {
    setMenu(false);
    toggle.focus();
  }
});

// The section on the screen, in the menu
const links = [...menu.querySelectorAll<HTMLAnchorElement>(".sections a")];
const headings = links.map((a) => document.getElementById(decodeURIComponent(a.hash.slice(1)))!);
function mark() {
  let current = headings.findLastIndex((h) => h.getBoundingClientRect().top < 140);
  if (innerHeight + scrollY >= document.documentElement.scrollHeight - 2 && scrollY > 0) current = links.length - 1;
  links.forEach((a, i) => (i === current ? a.setAttribute("aria-current", "location") : a.removeAttribute("aria-current")));
}
addEventListener("scroll", mark, { passive: true });
mark();
$('[aria-current="page"]', menu)?.scrollIntoView({ block: "nearest" });

// A link to a command opens it
function unfold() {
  const details = document.getElementById(decodeURIComponent(location.hash.slice(1)))?.closest("details");
  if (details) details.open = true;
}
addEventListener("hashchange", unfold);
unfold();

// Search
type Part = { title: string; url: string; excerpt: string };
type Data = { meta: { title: string }; sub_results: Part[] };
type Pagefind = {
  options(o: object): Promise<void>;
  debouncedSearch(q: string, o: object, ms: number): Promise<{ results: { data(): Promise<Data> }[] } | null>;
};
const dialog = $<HTMLDialogElement>("dialog.search");
const input = $<HTMLInputElement>("input", dialog);
const list = $<HTMLUListElement>("#results");
const status = $<HTMLElement>("[role=status]", dialog);
const apple = /Mac|iPhone|iPad/.test(navigator.platform);
if (!apple) $("kbd").textContent = "Ctrl K";

let engine: Promise<Pagefind> | undefined;
async function load(): Promise<Pagefind> {
  const file = `${document.body.dataset.base}/pagefind/pagefind.js`;
  const pagefind: Pagefind = await import(/* @vite-ignore */ file);
  await pagefind.options({ excerptLength: 18 });
  return pagefind;
}

function open() {
  setMenu(false);
  engine ??= load();
  engine.catch(() => (engine = undefined));
  if (!dialog.open) dialog.showModal();
  input.select();
}

let selected = -1;
function select(i: number) {
  const items = [...list.children] as HTMLElement[];
  if (items.length === 0) {
    selected = -1;
    input.removeAttribute("aria-activedescendant");
    return;
  }
  selected = (i + items.length) % items.length;
  items.forEach((item, n) => (item.ariaSelected = String(n === selected)));
  input.setAttribute("aria-activedescendant", items[selected].id);
  items[selected].scrollIntoView({ block: "nearest" });
}

function show(parts: (Part & { page: string })[], message: string) {
  list.replaceChildren(
    ...parts.map((part, i) => {
      const item = document.createElement("li");
      item.id = `result-${i}`;
      item.role = "option";
      const a = document.createElement("a");
      a.href = part.url;
      a.tabIndex = -1;
      const title = document.createElement("strong");
      title.textContent = part.title === part.page ? part.page : `${part.page} › ${part.title}`;
      const text = document.createElement("span");
      text.innerHTML = part.excerpt; // Pagefind escapes it, and adds <mark>
      a.append(title, text);
      item.append(a);
      item.addEventListener("pointermove", () => selected !== i && select(i));
      return item;
    }),
  );
  status.textContent = message;
  input.ariaExpanded = String(parts.length > 0);
  select(0);
}

input.addEventListener("input", async () => {
  const query = input.value.trim();
  if (!query) return show([], "");
  try {
    engine ??= load();
    const found = await (await engine).debouncedSearch(query, {}, 100);
    if (!found) return; // there is a newer search
    const pages = await Promise.all(found.results.slice(0, 6).map((r) => r.data()));
    if (input.value.trim() !== query) return;
    const parts = pages.flatMap((p) => p.sub_results.slice(0, 3).map((s) => ({ ...s, url: s.url.replace(/(index)?\.html/, ""), page: p.meta.title })));
    show(parts.slice(0, 12), parts.length ? "" : `Nothing found for “${query}”`);
  } catch {
    show([], "The search doesn't work right now");
  }
});
input.addEventListener("keydown", (event) => {
  if (event.isComposing) return;
  if (event.key === "ArrowDown") select(selected + 1);
  else if (event.key === "ArrowUp") select(selected - 1);
  else if (event.key === "Enter") list.children[selected]?.querySelector("a")?.click();
  else return;
  event.preventDefault();
});
list.addEventListener("click", (event) => {
  if ((event.target as Element).closest("a")) dialog.close();
});
$(".search-open").addEventListener("click", open);
$("button", dialog).addEventListener("click", () => dialog.close());
dialog.addEventListener("click", (event) => event.target === dialog && dialog.close());
document.addEventListener("keydown", (event) => {
  const typing = (event.target as Element).closest?.("input, textarea");
  if ((event.key.toLowerCase() === "k" && (event.metaKey || event.ctrlKey)) || (event.key === "/" && !typing)) {
    event.preventDefault();
    open();
  }
});
