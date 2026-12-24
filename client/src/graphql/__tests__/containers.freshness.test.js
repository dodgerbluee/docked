import { expect, it, vi } from "vitest";
import { mapGqlContainer } from "../containers";
import { buildContainersBySource } from "../../utils/containerHelpers";
vi.mock("../client", () => ({ graphqlClient: {} }));

it("shows pending deployments in All without classifying them as updates or current", () => {
  const item = (name, imageInfo) =>
    mapGqlContainer({ dockerContainerId: name, name, source: { id: "7" }, imageInfo });
  const pending = item("pending", {
    registryPending: true,
    hasUpdate: true,
    lastChecked: "2026-01-01",
  });
  const current = item("current", { hasUpdate: false });
  const outdated = item("outdated", { hasUpdate: true });
  const source = buildContainersBySource([pending, current, outdated])["runner:7"];
  expect(pending.lastChecked).toBeNull();
  expect(source.containers).toEqual([pending, current, outdated]);
  expect(source.upToDate).toEqual([current]);
  expect(source.withUpdates).toEqual([outdated]);
});
