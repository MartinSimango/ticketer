import { fileURLToPath, URL } from "node:url";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { defineConfig, type ProxyOptions } from "vite";

// The daemon to use. Point it at another one with TICKETER_API_URL.
const daemon = process.env.TICKETER_API_URL ?? "http://127.0.0.1:7331";

// The daemon only accepts requests addressed to it and sent by its own pages,
// so Host and Origin are rewritten. Only this server's own Origin is: another
// site's must reach the daemon as it is, to be refused.
const toDaemon: ProxyOptions = {
  target: daemon,
  changeOrigin: true,
  configure: (proxy) => {
    proxy.on("proxyReq", (proxyReq, req) => {
      if (req.headers.origin === `http://${req.headers.host}`) {
        proxyReq.setHeader("origin", new URL(daemon).origin);
      }
    });
  },
};

// What the daemon will send with the built files. Having it in `vite preview`
// too means the Playwright tests notice anything it would block.
const contentSecurityPolicy =
  "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
  "object-src 'none'; base-uri 'none'; frame-ancestors 'none'";

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) },
  },
  // One file is fine: it only ever comes from this machine.
  build: { chunkSizeWarningLimit: 1000 },
  server: {
    host: "127.0.0.1",
    port: 7332,
    strictPort: true,
    proxy: { "/api": toDaemon, "/health": toDaemon },
  },
  preview: {
    host: "127.0.0.1",
    port: 7332,
    strictPort: true,
    headers: { "Content-Security-Policy": contentSecurityPolicy },
  },
});
