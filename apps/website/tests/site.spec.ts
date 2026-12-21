import { test, expect } from "@playwright/test";
import { createHash } from "node:crypto";
import { createRequire } from "node:module";
import { existsSync } from "node:fs";
import assets from "../assets.json";
import { sections, pages, previousRelease, tag } from "../app/info";
import type { AxeResults } from "axe-core";

const axePath = createRequire(process.cwd() + "/package.json").resolve(
  "axe-core/axe.min.js",
);
for (const width of [1440, 390]) {
  test(
    "all pages, navigation, typography and axe at " + width,
    async ({ page, baseURL }, testInfo) => {
      const errors: string[] = [];
      page.on("pageerror", (err) => errors.push(err.message));
      page.on("request", (req) => {
        if (
          new URL(req.url()).origin !== baseURL ||
          req.url().includes("/api/")
        )
          errors.push("Unexpected request " + req.url());
      });
      page.on("response", (response) => {
        if (response.status() >= 400)
          errors.push("Bad response " + response.url());
      });
      await page.setViewportSize({ width, height: 900 });
      for (const section of ["", ...sections] as const) {
        const url = section ? "/" + section + "/" : "/";
        await page.goto(url);
        await page.evaluate(() => document.fonts.ready);
        await expect(page.locator("h1")).toHaveCount(1);
        if (section)
          await expect(page.locator("h1")).toHaveText(pages[section][0]);
        await expect(page).toHaveTitle(/GRID/);
        await expect(page.locator('meta[name="description"]')).toHaveAttribute(
          "content",
          /.{30}/,
        );
        await expect(page.locator('link[rel="icon"]').first()).toHaveAttribute(
          "href",
          /icon.svg/,
        );
        expect(
          await page.evaluate(() => document.documentElement.scrollWidth),
          url,
        ).toBeLessThanOrEqual(width);
        for (const href of await page
          .locator("a[href^='/']")
          .evaluateAll((as) => as.map((a) => a.getAttribute("href")!))) {
          const path = href.split("#")[0];
          expect(
            existsSync("out" + path + (path.endsWith("/") ? "index.html" : "")),
            href,
          ).toBeTruthy();
        }
        await page.addScriptTag({ path: axePath });
        const issues = await page.evaluate(async () => {
          const { violations } = await (
            window as unknown as { axe: { run: () => Promise<AxeResults> } }
          ).axe.run();
          return violations.map((v) => [v.id, v.nodes.map((n) => n.target)]);
        });
        expect.soft(issues, url).toEqual([]);
        if (["", "downloads", "getting-started"].includes(section))
          await page.screenshot({
            path: testInfo.outputPath((section || "home") + ".png"),
          });
      }
      expect(errors).toEqual([]);
    },
  );
}
test("keyboard, compact navigation and reduced motion", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.setViewportSize({ width: 320, height: 700 });
  await page.goto("/");
  await page.keyboard.press("Tab");
  await expect(page.getByText("Skip to content")).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("main")).toBeFocused();
  await expect(page.locator(".signal").first()).toHaveCSS(
    "animation-name",
    "none",
  );
  const menu = page.getByRole("button", { name: "Navigation menu" });
  await menu.click();
  await page.keyboard.press("Escape");
  await expect(menu).toBeFocused();
  await expect(menu).toHaveAttribute("aria-expanded", "false");
  await menu.click();
  await page
    .getByRole("navigation", { name: "Main" })
    .getByText("Documentation")
    .click();
  await page.getByText("Pairing fails").click();
  await expect(
    page.getByText("Verify both clocks", { exact: false }),
  ).toBeVisible();
});
test("responsive boundaries", async ({ page }) => {
  for (const url of ["/", "/downloads/", "/architecture/"]) {
    await page.goto(url);
    await page.evaluate(() => document.fonts.ready);
    for (const width of [320, 490, 768, 781, 900, 901, 1024, 1280, 1920]) {
      await page.setViewportSize({ width, height: 830 });
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth),
        url,
      ).toBeLessThanOrEqual(width);
      const links = page.locator(
        "header a:visible,header button:visible,.buttons a:visible",
      );
      for (const item of await links.all()) {
        const box = (await item.boundingBox())!;
        expect(box.x + box.width).toBeLessThanOrEqual(width);
        await item.click({ trial: true });
      }
    }
  }
});
test("download links and hashes match the reviewed release", async ({
  page,
  context,
  request,
}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto("/");
  await page.getByRole("link", { name: "Download GRID", exact: true }).click();
  await expect(page).toHaveURL(/downloads\/$/);
  await expect(
    page.getByRole("link", {
      name: "Find the published v0.2.5 release on GitHub",
    }),
  ).toHaveAttribute("href", previousRelease);
  for (const role of ["Controller", "Worker"]) {
    await page
      .getByRole("button", { name: "Copy " + role + " SHA-256" })
      .click();
    const data = Object.entries(assets).find(([n]) => n.includes(role))![1];
    await expect
      .poll(() => page.evaluate(() => navigator.clipboard.readText()))
      .toEqual(data.sha256);
  }
  const links = await page
    .locator("[download]")
    .evaluateAll((as) => as.map((a) => a.getAttribute("href")!));
  if (existsSync("out/files")) {
    expect(links).toHaveLength(6);
    for (const [name, data] of Object.entries(assets)) {
      const res = await request.get("/files/" + name);
      expect(res.ok()).toBeTruthy();
      expect(
        createHash("sha256")
          .update(await res.body())
          .digest("hex"),
      ).toBe(data.sha256);
      if (!name.endsWith(".md")) expect(links).toContain("/files/" + name);
    }
    const download = page.waitForEvent("download");
    await page.getByRole("link", { name: "Download Controller" }).click();
    expect((await download).suggestedFilename()).toBe(
      Object.keys(assets).find((name) => name.startsWith("GRID-Controller-")),
    );
  } else if (process.env.GRID_SITE_DOWNLOADS === "github") {
    const prefix = tag.replace("/tag/", "/download/") + "/";
    const expected = Object.keys(assets)
      .filter((name) => !name.endsWith(".md"))
      .map((name) => prefix + name);
    expect(links.sort()).toEqual(expected.sort());
  } else {
    expect(links).toHaveLength(0);
    await expect(page.getByText(/Public downloads are pending/)).toBeVisible();
    expect(
      (await request.get("/files/" + Object.keys(assets)[0])).status(),
    ).toBe(404);
  }
});

test("static deployment headers and private route isolation", async ({
  request,
}) => {
  const result = await request.get("/");
  expect(result.ok()).toBeTruthy();
  expect(result.headers()["content-security-policy"]).toContain(
    "connect-src 'self'",
  );
  expect(result.headers()["x-content-type-options"]).toBe("nosniff");
  for (const path of ["/api/", "/api/v1/workers", "/healthz", "/dashboard/"]) {
    expect((await request.get(path)).status()).toBe(404);
  }
});

test("simulation steps, pause, checkpoint and reassignment are local", async ({
  page,
}) => {
  await page.goto("/");
  await expect(
    page.getByText("Illustrative simulation", { exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Pause network animation" }).click();
  await expect(page.locator(".signal").first()).toHaveCSS(
    "animation-play-state",
    "paused",
  );
  const next = page.getByRole("button", { name: "Next simulation step" });
  const narrative = page.locator(".simline p");
  await next.click();
  await expect(narrative).toContainText("saves a checkpoint");
  await next.click();
  await expect(page.locator(".cluster")).toHaveAccessibleName(
    /Worker 01 offline/,
  );
  await page.setViewportSize({ width: 390, height: 844 });
  await next.click();
  await expect(narrative).toContainText("Worker 02 resumes");
  await next.click();
  await expect(narrative).toContainText("verifies all four");
  await next.click();
  await expect(narrative).toContainText("assigns one dataset partition");
  await page.getByRole("button", { name: "Previous simulation step" }).click();
  await expect(narrative).toContainText("verifies all four");
});

test("dashboard captures load and the product menu is keyboard navigable", async ({
  page,
}) => {
  await page.goto("/");
  for (const label of ["Workload Studio", "Benchmarks"]) {
    await page.getByRole("button", { name: label, exact: true }).click();
    const image = page.locator(".capture img");
    await expect(image).toHaveAttribute("alt", new RegExp("^" + label));
    await expect
      .poll(() => image.evaluate((el) => (el as HTMLImageElement).naturalWidth))
      .toBe(1440);
  }
  const menu = page.getByRole("button", { name: "Product" });
  await menu.focus();
  await page.keyboard.press("Enter");
  await page.keyboard.press("Tab");
  await expect(
    page.getByRole("link", { name: "How GRID works" }),
  ).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(menu).toBeFocused();
  await expect(menu).toHaveAttribute("aria-expanded", "false");
});
