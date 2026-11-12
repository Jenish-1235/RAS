import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// The screen is built into the folder RAS keeps in its binary and serves
// under /ui/. Nothing is inlined, so the page can run under a policy that
// allows only RAS's own files.
export default defineConfig({
  base: "/ui/",
  plugins: [react(), tailwindcss()],
  build: { outDir: "../internal/ui/app", emptyOutDir: true, assetsInlineLimit: 0, modulePreload: { polyfill: false }, chunkSizeWarningLimit: 900 },
  server: { proxy: { "/api": { target: process.env.RAS_URL || "http://127.0.0.1:7300", changeOrigin: true } } },
});
