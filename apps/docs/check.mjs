// Checks the finished site in dist: every link to one of its pages, sections or
// files must work. src/links.ts has checked those to files on GitHub.
import { existsSync, globSync, readFileSync } from "node:fs";
import { join } from "node:path";

const base = "/ticketer";
const dist = new URL("dist", import.meta.url).pathname;
const text = (s) => s.replaceAll("&amp;", "&").replaceAll("&#38;", "&");
const pages = new Map(); // the ids in each, by path
for (const file of globSync("**/*.html", { cwd: dist })) {
  const html = readFileSync(join(dist, file), "utf8");
  const ids = new Set([...html.matchAll(/\sid="([^"]*)"/g)].map((m) => m[1]));
  pages.set(`${base}/${file.replace(/(^index)?\.html$/, "")}`, { html, ids });
}

const problems = [];
let links = 0;
for (const [path, { html }] of pages) {
  for (const [, raw] of html.matchAll(/\s(?:href|src)="([^"]*)"/g)) {
    if (/^(https?:|data:)/.test(raw)) {
      if (!raw.startsWith("https://martinsimango.github.io/")) continue;
    }
    links++;
    const url = new URL(text(raw), `https://martinsimango.github.io${path}`);
    const target = pages.get(url.pathname);
    if (!target && !(url.pathname.startsWith(`${base}/`) && existsSync(join(dist, url.pathname.slice(base.length))))) {
      problems.push(`${path}: ${raw} isn't there`);
    } else if (target && url.hash && !target.ids.has(decodeURIComponent(url.hash.slice(1)))) {
      problems.push(`${path}: ${raw} has no such section`);
    }
  }
  if (html.includes("__ASTRO_IMAGE_")) problems.push(`${path}: an image is missing`);
}
if (pages.size < 10 || links < 100) problems.push(`found only ${pages.size} pages and ${links} links`);
if (problems.length > 0) {
  console.error(problems.join("\n"));
  process.exit(1);
}
console.log(`${pages.size} pages, ${links} links: all work`);
