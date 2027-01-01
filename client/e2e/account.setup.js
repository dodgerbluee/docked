import { readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { DatabaseSync } from "node:sqlite";
import { expect, test } from "@playwright/test";

const data = process.env.E2E_DATA;
const password = "an invented password";

async function send(request, headers, query, variables) {
  const response = await request.post("/graphql", { headers, data: { query, variables } });
  const body = await response.json();
  expect(body.errors).toBeUndefined();
  return body.data;
}

// The first account needs a code that only the server log has.
test("create the first account and sign in", async ({ page, request }) => {
  const ask = (query, variables) => send(request, {}, query, variables);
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
  await connectPeople(page);
  const providers = await page.request.get("/api/auth/oauth/providers");
  await writeFile(join(data, "providers.json"), await providers.body());
  // The welcome of a first visit would cover every page.
  await page.evaluate(() => localStorage.setItem("welcomeModalShown", "true"));
  await page.context().storageState({ path: join(data, "session.json") });
});

// Three providers and two people who are connected to two of them. Connecting
// takes a real provider, so those rows are written to the database.
async function connectPeople(page) {
  const token = await page.evaluate(() => localStorage.getItem("authToken"));
  const ask = (query, variables) =>
    send(page.request, { Authorization: `Bearer ${token}` }, query, variables);
  for (const displayName of ["Home login", "Work", "Club"]) {
    await ask(
      "mutation($in: CreateSSOProviderInput!) { createSSOProvider(input: $in) { success } }",
      {
        in: {
          displayName,
          providerType: "generic_oidc",
          clientId: "invented",
          clientSecret: "invented",
          issuerUrl: `https://${displayName.toLowerCase().replace(" ", "-")}.example.com`,
          currentPassword: password,
        },
      }
    );
  }
  await ask("mutation($in: CreateUserInput!) { createUser(input: $in) { id } }", {
    in: { username: "kim", password, currentPassword: password },
  });
  const database = new DatabaseSync(join(data, "users.db"), { timeout: 5000 });
  database.exec(`INSERT INTO sso_connections (user_id, provider_id, issuer, subject, connected_at)
    SELECT u.id, p.id, p.issuer_url, u.username, CASE p.display_name WHEN 'Work' THEN CURRENT_TIMESTAMP END
    FROM users u, oauth_providers p WHERE p.display_name != 'Club'`);
  database.close();
}
