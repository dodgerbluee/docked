import React from "react";
import { afterEach, beforeEach, it, expect, vi } from "vitest";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import axios from "axios";
import { graphqlClient } from "../../graphql/client";
import AppsPage, { clearAppsPageCache } from "../AppsPage";

vi.mock("axios", () => ({ default: { get: vi.fn() } }));
vi.mock("../../graphql/client", () => ({
  graphqlClient: {
    mutation: vi.fn(),
    query: (_, args) => ({
      toPromise: async () => ({
        data: {
          previewAppIntent: {
            items: (args?.policy?.runnerIds || []).flatMap((runnerId) =>
              data[runnerId].map((a) => ({
                runnerId,
                runner: runnerId === 1 ? "media" : "core",
                name: a.name,
                status: "eligible",
                operation: "apply",
              }))
            ),
          },
          runners: [
            { id: "1", name: "media", enabled: true },
            { id: "2", name: "core", enabled: true },
          ],
        },
      }),
    }),
  },
}));
vi.mock("../../components/ui/MobileDrawer", () => ({ default: () => null }));
const update = {
  name: "apply",
  label: "Install update",
  bulkAction: "upgrade",
  command: "update.sh",
};
const restart = { name: "restart", bulkAction: "restart" };
const app = (name, operations = [update, restart]) => ({
  name,
  operations,
  currentVersion: "1.0.0",
  latestVersion: "2.0.0",
});
const data = {
  1: [
    app("Video"),
    app("Busy", [{ ...update, active: true }]),
    app("Other", [restart]),
    app("Ambiguous", [update, { ...update, name: "update" }]),
    { ...app("Current"), latestVersion: "1.0.0" },
  ],
  2: [app("Video"), app("Video library")],
};
beforeEach(() => {
  clearAppsPageCache();
  vi.stubGlobal("matchMedia", () => ({
    matches: false,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }));
  vi.stubGlobal("localStorage", { getItem: () => "test" });
  axios.get.mockImplementation(async (url) => ({
    data: { apps: data[url.includes("/1/") ? 1 : 2] },
  }));
  vi.stubGlobal("fetch", vi.fn());
});
afterEach(() => vi.unstubAllGlobals());
const button = (name) => screen.getByRole("button", { name });
async function enter() {
  render(<AppsPage />);
  await screen.findByText("Video library");
  expect(screen.queryByLabelText("Bulk action")).toBeNull();
  fireEvent.click(button("Bulk actions"));
}
it("selects eligible updates, keeps runner identities distinct and restores single actions on cancel", async () => {
  await enter();
  expect(screen.queryByText("Current")).toBeNull();
  expect(screen.getByText("3 selected")).toBeInTheDocument();
  for (const name of ["Busy", "Other", "Ambiguous"])
    expect(screen.getByLabelText("Select " + name + " on media")).toBeDisabled();
  fireEvent.click(screen.getByLabelText("Select Video on core"));
  expect(screen.getByLabelText("Select Video on media")).toBeChecked();
  fireEvent.click(button("Review 2 apps →"));
  expect(screen.getByText("Skipped (4)")).toBeInTheDocument();
  fireEvent.click(button("Back"));
  expect(screen.getByLabelText("Select Video on core")).not.toBeChecked();
  fireEvent.change(screen.getByLabelText("Bulk action"), { target: { value: "restart" } });
  expect(screen.getByLabelText("Select Other on media")).toBeChecked();
  const search = screen.getByPlaceholderText("Search apps...");
  fireEvent.change(search, { target: { value: "missingapp" } });
  expect(button("Review 0 apps →")).toBeDisabled();
  fireEvent.change(search, { target: { value: "" } });
  expect(screen.getByLabelText("Bulk action")).toHaveValue("restart");
  fireEvent.click(screen.getByLabelText("Select all eligible"));
  expect(button("Review 0 apps →")).toBeDisabled();
  fireEvent.click(button("Cancel"));
  expect(screen.queryByLabelText("Bulk action")).toBeNull();
  expect(screen.getAllByRole("button", { name: "Install update" }).length).toBeGreaterThan(0);
  expect(fetch).not.toHaveBeenCalled();
});
it("submits only the filtered and confirmed targets and streams separate results", async () => {
  const lines = [
    { index: 1, event: "started" },
    { index: 0, event: "started" },
    { index: 1, event: "log", data: "library output" },
    { index: 0, event: "rejected", data: "App changed" },
    { index: 1, event: "done", data: '{"exitCode":0}' },
  ]
    .map((event) => JSON.stringify(event) + "\n")
    .join("");
  fetch.mockResolvedValue(new Response(lines));
  await enter();
  fireEvent.click(screen.getByLabelText("Filter by core"));
  fireEvent.change(screen.getByPlaceholderText("Search apps..."), { target: { value: "Video" } });
  fireEvent.click(button("Review 2 apps →"));
  expect(fetch).not.toHaveBeenCalled();
  fireEvent.click(button("Run Upgrade (2)"));
  await waitFor(() => expect(fetch).toHaveBeenCalledOnce());
  const [url, opts] = fetch.mock.calls[0];
  expect(url).toMatch(/\/api\/runners\/apps\/batch$/);
  expect(JSON.parse(opts.body)).toEqual({
    action: "upgrade",
    targets: ["Video", "Video library"].map((name) => ({
      runnerId: 2,
      app: name,
      operation: "apply",
      command: "update.sh",
    })),
  });
  await screen.findByText("App changed");
  fireEvent.click(within(screen.getByRole("dialog")).getByText(/core · Video library/));
  expect(screen.getByText("library output")).toBeInTheDocument();
  expect(screen.queryByLabelText("Bulk action")).toBeNull();
});
it("keeps individual SSE operations working", async () => {
  fetch.mockResolvedValue(
    new Response('event: log\ndata: single output\n\nevent: done\ndata: {"exitCode":0}\n\n')
  );
  render(<AppsPage />);
  await screen.findByText("Video library");
  fireEvent.click(screen.getAllByRole("button", { name: "Install update" })[0]);
  fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: /^Run/ }));
  await screen.findByText("single output");
  expect(fetch.mock.calls[0][0]).toMatch(/\/1\/apps\/Video\/operations\/apply\/run$/);
});

it("creates a dry-run app intent from the reviewed runner and app pairs only", async () => {
  graphqlClient.mutation.mockReturnValue({
    toPromise: async () => ({ data: { createIntent: { id: "7" } } }),
  });
  await enter();
  fireEvent.click(screen.getByLabelText("Select Video on core"));
  fireEvent.click(button("Create intent"));
  fireEvent.change(screen.getByLabelText("Intent name"), { target: { value: "Nightly updates" } });
  await screen.findByText(/2 eligible/);
  expect(screen.getByLabelText("Dry run mode")).toBeChecked();
  fireEvent.click(button("Review intent"));
  expect(graphqlClient.mutation).not.toHaveBeenCalled();
  fireEvent.click(button("Create dry-run intent"));
  await screen.findByText("Created Nightly updates in Intents.");
  expect(graphqlClient.mutation.mock.calls[0][1].input).toMatchObject({
    dryRun: true,
    scheduleType: "SCHEDULED",
    appPolicy: {
      scope: "selected",
      runnerIds: [1, 2],
      action: "upgrade",
      updatesOnly: true,
      apps: [
        { runnerId: 1, name: "Video" },
        { runnerId: 2, name: "Video library" },
      ],
    },
  });
  expect(fetch).not.toHaveBeenCalled();
});
it("says when a latest version could not be checked instead of implying there are no updates", async () => {
  const unchecked = {
    ...app("Radio"),
    latestVersion: null,
    latestVersionError: "GitHub API rate limit reached",
  };
  axios.get.mockImplementation(async (url) => ({
    data: { apps: url.includes("/1/") ? [unchecked] : [] },
  }));
  render(<AppsPage />);
  await screen.findByText("No apps with pending updates.");
  expect(screen.getByRole("status").textContent).toContain(
    "latest version of Radio: GitHub API rate limit reached"
  );
});
