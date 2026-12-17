import { expect, test, type Page } from "@playwright/test";

async function login(page: Page, token: string) {
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByLabel("Operator token").fill(token);
  await page.getByRole("button", { name: "Connect", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "Controller · Connected" }),
  ).toBeVisible();
}

test("real scientific studio submission, execution, placement and artifact", async ({
  page,
}) => {
  const token = process.env.GRID_TEST_STUDIO_TOKEN;
  test.skip(!token, "Run TestStudioBrowser with the approved scientific image");
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto("/#runtimes");
  await login(page, token!);
  await expect(page.getByText("Profile matches")).toBeVisible({
    timeout: 15000,
  });
  await page.getByRole("link", { name: "Open in studio" }).click();
  await expect(page.getByLabel("CPU cores")).toHaveValue("0.5");
  await expect(page.getByLabel("Approved operation")).toHaveValue("Multiply");
  if (process.env.GRID_TEST_STUDIO_SCREENSHOT)
    await page.screenshot({ path: process.env.GRID_TEST_STUDIO_SCREENSHOT });
  await page.getByRole("button", { name: "Submit workload" }).click();
  await expect(
    page.getByRole("heading", { name: "Execution monitor" }),
  ).toBeVisible();
  await expect(page.getByText("Closed · Completed")).toBeVisible({
    timeout: 20000,
  });
  await page.getByRole("button", { name: "Artifact explorer" }).click();
  const downloading = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download result.json" }).click();
  const download = await downloading;
  const chunks: Buffer[] = [];
  for await (const chunk of await download.createReadStream())
    chunks.push(Buffer.from(chunk));
  expect(JSON.parse(Buffer.concat(chunks).toString()).values).toEqual([17, 39]);
  await page.getByRole("link", { name: "Scheduler insights" }).click();
  await expect(
    page.getByRole("heading", { name: "Runtime placement" }),
  ).toBeVisible();
  await expect(page.getByText("Preparation estimate")).toBeVisible();
  expect(errors).toEqual([]);
});
