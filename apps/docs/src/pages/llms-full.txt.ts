import type { APIRoute } from "astro";
import { getEntry } from "astro:content";
import { markdown } from "../links";
import { pages } from "../nav";

// All pages in one file, for AI agents.
export const GET: APIRoute = async () => {
  const texts = await Promise.all(pages.map(async (p) => markdown((await getEntry("docs", p.file))!.body!)));
  return new Response(texts.join("\n\n"));
};
