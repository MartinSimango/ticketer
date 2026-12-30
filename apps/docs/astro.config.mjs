import { defineConfig } from "astro/config";

export default defineConfig({
  site: "https://martinsimango.github.io",
  base: "/ticketer",
  // installation.html, which GitHub Pages serves as /ticketer/installation.
  build: { format: "file" },
  trailingSlash: "never",
  redirects: { "/mac-app": "/ticketer/installation" }, // it was a page of its own
  publicDir: "../web/public", // the logo and icon, which the web UI has too
  // The colours are in src/style.css.
  markdown: { shikiConfig: { theme: "css-variables" } },
});
