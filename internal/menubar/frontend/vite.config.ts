import vue from "@vitejs/plugin-vue";
import { defineConfig } from "vite";

export default defineConfig({
  plugins: [vue()],
  build: {
    outDir: "dist",
    // dist keeps the tracked placeholder.html and .gitignore.
    emptyOutDir: false,
    // No inline scripts or data: URIs: the page's CSP is default-src 'self'.
    modulePreload: false,
    assetsInlineLimit: 0,
  },
});
