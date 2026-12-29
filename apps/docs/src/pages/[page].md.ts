import type { APIRoute } from "astro";
import { getEntry } from "astro:content";
import { markdown } from "../links";
import { pages } from "../nav";

// Each page as Markdown.
export const getStaticPaths = () => pages.map((p) => ({ params: { page: p.file } }));

export const GET: APIRoute = async ({ params }) => new Response(markdown((await getEntry("docs", params.page!))!.body!));
