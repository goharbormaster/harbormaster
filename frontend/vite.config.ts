/// <reference types="vitest/config" />
import path from "node:path";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// The React app builds into frontend/dist and is served by
// the Go binary at the root (the /v2/ URLs remain as aliases).
// Dev server proxies API calls to a local backend.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  base: "/",
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
    },
  },
  build: {
    outDir: "dist",
    // Keep false: dist/.gitkeep must survive builds so `go build`
    // embed succeeds on a fresh checkout before the first npm build.
    // Stale hashed assets in local dist/ are gitignored and harmless.
    emptyOutDir: false,
  },
  test: {
    environment: "jsdom",
    setupFiles: ["./src/test/setup.ts"],
  },
  server: {
    port: 5173,
    proxy: {
      "/api": "http://127.0.0.1:8080",
      // Legacy language packs are imported from /js/i18n/<dir>/index.js
      // at runtime (pluggable, server-discovered).
      "/js/i18n": "http://127.0.0.1:8080",
      "/healthz": "http://127.0.0.1:8080",
    },
  },
});
