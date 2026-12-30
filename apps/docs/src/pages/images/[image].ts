import type { APIRoute } from "astro";
import { readdirSync, readFileSync } from "node:fs";
import { extname } from "node:path";
import { docs } from "../../nav";

const types: Record<string, string> = { ".webp": "image/webp", ".svg": "image/svg+xml" };

export const getStaticPaths = () => readdirSync(`${docs}/images`).filter((f) => extname(f) in types).map((image) => ({ params: { image } }));

export const GET: APIRoute = ({ params }) => new Response(readFileSync(`${docs}/images/${params.image}`), { headers: { "Content-Type": types[extname(params.image!)] } });
