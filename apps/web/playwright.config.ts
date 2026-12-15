import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: "./tests",
  timeout: 45_000,
  workers: 1,
  outputDir: "../../.tools/web-test-results",
  webServer: {
    command: "node serve.mjs",
    url: "http://127.0.0.1:3000",
    reuseExistingServer: false,
  },
  use: {
    baseURL: "http://127.0.0.1:3000",
    viewport: { width: 1440, height: 900 },
    launchOptions: { executablePath: process.env.GRID_TEST_CHROMIUM },
  },
});
