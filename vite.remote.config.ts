import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
import UnoCSS from "unocss/vite";
import { resolve } from "node:path";

export default defineConfig({
  root: "remote-web",
  base: "./",
  plugins: [UnoCSS(), vue()],
  server: {
    port: 5184,
    strictPort: true,
    host: "0.0.0.0",
  },
  build: {
    outDir: resolve(__dirname, "dist-remote"),
    emptyOutDir: true,
    target: "es2022",
  },
});
