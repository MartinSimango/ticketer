import type { APIRoute } from "astro";
import { groups, pages } from "../nav";

// A list of the pages for AI agents; see https://llmstxt.org.
export const GET: APIRoute = ({ site }) => {
  const at = (file: string) => new URL(`${import.meta.env.BASE_URL.replace(/\/$/, "")}/${file}`, site);
  const lists = groups.map((g) => `## ${g.title ?? "Start"}\n\n${g.pages.map((p) => `- [${p.title}](${at(`${p.file}.md`)}): ${p.description}`).join("\n")}`);
  return new Response(`# Ticketer\n\n> ${pages[0].description}\n\nAll pages in one file: ${at("llms-full.txt")}\n\n${lists.join("\n\n")}\n`);
};
