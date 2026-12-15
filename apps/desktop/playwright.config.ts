import { defineConfig } from "@playwright/test";
export default defineConfig({
  testDir: "tests",
  workers: 1,
  outputDir: "../../.tools/desktop-results",
  webServer: {
    command: "vite preview --host 127.0.0.1 --port 4176 --strictPort",
    url: "http://127.0.0.1:4176",
    reuseExistingServer: false,
  },
  use: {
    baseURL: "http://127.0.0.1:4176",
    viewport: { width: 920, height: 750 },
    launchOptions: { executablePath: process.env.GRID_TEST_CHROMIUM },
  },
});
