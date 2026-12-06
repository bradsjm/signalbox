import tailwindcss from "@tailwindcss/vite";
import { tanstackRouter } from "@tanstack/router-plugin/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

/** Vite and Vitest configuration for the Signalbox web app. */
export default defineConfig({
  /** Plugins run in this order: the router plugin must come before the React plugin. */
  plugins: [
    tanstackRouter({ target: "react", autoCodeSplitting: true }),
    react(),
    /** Tailwind optimization is off because it would rewrite `light-dark()` for old browsers; Vite minifies instead. */
    tailwindcss({ optimize: false }),
  ],
  /** Module resolution options. */
  resolve: {
    /** Alias maps the `@` import prefix to the `src` directory. */
    alias: { "@": new URL("./src", import.meta.url).pathname },
  },
  /** Production build options. */
  build: {
    /** Output directory that `web/embed.go` embeds into the Go binary. */
    outDir: "dist/app",
    /** Keeps `light-dark()` in the built CSS, which every supported browser understands. */
    cssTarget: "esnext",
  },
  /** Dev server options. */
  server: {
    /** Proxy sends API and MCP requests from the dev server to the local gateway. */
    proxy: {
      "/api": "http://localhost:8080",
      "/mcp": "http://localhost:8080",
    },
  },
  /** Vitest options. */
  test: {
    /** Tests run in Node because they cover plain logic and use a fake `fetch`. */
    environment: "node",
    /** Test files that Vitest runs. */
    include: ["src/**/*.test.ts"],
  },
});
