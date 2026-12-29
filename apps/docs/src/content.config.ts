import { defineCollection } from "astro:content";
import { glob } from "astro/loaders";
import { docs, pages } from "./nav";

export const collections = {
  docs: defineCollection({ loader: glob({ base: docs, pattern: pages.map((p) => `${p.file}.md`) }) }),
};
