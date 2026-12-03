import { defineConfig, loadEnv } from "vite";
import react from "@vitejs/plugin-react";

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, ".", "VITE_");
  return {
    // Relative URLs resolve below the secret /p-<48 hex>/ panel prefix.
    base: env.VITE_BASE_PATH || "./",
    plugins: [react()],
    server: { host: "127.0.0.1" },
    build: { outDir: "../panel/web/dist", emptyOutDir: true },
  };
});
