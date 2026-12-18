import { defineConfig } from "@playwright/test";
const baseURL = `http://127.0.0.1:${process.env.GRID_SITE_PREVIEW_PORT ?? 3100}`;
export default defineConfig({
  testDir: "./tests",
  outputDir: "../../.tools/site-test-results",
  workers: 2,
  timeout: 60000,
  webServer: {
    command: "node scripts/serve.mjs",
    url: baseURL,
    reuseExistingServer: false,
  },
  use: {
    baseURL,
    launchOptions: { executablePath: process.env.GRID_TEST_CHROMIUM },
  },
});
