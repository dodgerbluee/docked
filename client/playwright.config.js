import { tmpdir } from "node:os";
import { join } from "node:path";
import { defineConfig, devices } from "@playwright/test";

// The real server with the built web app and a new, empty database.
// `npm run build` first, then `npx playwright test`.
const port = process.env.E2E_PORT || "4317";
const data = (process.env.E2E_DATA ||= join(tmpdir(), `docked-e2e-${Date.now()}`));

export default defineConfig({
  testDir: "./e2e",
  timeout: 30_000,
  workers: 2,
  forbidOnly: Boolean(process.env.CI),
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? [["list"], ["html", { open: "never" }]] : "list",
  outputDir: "./test-results",
  use: { baseURL: `http://127.0.0.1:${port}`, trace: "on-first-retry" },
  projects: [
    { name: "account", testMatch: "account.setup.js" },
    {
      name: "desktop",
      use: { ...devices["Desktop Chrome"], storageState: join(data, "session.json") },
      dependencies: ["account"],
    },
    {
      name: "phone",
      use: {
        ...devices["Pixel 7"],
        viewport: { width: 390, height: 844 },
        storageState: join(data, "session.json"),
      },
      dependencies: ["account"],
    },
  ],
  webServer: {
    command: 'mkdir -p "$DATA_DIR" && cd ../backend && exec go run ./cmd/api',
    url: `http://127.0.0.1:${port}/healthz`,
    timeout: 180_000,
    env: {
      ADDR: `127.0.0.1:${port}`,
      DATA_DIR: data,
      LOGS_DIR: join(data, "logs"),
      STATIC_DIR: join(import.meta.dirname, "build"),
      EDGE_SERVE: "true",
      NODE_ENV: "production",
    },
  },
});
