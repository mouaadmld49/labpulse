import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

export default defineConfig({
  plugins: [react(), tailwindcss()],
  // Inlined files would need a weaker Content-Security-Policy.
  build: { assetsInlineLimit: 0 },
  server: {
    // `make dev` must be running: the pages come from Vite, the API from Caddy.
    proxy: {
      "/api": { target: process.env.LABPULSE_URL ?? "https://localhost:8443", secure: false },
    },
  },
  test: { environment: "jsdom", include: ["src/**/*.test.{ts,tsx}"] },
});
