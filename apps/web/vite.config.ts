import { fileURLToPath, URL } from "node:url";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { defineConfig, type ProxyOptions } from "vite";
import securityHeaders from "./security-headers.json" with { type: "json" };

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
    // Vite leaves the browser waiting when the daemon dies in the middle of an
    // answer. The event stream has to notice.
    proxy.on("proxyRes", (proxyRes, _req, res) => {
      proxyRes.on("close", () => {
        if (!proxyRes.complete) res.destroy();
      });
    });
  },
};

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
    headers: securityHeaders, // the daemon sends the same ones
  },
});
