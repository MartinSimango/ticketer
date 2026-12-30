import type { APIRoute } from "astro";
import { readFileSync } from "node:fs";

// The script of "curl ... | bash".
export const GET: APIRoute = () => new Response(readFileSync("../../install.sh"));
