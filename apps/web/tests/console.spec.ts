import { expect, test, type Page } from "@playwright/test";

const api = "http://127.0.0.1:55052";
async function connect(page: Page, token: string) {
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByLabel("Operator token").fill(token);
  await page.getByRole("button", { name: "Connect", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "Controller · Connected" }),
  ).toBeVisible();
}

test("disconnected overview, mobile navigation and keyboard search", async ({
  page,
}) => {
  await page.route(api + "/**", (r) => r.abort());
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/");
  await expect(
    page.getByRole("heading", { name: "Cluster overview" }),
  ).toBeVisible();
  await expect(
    page.getByText("Controller unreachable", { exact: false }),
  ).toBeVisible();
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await page.getByRole("button", { name: "Toggle navigation" }).click();
  await page
    .getByRole("link", { name: "Network topology", exact: true })
    .click();
  await expect(
    page.getByRole("heading", { name: "Network topology", exact: true }),
  ).toBeVisible();
  await page.keyboard.press("Control+k");
  const search = page.getByRole("textbox", {
    name: "Search pages, workloads and workers",
  });
  await search.fill("benchmark");
  await search.press("Enter");
  await expect(page.getByRole("heading", { name: "Benchmarks" })).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Connect controller", exact: true }),
  ).toBeVisible();
});

test("token stays in memory and an invalid token shows the controller error", async ({
  page,
}) => {
  await page.route(api + "/**", async (route) => {
    const headers = {
      "Access-Control-Allow-Origin": "http://127.0.0.1:3000",
      "Access-Control-Allow-Headers": "Authorization",
    };
    if (route.request().method() === "OPTIONS")
      return route.fulfill({ status: 204, headers });
    if (route.request().url().endsWith("/jobs"))
      return route.fulfill({ headers, json: [] });
    if (route.request().url().endsWith("/events"))
      return route.fulfill({
        headers,
        contentType: "text/event-stream",
        body: "data: refresh\n\n",
      });
    if (route.request().headers().authorization !== "Bearer testing") {
      return route.fulfill({
        status: 401,
        headers,
        json: { error: { message: "invalid credentials" } },
      });
    }
    if (route.request().url().includes("/console/benchmarks")) {
      const run = { kind: "text.lines", signature: "same", partitions: 2, bytes: 120, seconds: 3, peak_workers: 1, retries: 0 };
      return route.fulfill({ headers, json: [
        { ...run, id: "baseline", workers: 1 },
        { ...run, id: "handoff", workers: 2, retries: 1 },
        { ...run, id: "serial", workers: 2 },
        { ...run, id: "parallel", workers: 2, peak_workers: 2 },
      ] });
    }
    return route.fulfill({
      headers,
      json: {
        id: "fixture",
        at: new Date().toISOString(),
        jobs: [],
        workers: [],
        queue: {},
        moves: [],
        throughput: 0,
      },
    });
  });
  await page.goto("/");
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByLabel("Operator token").fill("incorrect");
  await page.getByRole("button", { name: "Connect", exact: true }).click();
  await expect(page.getByRole("dialog").getByRole("alert")).toContainText(
    "Operator token rejected",
  );
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await connect(page, "testing");
  await expect(
    page.getByText("No workloads yet.", { exact: false }),
  ).toBeVisible();
  await page.getByRole("link", { name: "Benchmarks", exact: true }).click();
  const choices = page.getByLabel("Distributed run").locator("option");
  await expect(choices).toHaveCount(1);
  await expect(choices.first()).toHaveAttribute("value", "parallel");
  await page.reload();
  await expect(
    page.getByRole("button", { name: "Controller · Read only" }),
  ).toBeVisible();
  expect(
    await page.evaluate(() => [localStorage.length, sessionStorage.length]),
  ).toEqual([0, 0]);
});

test("CSV equality preserves matching rows across partitions and checkpoints", async ({
  page,
}) => {
  const token = process.env.GRID_TEST_WEB_TOKEN;
  test.skip(!token, "Requires a real controller and dataset worker");
  const header = "key,firstName";
  const rows = ["a,Imelda", "b,Other", "c,Imelda", "d,Imelda ", "e,Imelda"];
  await page.goto("/#create");
  await connect(page, token!);
  await page.getByLabel("Choose dataset files").setInputFiles({
    name: "csv-filter-regression.csv",
    mimeType: "text/csv",
    buffer: Buffer.from([header, ...rows, ""].join("\n")),
  });
  await page.getByLabel("Field", { exact: true }).fill("firstName");
  await page.getByLabel("Comparison").selectOption("eq");
  await page.getByLabel("Value", { exact: true }).fill("Imelda");
  await page.getByLabel("Records per partition").fill("2");
  await page.getByLabel("Checkpoint interval").fill("1");
  const submitted = page.waitForResponse(
    (response) =>
      response.request().method() === "POST" &&
      /\/v1\/datasets\/[^/]+\/jobs$/.test(response.url()),
  );
  await page.getByRole("button", { name: "Submit workload" }).click();
  const response = await submitted;
  expect(response.ok()).toBeTruthy();
  expect(response.request().postDataJSON().operation).toEqual({
    kind: "csv.filter",
    filter: { field: "firstName", compare: "eq", value: "Imelda" },
  });
  expect((await response.json()).partitions).toBe(3);
  const result = page.getByRole("button", { name: "Download result" });
  await expect(result).toBeVisible({ timeout: 30_000 });
  const downloading = page.waitForEvent("download");
  await result.click();
  const download = await downloading;
  const body: Buffer[] = [];
  for await (const chunk of await download.createReadStream())
    body.push(Buffer.from(chunk));
  expect(Buffer.concat(body).toString()).toBe(
    [header, ...rows.filter((row) => row.split(",")[1] === "Imelda"), ""].join("\n"),
  );
});

test("real controller upload, execution, download and monitoring", async ({
  page,
}) => {
  const token = process.env.GRID_TEST_WEB_TOKEN;
  test.skip(
    !token,
    "Run TestConsoleBrowser with PostgreSQL, S3 and a pinned worker image",
  );
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("pageerror", (e) => console.error(e.message));
  const eventResponse = page.waitForResponse(
    (response) =>
      response.url() === api + "/v1/console/events" &&
      response.request().method() === "GET",
  );
  await page.goto("/");
  await connect(page, token!);
  expect((await eventResponse).status()).toBe(200);
  await page
    .getByRole("link", { name: "Create workload", exact: true })
    .click();
  await page.getByLabel("Dataset type").selectOption("text");
  await page.getByLabel("Choose dataset files").setInputFiles({
    name: "console-acceptance.txt",
    mimeType: "text/plain",
    buffer: Buffer.from("alpha\nbeta\nalpha\n"),
  });
  await page
    .getByRole("combobox", { name: "Operation", exact: true })
    .selectOption("text.lines");
  await page.getByLabel("Checkpoint interval").fill("1");
  await page.getByLabel("Execution priority").fill("33");
  await page.getByRole("button", { name: "Submit workload" }).click();
  await expect(
    page.getByRole("heading", { name: "Workload details" }),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Download result" }),
  ).toBeVisible({ timeout: 25_000 });
  await page.getByRole("button", { name: "Execution logs" }).click();
  await expect(page.getByText("Success", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Checkpoint history" }).click();
  await expect(
    page.getByText("1 records · batch 1", { exact: false }),
  ).toBeVisible();
  const downloading = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download result" }).click();
  const download = await downloading;
  const body: Buffer[] = [];
  for await (const chunk of await download.createReadStream())
    body.push(Buffer.from(chunk));
  expect(Buffer.concat(body).toString().trim()).toBe("3");
  await page
    .getByRole("link", { name: "Network topology", exact: true })
    .click();
  await expect(page.getByRole("button", { name: /isolated/ })).toBeVisible();
  await page.getByRole("link", { name: "Workers", exact: true }).click();
  await expect(page.getByText("Connection history")).toBeVisible();
  await page.getByRole("button", { name: "Drain worker" }).click();
  await expect(
    page.getByRole("button", { name: "Resume admission" }),
  ).toBeVisible();
  await page
    .getByRole("link", { name: "Scheduler insights", exact: true })
    .click();
  await expect(page.getByRole("columnheader", { name: "Score", exact: true })).toBeVisible();
  await expect(page.getByRole("columnheader", { name: "Scored / eligible", exact: true })).toBeVisible();
  await page.getByRole("link", { name: "Benchmarks", exact: true }).click();
  await expect(page.getByRole("columnheader", { name: "Peak parallel" })).toBeVisible();
  await expect(page.getByRole("columnheader", { name: "Retries" })).toBeVisible();
  await expect(
    page.getByRole("columnheader", { name: "Throughput" }),
  ).toBeVisible();
  await expect(
    page.getByText("Run the same workload first", { exact: false }),
  ).toBeVisible();
  if (process.env.GRID_TEST_WEB_SCREENSHOT)
    await page.screenshot({ path: process.env.GRID_TEST_WEB_SCREENSHOT });
  expect(errors).toEqual([]);
});
