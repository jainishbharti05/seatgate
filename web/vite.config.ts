import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

export default defineConfig({
  plugins: [react()],
  // `make web` uses the API that `make up` started.
  server: { proxy: { "/api": "http://localhost:8080" } },
});
