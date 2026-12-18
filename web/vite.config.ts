import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

export default defineConfig({
  plugins: [react()],
  build: {
    // The Go package embeds this directory, so builds land where the binary reads them.
    outDir: "../internal/web/dist",
    emptyOutDir: true,
  },
  server: {
    proxy: {
      "/api": process.env.API_TARGET ?? "http://127.0.0.1:8080",
    },
  },
});
