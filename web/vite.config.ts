import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

// What nginx does in deploy/nginx/default.conf.
const waitingPage: Plugin = {
  name: "waiting-page",
  configureServer(server) {
    server.middlewares.use((req, _res, next) => {
      if (/^\/events\/[^/]+\/wait$/.test(req.url ?? "")) req.url = "/wait.html";
      next();
    });
  },
};

export default defineConfig({
  plugins: [react(), waitingPage],
  // Two pages, so that people in line don't load React and the seat map.
  build: { rolldownOptions: { input: ["index.html", "wait.html"] } },
  // `make web` uses the API that `make up` started.
  server: { proxy: { "/api": "http://localhost:8080" } },
});
