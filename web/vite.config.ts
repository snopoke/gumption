import { mkdirSync, writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vitest/config";

const outDir = fileURLToPath(new URL("./dist", import.meta.url));

// web/dist is embedded in the binary (web/embed.go, `//go:embed all:dist`).
// go:embed fails on a directory with no files, so dist/.gitkeep is committed
// and Go builds without the SPA. Vite empties dist before each build; this
// puts the placeholder back so a build never shows up in `git status`.
function keepDistPlaceholder(): Plugin {
  return {
    name: "gumption-keep-dist-placeholder",
    apply: "build",
    closeBundle() {
      mkdirSync(outDir, { recursive: true });
      writeFileSync(`${outDir}/.gitkeep`, "");
    },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss(), keepDistPlaceholder()],
  resolve: {
    alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) },
  },
  build: {
    outDir,
    emptyOutDir: true,
    // Code-split per route; assets get content hashes so the server can
    // cache them forever (web/embed.go).
    assetsDir: "assets",
  },
  server: {
    // `npm run dev` proxies the API to a local `gumption serve`.
    proxy: {
      "/api": "http://localhost:8080",
      "/healthz": "http://localhost:8080",
      "/readyz": "http://localhost:8080",
    },
  },
  test: {
    environment: "jsdom",
    include: ["src/**/*.test.{ts,tsx}"],
    restoreMocks: true,
  },
});
