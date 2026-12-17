import { expect, test } from "@playwright/test";

test("runtime log resumes with the task cursor and renders output as text", async ({
  page,
}) => {
  const job = "00000000-0000-0000-0000-000000000123";
  const task = "00000000-0000-0000-0000-000000000456";
  const cursors: string[] = [];
  const headers = {
    "Access-Control-Allow-Origin": "http://127.0.0.1:3000",
    "Access-Control-Allow-Headers": "Authorization, Last-Event-ID",
  };
  await page.route("http://127.0.0.1:55052/**", async (route) => {
    const req = route.request(),
      url = new URL(req.url());
    if (req.method() === "OPTIONS")
      return route.fulfill({ status: 204, headers });
    if (url.pathname === "/jobs") return route.fulfill({ headers, json: [] });
    if (req.headers().authorization !== "Bearer testing")
      return route.fulfill({ status: 401, headers });
    if (url.pathname === "/v1/jobs/" + job + "/tasks/" + task + "/events") {
      cursors.push(req.headers()["last-event-id"]);
      const first =
        "id: 1\nevent: execution\ndata: " +
        JSON.stringify({
          seq: 1,
          attempt: 1,
          stage: "compile",
          kind: "stderr",
          text: "<b>diagnostic</b>",
        }) +
        "\n\n";
      const last =
        'id: 2\nevent: execution\ndata: {"seq":2,"kind":"exit","exit_code":2,"stage":"compile","attempt":1}\n\nid: 2\nevent: end\ndata: {"state":"completed"}\n\n';
      return route.fulfill({
        headers,
        contentType: "text/event-stream",
        body: first + (cursors.length > 1 ? last : ""),
      });
    }
    if (url.pathname.endsWith("/events"))
      return route.fulfill({
        headers,
        contentType: "text/event-stream",
        body: "data: refresh\n\n",
      });
    const overview = {
      id: "fixture",
      at: new Date().toISOString(),
      jobs: [
        {
          id: job,
          kind: "grid.java.v1",
          state: "running",
          partitions: 1,
          completed: 0,
          min_cpu: 50,
          min_ram_mib: 256,
          priority: 0,
        },
      ],
      workers: [],
      queue: {},
      moves: [],
      throughput: 0,
    };
    const json = url.pathname.endsWith("/tasks")
      ? [{ id: task, state: "running", attempts: 1 }]
      : url.pathname.endsWith("/activity")
        ? { attempts: [], recovery: [], checkpoints: [] }
        : url.pathname.endsWith("/eta")
          ? { reason: "waiting", confidence: "unavailable" }
          : overview;
    return route.fulfill({ headers, json });
  });
  await page.goto("/#workloads/" + job);
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByLabel("Operator token").fill("testing");
  await page.getByRole("button", { name: "Connect", exact: true }).click();
  await page.getByRole("button", { name: "Execution logs" }).click();
  await expect(page.getByText("Exit code 2")).toBeVisible();
  await expect(page.getByText("<b>diagnostic</b>")).toHaveCount(1);
  await expect(page.getByText("Closed · Completed")).toBeVisible();
  expect(cursors).toEqual(["0", "1"]);
});
