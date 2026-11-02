import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// In dev, Vite serves the dashboard and proxies API calls to `ras server`.
export default defineConfig({
  plugins: [react()],
  build: { outDir: "dist", emptyOutDir: true },
  server: {
    proxy: {
      "/api": "http://localhost:8080",
      "/healthz": "http://localhost:8080",
    },
  },
});
