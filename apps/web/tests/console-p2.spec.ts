import { expect, test, type Page, type Route } from "@playwright/test";
import { createHash } from "node:crypto";

const job = "00000000-0000-0000-0000-000000000112",
  task = "00000000-0000-0000-0000-000000000113";
const sha = "a".repeat(64),
  bundle = "b".repeat(64),
  input = "c".repeat(64);
const headers = {
  "Access-Control-Allow-Origin": "http://127.0.0.1:3000",
  "Access-Control-Allow-Headers":
    "Authorization, Content-Type, Idempotency-Key, Last-Event-ID",
  "Access-Control-Expose-Headers": "X-Checksum-SHA256",
};
const events = "/v1/jobs/" + job + "/tasks/" + task + "/events";
const files = "/v1/jobs/" + job + "/tasks/" + task + "/artifacts";
const approval = {
  runtime: "grid.python.v1",
  image: "sha256:" + sha,
  project_sha256: sha,
  package_sha256: bundle,
  input_sha256: input,
  python_version: "3.13",
  cpu_percent: 50,
  ram_mib: 256,
  timeout_seconds: 60,
};
async function fixture(
  page: Page,
  hash: string,
  handle: (path: string, r: Route) => Promise<void> | undefined,
  state = "running",
) {
  await page.route("http://127.0.0.1:55052/**", async (r) => {
    const req = r.request(),
      path = new URL(req.url()).pathname;
    if (req.method() === "OPTIONS") return r.fulfill({ status: 204, headers });
    if (path === "/jobs") return r.fulfill({ headers, json: [] });
    if (req.headers().authorization !== "Bearer operator-test")
      return r.fulfill({ headers, status: 401 });
    const handled = handle(path, r);
    if (handled) return handled;
    if (path.endsWith("/events"))
      return r.fulfill({
        headers,
        contentType: "text/event-stream",
        body: "data: refresh\n\n",
      });
    const routes: Record<string, unknown> = {
      "/v1/cluster": { id: "fixture" },
      "/v1/console/overview": {
        id: "fixture",
        jobs: [
          {
            id: job,
            kind: approval.runtime,
            state,
            partitions: 1,
            completed: state === "succeeded" ? 1 : 0,
            min_cpu: 50,
            min_ram_mib: 256,
          },
        ],
        workers: [{ id: "worker-one", health: "ONLINE" }],
        queue: {},
        moves: [],
      },
      "/v1/workload-adapters": {
        specification_version: 1,
        categories: ["dataset", "python", "java"],
        adapters: [
          {
            adapter: { name: "grid.cpu", version: 1 },
            category: "dataset",
            enabled: true,
          },
          {
            adapter: { name: "grid.python", version: 1 },
            category: "python",
            environment: "linux-container",
            enabled: true,
            input_kind: "dataset",
            output_kind: "job-artifact",
          },
          {
            adapter: { name: "grid.java", version: 1 },
            category: "java",
            enabled: false,
          },
        ],
      },
      "/v1/runtimes": [
        approval,
        { runtime: "grid.cpu.v1", project_sha256: sha },
      ],
      "/v1/runtime-profiles": [{ kind: "python", image_id: approval.image }],
      "/v1/workers/worker-one/runtimes": {
        profiles: [],
        fresh: false,
        observed_at: "2026-12-12T10:00:00Z",
      },
      "/v1/datasets": {
        datasets: [
          { id: job, name: "input.csv", format: "csv", size_bytes: 18 },
        ],
      },
      ["/v1/datasets/" + job]: { files: [{ sha256: input }], size_bytes: 18 },
      ["/v1/jobs/" + job + "/tasks"]: [
        { id: task, state: "running", attempts: 1 },
      ],
      ["/v1/jobs/" + job + "/eta"]: {
        confidence: "medium",
        remaining_seconds: 91,
      },
      "/v1/console/activity": {
        attempts: [],
        checkpoints: [],
        recovery: [
          {
            event: "retry_queued",
            task_id: task,
            worker_id: "worker-one",
            ordinal: 1,
          },
        ],
      },
    };
    if (!(path in routes)) return r.fulfill({ status: 404, headers });
    return r.fulfill({ json: routes[path], headers });
  });
  await page.goto("/#" + hash);
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByLabel("Operator token").fill("operator-test");
  await page.getByRole("button", { name: "Connect", exact: true }).click();
}

test("studio checks package, entry point and approval and reuses the submission key", async ({
  page,
}) => {
  const keys: string[] = [];
  let uploads = 0;
  await fixture(page, "studio", (path, r) => {
    if (path === "/v1/project-packages") {
      expect(r.request().headers()["content-type"]).toBe("application/zip");
      return r.fulfill({
        headers,
        status: 201,
        json: {
          status: "validated",
          size_bytes: 30,
          sha256: ++uploads === 1 ? input : bundle,
          manifest: { runtime: "python", entry_point: "main.py" },
        },
      });
    }
    if (path === "/v1/workloads/specifications") {
      keys.push(r.request().headers()["idempotency-key"]);
      expect(r.request().postDataJSON()).toEqual({
        version: 1,
        category: "python",
        runtime: {
          adapter: { name: "grid.python", version: 1 },
          project_sha256: sha,
          compatibility: { environment: "linux-container" },
        },
        inputs: [{ kind: "dataset", ref: job }],
        outputs: [{ kind: "job-artifact" }],
        priority: 7,
        retry: { max_attempts: 1 },
        permissions: { host_filesystem: false, network: false },
      });
      return keys.length === 1
        ? r.abort()
        : r.fulfill({ headers, status: 201, json: { job_id: job } });
    }
  });
  const submit = page.getByRole("button", { name: "Submit workload" });
  await page.getByLabel("Workload category").selectOption("java");
  await expect(submit).toBeDisabled();
  await page.getByLabel("Workload category").selectOption("python");
  await page.getByLabel("Input dataset").selectOption(job);
  const upload = () =>
    page.getByLabel("Upload project ZIP").setInputFiles({
      name: "project.zip",
      mimeType: "application/zip",
      buffer: Buffer.from("fixture"),
    });
  await upload();
  await expect(
    page.getByText("Upload does not match", { exact: false }),
  ).toBeVisible();
  await expect(submit).toBeDisabled();
  await upload();
  await expect(submit).toBeEnabled();
  await page.getByLabel("Entry point").fill("other.py");
  await expect(submit).toBeDisabled();
  await page.getByLabel("Entry point").fill("main.py");
  await page.getByLabel("Priority (0–100)").fill("7");
  await page.setViewportSize({ width: 390, height: 844 });
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await submit.click();
  await expect(page.locator("main").getByRole("alert")).toContainText(
    "unreachable",
  );
  await submit.click();
  await expect(page).toHaveURL(/\/monitor$/);
  expect(keys[0]).toBeTruthy();
  expect(keys).toEqual([keys[0], keys[0]]);
});

test("approved video can request adaptive distributed execution", async ({
  page,
}) => {
  const video = {
    ...approval,
    runtime: "grid.video.v1",
    ffmpeg_version: "5.1.9",
    distributed: true,
    operation: { kind: "resize" },
  };
  let submitted = false;
  await fixture(page, "studio", (path, r) => {
    if (path === "/v1/workload-adapters")
      return r.fulfill({
        headers,
        json: {
          specification_version: 1,
          categories: ["video"],
          adapters: [
            {
              adapter: { name: "grid.video", version: 1 },
              category: "video",
              enabled: true,
              environment: "linux-container",
              input_kind: "video-sha256",
              output_kind: "job-artifact",
            },
          ],
        },
      });
    if (path === "/v1/runtimes") return r.fulfill({ headers, json: [video] });
    if (path === "/v1/media")
      return r.fulfill({
        headers,
        status: 201,
        json: {
          sha256: input,
          size_bytes: 127077,
          status: "stored_for_isolated_validation",
          metadata: {
            video_codec: "h264",
            audio_codec: "aac",
            width: 320,
            height: 180,
            frames: 36,
          },
        },
      });
    if (path === "/v1/workloads/specifications") {
      expect(new URL(r.request().url()).searchParams.get("execution")).toBe(
        "auto",
      );
      expect(r.request().postDataJSON().retry).toEqual({
        max_attempts: 3,
        side_effect_free: true,
      });
      submitted = true;
      return r.fulfill({ headers, status: 201, json: { job_id: job } });
    }
  });
  await page.getByLabel("Upload approved MP4").setInputFiles({
    name: "preview.mp4",
    mimeType: "video/mp4",
    buffer: Buffer.from("mock media upload"),
  });
  await expect(page.getByText(/36 frames/)).toBeVisible();
  await page.getByLabel("Distribute video when suitable").check();
  await page.getByRole("button", { name: "Submit workload" }).click();
  await expect(page).toHaveURL(/\/monitor$/);
  expect(submitted).toBe(true);
});

test("signed CSV keeps the approved operation and selected resource floors", async ({
  page,
}) => {
  let request;
  await fixture(page, "studio", (path, r) => {
    if (path === "/v1/workloads") {
      request = r.request().postDataJSON();
      return r.fulfill({ headers, status: 201, json: { job_id: job } });
    }
  });
  await page.getByLabel("Workload category").selectOption("dataset");
  await page
    .getByRole("combobox", { name: "Runtime", exact: true })
    .selectOption("grid.cpu.v1");
  await expect(page.getByLabel("Dataset type")).toBeDisabled();
  await page.getByRole("button", { name: "Existing" }).click();
  await page
    .getByRole("combobox", { name: "Managed dataset" })
    .selectOption(job);
  await page.getByLabel("Minimum available CPU").selectOption("50");
  await page.getByLabel("Minimum available RAM").selectOption("512");
  await page.getByRole("button", { name: "Submit workload" }).click();
  await expect
    .poll(() => request)
    .toEqual({
      runtime: "grid.cpu.v1",
      project_sha256: sha,
      dataset_id: job,
      policy: { priority: 0, min_cpu: 50, min_ram_mib: 512 },
    });
});

test("registry separates expired inventory from prepared images", async ({
  page,
}) => {
  await fixture(page, "runtimes", () => undefined);
  await expect(page.getByText("Expired", { exact: true })).toBeVisible();
  await expect(page.getByText("Profile matches")).toHaveCount(0);
  await page.getByLabel("Find worker").fill("not-here");
  await expect(page.getByText("No matching workers.")).toBeVisible();
});

test("execution monitor shows stage, samples, ETA, recovery and confirmed cancellation", async ({
  page,
}) => {
  let cancelled = false;
  await fixture(page, "workloads/" + job + "/monitor", (path, r) => {
    if (path === events) {
      const body =
        [
          { kind: "stderr", stage: "compile", text: "warning" },
          {
            kind: "usage",
            stage: "run",
            memory_bytes: 1048576,
            elapsed_usec: 100,
            cpu_usec: 50,
          },
          {
            kind: "usage",
            stage: "run",
            memory_bytes: 1048576,
            elapsed_usec: 200,
            cpu_usec: 75,
          },
        ]
          .map(
            (row, i) =>
              "id: " +
              (i + 1) +
              "\nevent: execution\ndata: " +
              JSON.stringify({ ...row, attempt: 1, seq: i + 1 }) +
              "\n\n",
          )
          .join("") + 'id: 3\nevent: snapshot\ndata: {"state":"running"}\n\n';
      return r.fulfill({ headers, contentType: "text/event-stream", body });
    }
    if (path === "/v1/jobs/" + job + "/cancel") {
      cancelled = r.request().method() === "POST";
      return r.fulfill({ headers, status: 204 });
    }
  });
  await expect(page.getByText("1m 31s")).toBeVisible();
  await expect(
    page.getByRole("cell").filter({ hasText: "25.0% of one CPU" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Run", exact: true }).click();
  await expect(page.getByText("warning")).toHaveCount(0);
  page.once("dialog", (dialog) => dialog.accept());
  await page.getByRole("button", { name: "Cancel workload" }).click();
  await expect.poll(() => cancelled).toBe(true);
  await page.getByRole("button", { name: "Recovery events" }).click();
  await expect(page.getByText("Retry queued")).toBeVisible();
  await expect(
    page.getByText("undefined records", { exact: false }),
  ).toHaveCount(0);
});

test("video progress labels the segments and uses the assembly artifact", async ({
  page,
}) => {
  const middle = "00000000-0000-0000-0000-000000000114";
  const assembly = "00000000-0000-0000-0000-000000000115";
  const manifestPath = "/v1/jobs/" + job + "/tasks/" + assembly + "/artifacts";
  const manifestReads: string[] = [];
  await fixture(
    page,
    "workloads/" + job,
    (path, r) => {
      if (path === "/v1/console/overview")
        return r.fulfill({
          headers,
          json: {
            id: "fixture",
            jobs: [
              {
                id: job,
                kind: "grid.video.v1",
                state: "succeeded",
                partitions: 3,
                completed: 3,
              },
            ],
            workers: [],
            queue: {},
            moves: [],
          },
        });
      if (path === "/v1/jobs/" + job + "/tasks")
        return r.fulfill({
          headers,
          json: [task, middle, assembly].map((id) => ({
            id,
            state: "completed",
            attempts: 1,
            video_percent: 100,
          })),
        });
      if (path.endsWith("/artifacts")) {
        manifestReads.push(path);
        return r.fulfill({
          headers,
          json: {
            version: 1,
            job_id: job,
            task_id: assembly,
            attempt_id: assembly,
            expires_at: "2026-12-21T00:00:00Z",
            artifacts: [
              {
                id: "media",
                name: "video.mp4",
                kind: "processed-media",
                size_bytes: 3,
                sha256: sha,
              },
            ],
          },
        });
      }
    },
    "succeeded",
  );
  await expect(page.getByRole("cell", { name: /Segment 1/ })).toBeVisible();
  await expect(page.getByRole("cell", { name: /Assembly/ })).toBeVisible();
  await expect(page.getByText("100%", { exact: true }).first()).toBeVisible();
  await page.getByRole("button", { name: "Artifact explorer" }).click();
  await expect(
    page.getByRole("button", { name: "Download video.mp4" }),
  ).toBeVisible();
  expect(manifestReads.length).toBeGreaterThan(0);
  expect(new Set(manifestReads)).toEqual(new Set([manifestPath]));
});

test("artifact explorer refuses corrupt bytes and expired authorization", async ({
  page,
}) => {
  const digest = createHash("sha256").update("abc").digest("hex");
  let downloads = 0,
    requests = 0;
  page.on("download", () => downloads++);
  await fixture(
    page,
    "workloads/" + job + "/artifacts",
    (path, r) => {
      if (path === files)
        return r.fulfill({
          headers,
          json: {
            version: 1,
            job_id: job,
            task_id: task,
            attempt_id: task,
            expires_at: "2026-12-21T00:00:00Z",
            artifacts: [
              {
                id: "report",
                name: "result.json",
                kind: "report",
                size_bytes: 3,
                sha256: digest,
              },
            ],
          },
        });
      if (path === files + "/report")
        return r.fulfill({
          headers: {
            ...headers,
            "X-Checksum-SHA256": digest,
            "Content-Length": "3",
          },
          status: ++requests === 1 ? 200 : 401,
          body: "bad",
        });
    },
    "succeeded",
  );
  await expect(page.getByText(digest)).toBeVisible();
  const save = page.getByRole("button", { name: "Download result.json" });
  await save.click();
  await expect(page.locator("main").getByRole("alert")).toContainText(
    "checksum mismatch",
  );
  await save.click();
  await expect(page.locator("main").getByRole("alert")).toContainText(
    "Operator token rejected",
  );
  expect(downloads).toBe(0);
});
test("Studio binds a Java request to the verified ZIP and can withdraw it", async ({
  page,
}) => {
  let pending = false;
  const pin = { kind: "java", image_id: approval.image };
  const row = {
    category: "java",
    status: "pending",
    worker: "worker-one",
    id: job,
    digest: sha,
    requested: "2026-12-17T05:00:00Z",
  };
  await fixture(page, "studio", (path, r) => {
    if (path === "/v1/project-packages")
      return r.fulfill({
        headers,
        json: {
          sha256: bundle,
          size_bytes: 420,
          status: "validated",
          manifest: { runtime: "java", sources: ["Main.java"] },
        },
      });
    if (path === "/v1/approval-requests") {
      if (r.request().method() === "POST") {
        const body = r.request().postDataJSON();
        if (body.withdraw) {
          expect(body).toEqual({ withdraw: job, digest: sha });
          pending = false;
        } else {
          expect(body).toMatchObject({
            category: "java",
            config: {
              package_sha256: bundle,
              worker: "worker-one",
              jdk_version: "17",
              image_id: pin.image_id,
              main_class: "Main",
              ram_mib: 512,
              cpu_percent: 50,
            },
          });
          pending = true;
        }
      }
      return r.fulfill({
        headers,
        json: { profiles: [pin], requests: pending ? [row] : [] },
      });
    }
  });
  await page.getByLabel("Workload category").selectOption("java");
  const send = page.getByRole("button", { name: "Request execution approval" });
  await expect(send).toBeDisabled();
  await page.getByLabel("Upload project ZIP").setInputFiles({
    name: "code.zip",
    mimeType: "application/zip",
    buffer: Buffer.from("fixture"),
  });
  await page.getByText("Review project manifest").click();
  await expect(
    page.locator("pre").filter({ hasText: "Main.java" }),
  ).toBeVisible();
  await page.getByLabel("Target worker").selectOption("worker-one");
  await page.getByLabel("Required runtime version").fill("17");
  page.once("dialog", (d) => d.dismiss());
  await send.click();
  expect(pending).toBe(false);
  page.once("dialog", (d) => d.accept());
  await send.click();
  await expect(page.getByText(/Waiting for worker-one/)).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Submit workload" }),
  ).toBeDisabled();
  page.once("dialog", (d) => d.accept());
  await page.getByRole("button", { name: "Withdraw request" }).click();
  await expect(send).toBeVisible();
  expect(pending).toBe(false);
});

test("studio submits approved frame ranges and keeps execution modes distinct", async ({
  page,
}) => {
  const attempts: string[] = [];
  const second = "00000000-0000-0000-0000-000000000114";
  const sink = "00000000-0000-0000-0000-000000000115";
  let resultTask = "";
  await fixture(page, "studio", (path, r) => {
    if (path === "/v1/console/overview")
      return r.fulfill({
        headers,
        json: {
          id: "fixture",
          jobs: [
            {
              id: job,
              kind: "grid.render.v1",
              state: "succeeded",
              partitions: 3,
              completed: 3,
              min_cpu: 100,
              min_ram_mib: 1024,
            },
          ],
          workers: [],
          queue: {},
          moves: [],
        },
      });
    if (path === "/v1/jobs/" + job + "/tasks")
      return r.fulfill({
        headers,
        json: [task, second, sink].map((id) => ({
          id,
          state: "completed",
          attempts: 1,
        })),
      });
    if (path.startsWith("/v1/tasks/") && path.endsWith("/result")) {
      resultTask = path.split("/")[3];
      return r.fulfill({ headers, json: { sha256: sha } });
    }
    if (path === "/v1/workload-adapters")
      return r.fulfill({
        headers,
        json: {
          specification_version: 1,
          categories: ["render"],
          adapters: [
            {
              adapter: { name: "grid.render", version: 1 },
              category: "render",
              enabled: true,
              input_kind: "render-scene",
              output_kind: "job-artifact",
              environment: "linux-container",
            },
          ],
        },
      });
    if (path === "/v1/runtimes")
      return r.fulfill({
        headers,
        json: [
          {
            runtime: "grid.render.v1",
            image: approval.image,
            project_sha256: sha,
            blender_version: "3.4.1",
            operation: "grid-turntable.v1",
            cpu_percent: 100,
            ram_mib: 1024,
            frames: 4,
            frames_per_task: 2,
            distributed: true,
          },
        ],
      });
    if (path === "/v1/workloads/specifications") {
      const req = r.request();
      const mode = new URL(req.url()).searchParams.get("execution");
      const body = req.postDataJSON();
      expect(body.inputs).toEqual([{ kind: "render-scene", ref: sha }]);
      expect(body.permissions).toEqual({
        network: false,
        host_filesystem: false,
      });
      expect(body.retry.max_attempts).toBe(mode === "parallel" ? 3 : 1);
      attempts.push(req.headers()["idempotency-key"]);
      return mode === "parallel"
        ? r.fulfill({ headers, status: 201, json: { job_id: job } })
        : r.fulfill({
            headers,
            status: 503,
            json: { error: { message: "Try again" } },
          });
    }
  });
  await page.getByLabel("Workload category").selectOption("render");
  await expect(page.getByText("4 total · 2 per task")).toBeVisible();
  const submit = page.getByRole("button", { name: "Submit workload" });
  await submit.click();
  await expect(page.getByText("Try again")).toBeVisible();
  await page.getByLabel("Render frame ranges across workers").check();
  await submit.click();
  await expect(page).toHaveURL(new RegExp(job + "/monitor$"));
  expect(attempts).toHaveLength(2);
  expect(new Set(attempts).size).toBe(2);
  await page.getByLabel("Execution task").selectOption(sink);
  await page.getByRole("button", { name: "Partitions" }).click();
  await expect(page.getByRole("cell", { name: /Frame range 2/ })).toBeVisible();
  await expect(page.getByRole("cell", { name: /Frame archive/ })).toBeVisible();
  const downloaded = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download result" }).click();
  await downloaded;
  expect(resultTask).toBe(sink);
});

test("Phase 66 submits a Python project graph and displays its aggregate", async ({
  page,
}) => {
  let submitted = false;
  await fixture(page, "studio", (path, r) => {
    if (path === "/v1/workload-adapters")
      return r.fulfill({
        headers,
        json: {
          specification_version: 1,
          categories: ["python"],
          adapters: [
            {
              adapter: { name: "grid.python", version: 1 },
              category: "python",
              enabled: true,
              input_kind: "managed-dataset",
              output_kind: "job-artifact",
              environment: "linux-container",
            },
          ],
        },
      });
    if (path === "/v1/runtimes")
      return r.fulfill({
        headers,
        json: [
          {
            ...approval,
            task_graph: {
              aggregation: "sum",
              tasks: [
                { id: "left", max_attempts: 2 },
                { id: "right", max_attempts: 2 },
              ],
            },
          },
        ],
      });
    if (path === "/v1/console/overview")
      return r.fulfill({
        headers,
        json: {
          id: "fixture",
          workers: [],
          queue: {},
          moves: [],
          jobs: [
            {
              id: job,
              kind: "grid.python.v1",
              state: "succeeded",
              partitions: 3,
              completed: 3,
              min_cpu: 50,
              min_ram_mib: 256,
            },
          ],
        },
      });
    if (path === "/v1/jobs/" + job + "/tasks")
      return r.fulfill({
        headers,
        json: [task, "worker-task-2", "aggregate-task"].map((id) => ({
          id,
          state: "completed",
          attempts: 1,
        })),
      });
    if (path.endsWith("/application"))
      return r.fulfill({
        headers,
        json: {
          kind: "grid.project-parallel.v1",
          tasks: [
            { ordinal: 0, name: "left" },
            { ordinal: 1, name: "right" },
            { ordinal: 2 },
          ],
          result: { aggregation: "sum", sum: 25 },
        },
      });
    if (path === "/v1/workloads/specifications") {
      expect(new URL(r.request().url()).searchParams.get("execution")).toBe(
        "parallel",
      );
      expect(r.request().postDataJSON().inputs).toEqual([
        { kind: "project-package", ref: bundle },
      ]);
      submitted = true;
      return r.fulfill({ headers, status: 201, json: { job_id: job } });
    }
  });
  await expect(page.getByLabel("Input dataset")).toHaveCount(0);
  await page.getByText("Approved task graph").click();
  await expect(page.getByText("right · 2 attempts")).toBeVisible();
  await page.getByRole("button", { name: "Submit workload" }).click();
  await expect(page.getByText("Aggregated result")).toBeVisible();
  await expect(
    page.locator("pre").filter({ hasText: '"sum": 25' }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Partitions" }).click();
  await expect(page.getByRole("cell", { name: /left/ })).toBeVisible();
  expect(submitted).toBe(true);
});

test("registry pins an unconfigured runtime only after explicit confirmation", async ({
  page,
}) => {
  let posted;
  await fixture(page, "runtimes", (path, r) => {
    if (path === "/v1/runtime-profiles/approve") {
      posted = r.request().postDataJSON();
      return r.fulfill({ headers, status: 201, json: posted });
    }
  });
  await page.getByText("Approve a runtime image").click();
  await page.getByLabel("Runtime profile").selectOption("java");
  const pin = page.getByRole("button", { name: "Approve image pin" });
  await page.getByLabel("Local image ID").fill("jdk:latest");
  await expect(pin).toBeDisabled();
  await page.getByLabel("Local image ID").fill(approval.image);
  page.once("dialog", (d) => d.dismiss());
  await pin.click();
  expect(posted).toBeUndefined();
  page.once("dialog", (d) => d.accept());
  await pin.click();
  await expect
    .poll(() => posted)
    .toEqual({ kind: "java", image_id: approval.image });
});

for (const scenario of [
  {
    category: "c-cpp",
    adapter: "grid.cpp",
    checkbox: "Compile translation units across workers",
    kind: "project-package",
    ref: bundle,
    output: "job-artifact",
    metadata: {
      package_sha256: bundle,
      compiler: "gcc",
      compiler_version: "12.2.0",
      units: ["main.cpp", "part.cpp"],
      distributed: true,
    },
  },
  {
    category: "scientific",
    adapter: "grid.scientific",
    checkbox: "Distribute numerical computations",
    kind: "scientific-config",
    ref: sha,
    output: "scientific-result",
    metadata: {
      operation: "multiply",
      science_shards: 4,
      runtime_version: "2.3.5+scipy1.16.3",
    },
  },
]) {
  test(`Phase 68 Studio submits approved ${scenario.category} graphs`, async ({
    page,
  }) => {
    await fixture(page, "studio", (path, route) => {
      if (path === "/v1/workload-adapters")
        return route.fulfill({
          headers,
          json: {
            specification_version: 1,
            categories: [scenario.category],
            adapters: [
              {
                adapter: { name: scenario.adapter, version: 1 },
                category: scenario.category,
                input_kind: scenario.kind,
                output_kind: scenario.output,
                environment: "linux-container",
                enabled: true,
              },
            ],
          },
        });
      if (path === "/v1/runtimes")
        return route.fulfill({
          headers,
          json: [
            {
              runtime: scenario.adapter + ".v1",
              project_sha256: sha,
              image: approval.image,
              cpu_percent: 50,
              ram_mib: 512,
              ...scenario.metadata,
            },
          ],
        });
      if (path === "/v1/workloads/specifications")
        return route.fulfill({ headers, status: 201, json: { job_id: job } });
    });
    await page.getByLabel("Workload category").selectOption(scenario.category);
    await page.getByLabel(scenario.checkbox).check();
    const submission = page.waitForRequest(
      (request) =>
        new URL(request.url()).pathname === "/v1/workloads/specifications" &&
        request.method() === "POST",
    );
    await page.getByRole("button", { name: "Submit workload" }).click();
    const request = await submission;
    expect(new URL(request.url()).searchParams.get("execution")).toBe(
      "parallel",
    );
    expect(request.postDataJSON()).toMatchObject({
      category: scenario.category,
      runtime: { project_sha256: sha },
      inputs: [{ kind: scenario.kind, ref: scenario.ref }],
      outputs: [{ kind: scenario.output }],
      permissions: { host_filesystem: false, network: false },
    });
    await expect(page).toHaveURL(/\/monitor$/);
  });
}
