import type { APIRoute } from "astro";
import { readdirSync, readFileSync } from "node:fs";
import { docs } from "../../nav";

export const getStaticPaths = () => readdirSync(`${docs}/images`).filter((f) => f.endsWith(".webp")).map((image) => ({ params: { image } }));

export const GET: APIRoute = ({ params }) => new Response(readFileSync(`${docs}/images/${params.image}`), { headers: { "Content-Type": "image/webp" } });
