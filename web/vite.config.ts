import { rmSync } from "node:fs";
import { resolve } from "node:path";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

// The Go binary embeds this folder, and it holds a placeholder.txt that must stay.
const outDir = resolve(import.meta.dirname, "../internal/web/dist");

// emptyOutDir would delete placeholder.txt, so only the hashed assets of the last build go.
const clearOldAssets: Plugin = {
  name: "hangar-clear-old-assets",
  apply: "build",
  buildStart() {
    rmSync(resolve(outDir, "assets"), { recursive: true, force: true });
  },
};

export default defineConfig({
  base: "./",
  plugins: [react(), tailwindcss(), clearOldAssets],
  build: { outDir, emptyOutDir: false },
  server: { host: "127.0.0.1" },
});
