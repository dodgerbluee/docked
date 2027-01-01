import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { expect, test } from "@playwright/test";

const data = process.env.E2E_DATA;
const password = "an invented password";

// The first account needs a code that only the server log has.
test("create the first account and sign in", async ({ page, request }) => {
  const ask = async (query, variables) => {
    const response = await request.post("/graphql", { data: { query, variables } });
    const body = await response.json();
    expect(body.errors).toBeUndefined();
    return body.data;
  };
  await ask("mutation { generateRegistrationCode { success } }");
  const log = await readFile(join(data, "logs", "combined.log"), "utf8");
  const code = log.match(/"msg":" {3}(\S+)"/)[1];
  await ask("mutation($in: RegisterInput!) { register(input: $in) { user { id } } }", {
    in: { username: "robin", password, registrationCode: code },
  });

  await page.goto("/");
  await page.getByLabel("Username").fill("robin");
  await page.getByLabel("Password", { exact: true }).fill(password);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(page.getByRole("button", { name: "Account menu" })).toBeVisible();
  // Two repos, so that the pages have something to show.
  const added = await page.request.post("/api/user/import-config", {
    headers: {
      Authorization: `Bearer ${await page.evaluate(() => localStorage.getItem("authToken"))}`,
    },
    data: {
      trackedApps: [
        {
          name: "Example web",
          source_type: "docker",
          image_name: "example/web",
          current_version: "1.2.0",
        },
        { name: "Example app", source_type: "github", github_repo: "example/app" },
      ],
    },
  });
  expect(added.ok()).toBe(true);
  // The welcome of a first visit would cover every page.
  await page.evaluate(() => localStorage.setItem("welcomeModalShown", "true"));
  await page.context().storageState({ path: join(data, "session.json") });
});
