import { existsSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { base, docs, pages, repository, url } from "./nav";

// The Markdown in docs/ has links that work on GitHub. onSite gives the same for
// a page of the site.
export function onSite(link: string): string {
  if (/^([a-z]+:|#|\/)/.test(link)) return link;
  const [path, section] = link.split("#");
  const page = pages.find((p) => `${p.file}.md` === path);
  if (page) return url(page) + (section ? `#${section}` : "");
  if (path.startsWith("images/")) return `${base}/${path}`;
  return onGitHub(link);
}

// onGitHub is for what isn't on the site.
export function onGitHub(link: string): string {
  const [path] = link.split("#");
  const file = join(docs, path);
  if (!existsSync(file)) throw new Error(`docs/ has a link to ${link}, which isn't there`);
  const kind = statSync(file).isDirectory() ? "tree" : "blob";
  return `${repository}/${kind}/main/${join("docs", link)}`;
}

// size keeps an image's place on the page until it is there.
function size(image: string): string {
  if (!image.endsWith(".svg")) return 'width="1520" height="720"'; // the screenshots
  const found = readFileSync(join(docs, image), "utf8").match(/<svg [^>]*?(width="\d+" height="\d+")/);
  if (!found) throw new Error(`docs/${image} doesn't say how large it is`);
  return found[1];
}

const copy = `<button type="button" class="copy" aria-label="Copy" data-pagefind-ignore><svg viewBox="0 0 16 16" aria-hidden="true"><rect x="5.75" y="5.75" width="7.5" height="7.5" rx="1.75"/><path d="M10.25 3.75v-.25a1.75 1.75 0 0 0-1.75-1.75h-5A1.75 1.75 0 0 0 1.75 3.5v5c0 .97.78 1.75 1.75 1.75h.25"/></svg><svg viewBox="0 0 16 16" aria-hidden="true" class="done"><path d="m3 8.5 3.25 3.25L13 5"/></svg></button>`;
const anchor = `<svg viewBox="0 0 16 16" aria-hidden="true"><path d="m6.5 9.5 3-3M7.25 4.5 8.5 3.25a3 3 0 0 1 4.25 4.25L11.5 8.75M8.75 11.5 7.5 12.75A3 3 0 0 1 3.25 8.5L4.5 7.25"/></svg>`;

// article is the HTML that Astro made of a file, with what this site adds.
export function article(html: string, group?: string, fold?: true): string {
  const text = html
    .replace("<h1 ", group ? `<h1 data-group="${group}" ` : "<h1 ")
    .replace(/<img __ASTRO_IMAGE_="([^"]*)"[^>]*>/g, (_, json: string) => {
      const { src, alt } = JSON.parse(json.replaceAll("&#x22;", '"').replaceAll("&quot;", '"').replaceAll("&#x27;", "'"));
      const link = src.replace(/^\.\//, "");
      const image = `<img src="${onSite(link)}" alt="${alt}" class="screenshot" ${size(link)}>`;
      // A diagram opens by itself, to read it on a phone.
      return link.endsWith(".svg") ? `<a href="${link}">${image}</a>` : image;
    })
    .replace(/(<a [^>]*?href=")([^"]*)"/g, (_, start: string, link: string) => `${start}${onSite(link)}"`)
    // The page has the address of the site, for GitHub. Show the files of this build.
    .replaceAll('src="https://martinsimango.github.io/ticketer/', `src="${base}/`)
    .replace(/ \((CLI only)\)(?=<\/h2>)/g, ' <span class="tag">$1</span>')
    .replace(/<table>/g, '<div class="table-panel"><table>')
    .replace(/<\/table>/g, "</table></div>")
    .replace(/<pre /g, '<div class="code-block"><pre ')
    .replace(/<\/pre>/g, `</pre>${copy}</div>`)
    .replace(/<(h[23]) id="([^"]+)">(.*?)<\/\1>/gs, (_, h, id, text) => `<${h} id="${id}">${text}<a class="heading-link" href="#${id}" aria-label="Link to this section" data-pagefind-ignore>${anchor}</a></${h}>`);
  return fold ? folded(text) : text;
}

const chevron = `<svg viewBox="0 0 16 16" aria-hidden="true"><path d="m6 3.5 4.5 4.5L6 12.5"/></svg>`;

// folded puts each h3 with its text in a <details>, and marks the command in it.
function folded(html: string): string {
  return html.replace(/(<h3 .*?<\/h3>)(.*?)(?=<h[23] |$)/gs, (_, heading: string, text: string) => {
    const command = heading.replace(/(<code>ticketer )([a-z]+(?: [a-z]+)*)/, '$1<span class="command">$2</span>');
    return `<details><summary>${chevron}${command}</summary>${text}</details>`;
  });
}

// markdown is a file for other programs to read, next to the page.
export function markdown(text: string): string {
  return text.replace(/\]\(([^)\s]+)\)/g, (all, link: string) => {
    const [path] = link.split("#");
    const here = /^([a-z]+:|#)/.test(link) || path.startsWith("images/") || pages.some((p) => `${p.file}.md` === path);
    return here ? all : `](${onGitHub(link)})`;
  });
}
