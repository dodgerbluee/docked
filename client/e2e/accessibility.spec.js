import AxeBuilder from "@axe-core/playwright";
import { expect, test } from "@playwright/test";

const button = (name) => (page) => page.getByRole("button", { name, exact: true }).first().click();
const screens = [
  ["summary", "/"],
  ["containers", "/containers"],
  ["apps", "/apps"],
  ["repos", "/repos"],
  ["analytics", "/analytics"],
  ["sources", "/settings/sources"],
  ["repo settings", "/settings/repos"],
  ["batch", "/settings/batch"],
  ["integrations", "/settings/integrations"],
  ["appearance", "/settings/appearance"],
  ["account", "/settings/account"],
  ["your data", "/settings/data"],
  ["users", "/admin/users"],
  ["sign-in", "/admin/sign-in"],
  ["logs", "/admin/logs"],
  ["advanced", "/admin/advanced"],
  [
    "account menu",
    "/settings/data",
    (page) => page.getByRole("button", { name: "Account menu" }).click(),
  ],
  ["change password", "/settings/account", button("Change password")],
  ["import settings", "/settings/data", button("Import settings")],
  ["delete account", "/settings/data", button("Delete account")],
  ["add user", "/admin/users", button("Add user")],
  ["import users", "/admin/users", button("Import users")],
  ["add provider", "/admin/sign-in", button("Add provider")],
  ["add source", "/settings/sources", button("Add source")],
  ["add token", "/settings/integrations", button("Add token")],
  ["add webhook", "/settings/integrations", button("Add webhook")],
  ["add repo", "/repos", (page) => page.getByRole("button", { name: /Add repo/ }).click()],
  ["edit profile", "/settings/account", button("Edit profile")],
  ["edit batch", "/settings/batch", button("Edit Image scan")],
];

/** What axe finds, as short lines that say what to fix. */
async function problems(page) {
  const { violations } = await new AxeBuilder({ page })
    .withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"])
    .analyze();
  return violations.flatMap(({ id, nodes }) =>
    nodes.map((node) => `${id}: ${node.target.join(" ")} (${node.any[0]?.message || node.html})`)
  );
}

test.use({ reducedMotion: "reduce" });

for (const theme of ["light", "dark"]) {
  test.describe(theme, () => {
    test.beforeEach(async ({ page }) => {
      await page.addInitScript((value) => localStorage.setItem("theme", value), theme);
    });

    for (const [name, path, open] of screens) {
      test(`${name} is accessible`, async ({ page }) => {
        await page.goto(path);
        await expect(page.getByRole("button", { name: "Account menu" })).toBeVisible();
        await page.waitForLoadState("networkidle").catch(() => {});
        if (open) {
          await open(page);
          if (name !== "account menu") await expect(page.getByRole("dialog")).toBeVisible();
        }
        await page.waitForTimeout(1000); // colours are only final after the fade-in
        expect(await problems(page)).toEqual([]);
      });
    }

    test("login is accessible", async ({ browser, baseURL }, { project }) => {
      const { viewport } = project.use;
      const context = await browser.newContext({ baseURL, viewport, storageState: undefined });
      const page = await context.newPage();
      await page.addInitScript((value) => localStorage.setItem("theme", value), theme);
      await page.goto("/");
      await expect(page.getByLabel("Username")).toBeVisible();
      await page.waitForTimeout(1000);
      expect(await problems(page)).toEqual([]);
      await context.close();
    });
  });
}
