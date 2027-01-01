import { expect, test } from "@playwright/test";

const pages = [
  "/",
  "/containers",
  "/apps",
  "/repos",
  "/analytics",
  "/settings/account",
  "/settings/data",
  "/admin/users",
  "/admin/sign-in",
  "/admin/logs",
];

for (const theme of ["light", "dark"]) {
  for (const path of pages) {
    test(`${path} fits and loads, ${theme}`, async ({ page }, info) => {
      const problems = [];
      page.on("pageerror", (error) => problems.push(error.message));
      page.on("response", (r) => r.status() >= 500 && problems.push(`${r.status()} ${r.url()}`));
      await page.addInitScript((value) => localStorage.setItem("theme", value), theme);
      await page.goto(path);
      await expect(page.getByRole("button", { name: "Account menu" })).toBeVisible();
      await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
      await expect(page.locator("main, #root > *").first()).toBeVisible();
      await page.waitForTimeout(500);
      expect(new URL(page.url()).pathname).toBe(path);
      const sideways = await page.evaluate(
        () => document.documentElement.scrollWidth - document.documentElement.clientWidth
      );
      expect(sideways).toBeLessThanOrEqual(0);
      expect(problems).toEqual([]);
      if (process.env.E2E_SHOTS) {
        const name = `${info.project.name}-${theme}${path.replaceAll("/", "-")}.png`;
        await page.screenshot({ path: `${process.env.E2E_SHOTS}/${name}` });
      }
    });
  }
}

test("the username is shown once", async ({ page }) => {
  await page.goto("/settings/appearance");
  await page.getByRole("button", { name: "Account menu" }).click();
  await expect(page.getByText("robin").filter({ visible: true })).toHaveCount(1);
});

test("an unfinished connection of another browser is not offered", async ({ browser, baseURL }) => {
  const context = await browser.newContext({ baseURL, storageState: undefined });
  const page = await context.newPage();
  await page.goto("/auth/oauth/complete?linkRequired=true&linkToken=invented&username=robin");
  await expect(page.getByRole("heading", { name: "Sign-in failed" })).toBeVisible();
  await expect(page.getByLabel(/Password/)).toHaveCount(0);
  await context.close();
});
