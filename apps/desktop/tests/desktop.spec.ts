import { test, expect, type Page } from "@playwright/test";

async function open(page: Page) {
  await page.addInitScript(() => {
    const state = {
      settings: {
        address: "127.0.0.1:55051",
        cpu: 1,
        ram: 512,
        tasks: 1,
        drain: 0,
        minimum: 0,
        charging: false,
        image: "",
      },
      worker: "",
      bundle: "private/bundle",
      mode: "",
      connection: "stopped",
      paused: false,
      hardware: { cpu: null, model: null, cores: 4, total: 0, used: 0 },
      logs: [],
      battery: null,
      charging: null,
      power: "",
      task: null,
    };
    const actions: string[] = [];
    Object.assign(window, {
      state,
      actions,
      __TAURI_INTERNALS__: {
        invoke: async (
          cmd: string,
          a: {
            settings: typeof state.settings;
            action: string;
            consent: boolean;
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
              if (a.action === "enroll") state.worker = "test-worker";
              if (a.action === "start" && a.consent) {
                state.mode = "start";
                state.connection = "registered";
              }
              if (a.action === "stop") {
                state.mode = "";
                state.connection = "stopped";
                state.task = null;
              }
              state.paused = a.action === "pause";
              return;
            default:
              throw Error("Unexpected command");
          }
        },
      },
    });
  });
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
