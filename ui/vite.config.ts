import path from "node:path"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig } from "vitest/config"

// The Go server embeds ../web/dist, so build straight into it.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { "@": path.resolve(import.meta.dirname, "./src") } },
  build: { outDir: "../web/dist", emptyOutDir: true },
  test: { environment: "node", include: ["src/**/*.test.ts"] },
  server: { proxy: { "/api": "http://127.0.0.1:8090" } },
})
