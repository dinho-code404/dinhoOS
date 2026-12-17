import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// The development server proxies API and WebSocket traffic to dinhoos-core.
export default defineConfig({
  plugins: [react()],
  server: {
    host: "127.0.0.1",
    port: 5173,
    proxy: {
      "/api": { target: "http://127.0.0.1:8080", changeOrigin: false, ws: true },
      "/healthz": { target: "http://127.0.0.1:8080", changeOrigin: false },
    },
  },
  build: {
    outDir: "dist",
    sourcemap: false,
    target: "es2022",
  },
});
