import { defineConfig } from "vite";

export default defineConfig({
  build: {
    lib: {
      entry: "src/index.ts",
      name: "LsdcCaptcha",
      fileName: "lsdc-captcha",
      formats: ["es", "umd"],
    },
    outDir: "dist",
    emptyOutDir: true,
  },
});
