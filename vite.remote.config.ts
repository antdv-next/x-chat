import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
import UnoCSS from "unocss/vite";
import { writeFileSync } from "node:fs";
import { resolve } from "node:path";

const outDir = resolve(__dirname, "internal/remotedist/dist");

export default defineConfig({
  root: "remote-web",
  base: "./",
  plugins: [
    UnoCSS(),
    vue(),
    {
      // go:embed needs the directory to exist even before the first build.
      name: "keep-remote-dist",
      closeBundle() {
        writeFileSync(resolve(outDir, ".gitkeep"), "");
      },
    },
  ],
  server: {
    port: 5184,
    strictPort: true,
    host: "0.0.0.0",
  },
  build: {
    outDir,
    emptyOutDir: true,
    target: "es2022",
  },
});
