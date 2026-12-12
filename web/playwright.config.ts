import { defineConfig, devices } from "@playwright/test";
import { adminState } from "./e2e/admin";

// Smoke tests against the real binary: `just e2e` builds the SPA and
// bin/gumption first, and Playwright starts e2e/serve.sh here, which runs
// `gumption serve` on fresh PostgreSQL and ClickHouse containers (Docker).
// The `setup` project signs up the install's first user once and saves the
// session; the browser projects start logged in as that user.
const port = process.env.GUMPTION_E2E_PORT ?? "18080";
const baseURL = `http://127.0.0.1:${port}`;
const executablePath = process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE;

export default defineConfig({
  testDir: "e2e",
  forbidOnly: true,
  retries: 0,
  reporter: "list",
  use: {
    baseURL,
    trace: "off",
    ...(executablePath === undefined ? {} : { launchOptions: { executablePath } }),
  },
  projects: [
    { name: "setup", testMatch: /signup\.setup\.ts/, use: { ...devices["Desktop Chrome"] } },
    {
      name: "chromium",
      dependencies: ["setup"],
      use: { ...devices["Desktop Chrome"], storageState: adminState },
    },
    {
      name: "chromium-dark",
      dependencies: ["setup"],
      use: { ...devices["Desktop Chrome"], colorScheme: "dark", storageState: adminState },
    },
  ],
  webServer: {
    command: `e2e/serve.sh ${port}`,
    url: `${baseURL}/healthz`,
    reuseExistingServer: false,
    // Pulling and starting the database containers can take a while.
    timeout: 180_000,
    gracefulShutdown: { signal: "SIGTERM", timeout: 15_000 },
  },
});
