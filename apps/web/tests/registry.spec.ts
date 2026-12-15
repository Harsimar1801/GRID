import { expect, test } from "@playwright/test";

test("large worker registry", async ({ page }) => {
  const at = "2026-12-15T04:00:00Z";
  const workers = Array.from({ length: 1000 }, (_, i) => ({
    id: "worker-" + String(i).padStart(4, "0"),
    health: i % 10 === 0 ? "OFFLINE" : "ONLINE",
    health_reason: "registered",
    cpu_slots: 1,
    memory_mib: 128,
    registered_at: at,
    dataset_execution: true,
  }));
  const snapshot = { id: "profile", at, workers, jobs: [], moves: [], queue: {}, throughput: 0 };
  let overviewReads = 0;
  let readyAt = 0;
  let releaseBurst!: () => void;
  const burst = new Promise<void>((resolve) => { releaseBurst = resolve; });
  await page.route("http://127.0.0.1:55052/**", async (route) => {
    const headers = {
      "Access-Control-Allow-Origin": "http://127.0.0.1:3000",
      "Access-Control-Allow-Headers": "Authorization",
    };
    if (route.request().method() === "OPTIONS") return route.fulfill({ headers, status: 204 });
    const path = new URL(route.request().url()).pathname;
    if (path === "/jobs") return route.fulfill({ headers, json: [] });
    if (path === "/v1/cluster") return route.fulfill({ headers, json: { id: "profile", created_at: at } });
    if (path === "/v1/console/events") {
      await burst;
      return route.fulfill({
        headers,
        contentType: "text/event-stream",
        body: "data: refresh\n\n".repeat(100),
      });
    }
    if (path === "/v1/console/overview") {
      overviewReads++;
      readyAt = performance.now();
    }
    return route.fulfill({ headers, json: snapshot });
  });
  await page.goto("/#workers");
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByLabel("Operator token").fill("synthetic-fixture");
  await page.getByRole("button", { name: "Connect", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Registry (1000)" })).toBeVisible();
  const metrics = await page.evaluate(() => ({
    rows: document.querySelectorAll(".workerList > a").length,
    registryElements: document.querySelectorAll(".workerList *").length,
    documentElements: document.querySelectorAll("*").length,
  }));
  console.log("PERF_REGISTRY " + JSON.stringify({
    ...metrics,
    observeMs: +(performance.now() - readyAt).toFixed(1),
    overviewReads,
    responseBytes: Buffer.byteLength(JSON.stringify(snapshot)),
  }));

  expect(metrics.rows).toBe(24);
  expect(overviewReads).toBe(1);
  await page.getByRole("button", { name: "Next registry page" }).click();
  await expect(page.getByRole("link", { name: "worker-0024 ONLINE" })).toBeVisible();
  await page.getByRole("textbox", { name: "Filter workers" }).fill("worker-0999");
  await expect(page.locator(".workerList > a")).toHaveCount(1);
  await expect(page.getByRole("heading", { name: "worker-0999", exact: true })).toBeVisible();
  await page.getByRole("textbox", { name: "Filter workers" }).clear();
  await page.evaluate(() => { window.location.hash = "workers/worker-0999"; });
  await expect(page.getByRole("link", { name: "worker-0999 ONLINE" })).toHaveAttribute("aria-current", "true");
  workers[999].health = "OFFLINE";
  releaseBurst();
  await expect(page.getByRole("link", { name: "worker-0999 OFFLINE" })).toHaveAttribute("aria-current", "true");
  expect(overviewReads).toBe(2);
});
