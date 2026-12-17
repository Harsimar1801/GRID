import { test, expect, type Page } from "@playwright/test";

async function open(page: Page, windows = false) {
  await page.addInitScript((windows) => {
    const state = {
      windows,
      setup: {} as Record<string, unknown>,
      settings: {
        address: "127.0.0.1:55051",
        cpu: 1,
        ram: 512,
        tasks: 1,
        drain: 0,
        minimum: 0,
        charging: false,
        image: "",
        runtime_cache_mib: 0,
      },
      worker: "",
      bundle: "private/bundle",
      mode: "",
      connection: "stopped",
      paused: false,
      hardware: { cpu: null, model: null, cores: 4, total: 0, used: 0 },
      logs: [],
      history: [],
      inventory: null as object | null,
      runtime_dir: "private/runtimes",
      category: "",
      gpus: null,
      battery: null,
      charging: null,
      power: "",
      task: null,
    };
    const actions: string[] = [];
    const requests: object[] = [];
    Object.assign(window, {
      state,
      actions,
      requests,
      __TAURI_INTERNALS__: {
        invoke: async (
          cmd: string,
          a: {
            settings: typeof state.settings;
            action: string;
            consent: boolean;
            category?: string;
          },
        ) => {
          switch (cmd) {
            case "snapshot":
              return structuredClone(state);
            case "save":
              state.settings = a.settings;
              return;
            case "control":
              actions.push(a.action);
              if (a.action === "setup-check")
                state.setup = { login: false, wsl: true, docker: "ready" };
              if (a.action === "setup-prepare")
                state.settings.image = "sha256:" + "c".repeat(64);
              if (a.action === "setup-discover")
                state.setup.result = "192.168.1.12:55051";
              if (a.action === "setup-tailnet")
                state.setup.tailnet = "100.66.1.2";
              if (a.action === "setup-test")
                state.setup.result =
                  "Controller and invitation ports reachable.";
              if (a.action === "setup-pair" && a.consent)
                state.worker = "paired-worker";
              requests.push(a);
              if (a.action === "enroll") state.worker = "test-worker";
              if (a.action === "start" && a.consent) {
                state.mode = "start";
                state.connection = "registered";
                state.category = a.category || "";
              }
              if (a.action === "stop" || a.action === "cancel-task") {
                state.mode = "";
                state.connection = "stopped";
                state.task = null;
                state.category = "";
              }
              if (a.action.startsWith("runtime-")) {
                state.inventory = {
                  profiles: [
                    {
                      kind: "python",
                      image_id: "sha256:" + "b".repeat(64),
                      version:
                        a.action === "runtime-prepare" ? "3.13" : undefined,
                      status:
                        a.action === "runtime-prepare" ? "ready" : "unprepared",
                    },
                  ],
                  used_bytes: a.action === "runtime-prepare" ? 2 ** 30 : 0,
                  limit_bytes: 2 ** 30,
                };
              }
              state.paused = a.action === "pause";
              return;
            default:
              throw Error("Unexpected command");
          }
        },
      },
    });
  }, windows);
  await page.goto("/");
}
test("opt in, task indicator, pause and stop", async ({ page }) => {
  await open(page);
  const button = (name: string) =>
    page.getByRole("button", { name, exact: true });
  const actions = () => page.evaluate(() => Reflect.get(window, "actions"));
  await expect(page.getByText("Participation off")).toBeVisible();
  await page.screenshot({ path: "../../.tools/desktop-layout.png" });
  await button("Set up worker").click();
  await page.getByLabel("Controller address").press("Enter");
  await expect(button("Set up worker")).toBeVisible();
  expect(await actions()).toEqual([]);
  await button("Set up worker").click();
  await page
    .getByLabel("Trusted Docker image ID")
    .fill("sha256:" + "a".repeat(64));
  await button("Enroll worker").click();
  await button("Start participation").click();
  await button("Cancel").click();
  expect(await actions()).toEqual(["enroll"]);
  await button("Start participation").click();
  await button("Allow and start").click();
  await expect(button("Connected")).toBeVisible();
  await page.evaluate(() =>
    Object.assign(Reflect.get(window, "state"), {
      task: {
        id: "abc",
        operation: "text.lines",
        started: new Date().toISOString(),
      },
      battery: 0,
      charging: false,
    }),
  );
  await expect(page.getByText("Executing remote work")).toBeVisible();
  await expect(page.getByText(/0% battery/)).toBeVisible();
  await button("Pause").click();
  await expect(page.getByText(/Pausing after/)).toBeVisible();
  await button("Resume").click();
  await button("Activity").click();
  await button("Stop").click();
  await button("Overview").click();
  await expect(page.getByText("Participation off")).toBeVisible();
  expect(await actions()).toEqual([
    "enroll",
    "start",
    "pause",
    "resume",
    "stop",
  ]);
});
test("narrow layout and limit configuration never start work", async ({
  page,
}) => {
  await page.setViewportSize({ width: 430, height: 600 });
  await open(page);
  await page.getByRole("button", { name: "Contribution", exact: true }).click();
  await page.getByLabel("CPU slots").fill("2");
  await page.getByLabel("Memory").fill("1024");
  await page.getByLabel("Concurrent tasks").fill("2");
  await page.getByLabel("Only participate").check();
  await page.getByLabel("Stop accepting").fill("25");
  await page.getByLabel("Stop execution").fill("15");
  await page.getByRole("button", { name: "Save settings" }).click();
  await expect(page.getByRole("main").getByText("1024 MiB RAM")).toBeVisible();
  await expect(page.getByText("Charging only")).toBeVisible();
  expect(await page.evaluate(() => Reflect.get(window, "actions"))).toEqual([]);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    430,
  );
});
test("missing native bridge fails closed", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByText(/Open GRID Worker/)).toBeVisible();
  await expect(page.getByRole("button")).toHaveCount(0);
});

test("runtime preparation, category consent, revocation and cancellation", async ({
  page,
}) => {
  await open(page);
  const button = (name: string) =>
    page.getByRole("button", { name, exact: true });
  await button("Runtimes").click();
  await expect(page.getByLabel("Allow GPU workloads")).toBeDisabled();
  await expect(page.getByLabel("Allow GPU workloads")).not.toBeChecked();
  await page.getByLabel("Runtime cache limit (MiB)").fill("1024");
  await button("Save storage limit").click();
  await button("Refresh inventory").click();
  await expect(page.getByText(/python.*unprepared/)).toBeVisible();
  page.once("dialog", (dialog) => dialog.dismiss());
  await button("Prepare python").click();
  expect(await page.evaluate(() => Reflect.get(window, "actions"))).toEqual([
    "runtime-status",
  ]);
  page.once("dialog", (dialog) => dialog.accept());
  await button("Prepare python").click();
  await expect(page.getByText(/python.*3.13.*ready/)).toBeVisible();
  page.once("dialog", (dialog) => dialog.accept());
  await button("Clean runtime").click();
  await expect(page.getByText(/python.*unprepared/)).toBeVisible();
  await page.evaluate(() => {
    const state = Reflect.get(window, "state");
    state.worker = "test-worker";
    state.settings.image = "sha256:" + "a".repeat(64);
  });
  await button("Overview").click();
  await button("Start participation").click();
  await expect(page.getByLabel("Additional workload category")).toHaveValue("");
  await page.getByLabel("Additional workload category").selectOption("python");
  await button("Allow and start").click();
  await button("Runtimes").click();
  await expect(button("Clean runtime")).toBeDisabled();
  await button("Revoke permission and stop").click();
  await expect(
    page.getByText(/General-purpose workloads are disabled/),
  ).toBeVisible();
  await button("Overview").click();
  await button("Start participation").click();
  await expect(page.getByLabel("Additional workload category")).toHaveValue("");
  await button("Allow and start").click();
  await page.evaluate(() => {
    Reflect.get(window, "state").task = {
      id: "task-one",
      operation: "text.lines",
      started: new Date().toISOString(),
      usage: { stage: "run", cpu_usec: 70000, memory_bytes: 2 ** 20 },
    };
  });
  await expect(page.getByText(/0.07 CPU s.*1.0 MiB RAM/)).toBeVisible();
  page.once("dialog", (dialog) => dialog.accept());
  await button("Cancel local work").click();
  await expect(page.getByText("Participation off")).toBeVisible();
  const requests = await page.evaluate(() => Reflect.get(window, "requests"));
  expect(requests).toEqual(
    expect.arrayContaining([
      expect.objectContaining({
        action: "runtime-prepare",
        consent: true,
        kind: "python",
        imageId: "sha256:" + "b".repeat(64),
      }),
      expect.objectContaining({
        action: "start",
        consent: true,
        category: "python",
      }),
      expect.objectContaining({ action: "start", consent: true, category: "" }),
      expect.objectContaining({ action: "cancel-task", task: "task-one" }),
    ]),
  );
});

test("Windows setup separates preparation, pairing and dataset consent", async ({
  page,
}) => {
  await open(page, true);
  const button = (name: string) =>
    page.getByRole("button", { name, exact: true });
  const actions = () => page.evaluate(() => Reflect.get(window, "actions"));
  await expect(button("Continue")).toBeDisabled();
  expect(await actions()).toEqual([]);
  await button("Check prerequisites").click();
  await expect(page.getByLabel(/Open GRID when/)).not.toBeChecked();
  await button("Continue").click();
  await expect(button("Continue")).toBeDisabled();
  await button("Prepare bundled runtime").click();
  await button("Continue").click();
  await button("Find controller on Wi-Fi or Ethernet").click();
  await button("Use 192.168.1.12:55051").click();
  await expect(page.getByLabel("Private controller address")).toHaveValue(
    "192.168.1.12:55051",
  );
  await expect(button("Pair and enroll")).toBeDisabled();
  await page.getByLabel("Invitation code").fill("A".repeat(26));
  await button("Pair and enroll").click();
  await button("Continue").click();
  await button("Finish with sharing off").click();
  expect(await actions()).toEqual([
    "setup-check",
    "setup-prepare",
    "setup-discover",
    "setup-pair",
  ]);
  await button("Allow datasets & start").click();
  await button("Stop").click();
  await expect(page.getByText("Participation off")).toBeVisible();
});
test("Tailscale setup tests the entered controller and finishes with sharing off", async ({
  page,
}) => {
  await open(page, true);
  const button = (name: string) =>
    page.getByRole("button", { name, exact: true });
  await button("Check prerequisites").click();
  await button("Continue").click();
  await button("Prepare bundled runtime").click();
  await button("Continue").click();
  await button("Check Tailscale").click();
  await expect(page.getByText("100.66.1.2", { exact: true })).toBeVisible();
  const address = page.getByLabel("Private controller address");
  await expect(address).toHaveValue("127.0.0.1:55051");
  await address.fill("100.66.1.1:55051");
  await button("Test connection").click();
  await expect(
    page.getByText("Controller and invitation ports reachable."),
  ).toBeVisible();
  await page.getByLabel("Invitation code").fill("A".repeat(26));
  await button("Pair and enroll").click();
  await button("Continue").click();
  await button("Finish with sharing off").click();
  await expect(page.getByText("Participation off")).toBeVisible();
  const actions = await page.evaluate(() => Reflect.get(window, "actions"));
  expect(actions).toEqual([
    "setup-check",
    "setup-prepare",
    "setup-tailnet",
    "setup-test",
    "setup-pair",
  ]);
});

test("desktop owner reviews an exact grant separately from participation", async ({
  page,
}) => {
  await open(page);
  const button = (name: string) =>
    page.getByRole("button", { name, exact: true });
  await button("Runtimes").click();
  await page.evaluate(() => {
    const state = Reflect.get(window, "state");
    state.worker = "owner";
    state.settings.image = "sha256:" + "a".repeat(64);
    state.settings.runtime_cache_mib = 2048;
    state.inventory = {
      profiles: [
        {
          kind: "java",
          version: "17",
          image_id: state.settings.image,
          status: "ready",
          image_architecture: "amd64",
        },
      ],
      used_bytes: 1,
      limit_bytes: 2048 * 1048576,
    };
    state.inbox = {
      arch: "amd64",
      requests: [
        {
          id: "one",
          digest: "b".repeat(64),
          category: "java",
          worker: "owner",
          requested: new Date().toISOString(),
          status: "pending",
          config: {
            ram_mib: 1024,
            cpu_percent: 50,
            jdk_version: "17",
            image_id: state.settings.image,
            package_sha256: "c".repeat(64),
          },
          manifest: { sources: ["Main.java"] },
        },
      ],
    };
  });
  await expect(button("Approve request")).toBeDisabled();
  await expect(page.getByText(/Insufficient RAM/)).toBeVisible();
  await page.evaluate(() => (Reflect.get(window, "state").settings.ram = 1024));
  await expect(button("Approve request")).toBeEnabled();
  page.once("dialog", (d) => d.dismiss());
  await button("Reject").click();
  expect(await page.evaluate(() => Reflect.get(window, "actions"))).toEqual([]);
  page.once("dialog", (d) => d.accept());
  await button("Approve request").click();
  expect(await page.evaluate(() => Reflect.get(window, "requests"))).toEqual([
    expect.objectContaining({
      action: "runtime-approve",
      kind: "one",
      imageId: "b".repeat(64),
      consent: true,
    }),
  ]);
});
