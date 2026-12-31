import { it, expect } from "vitest";
import { alsoRestarted } from "../stackRestarts";

const c = (id, stackName, more = {}) => ({
  id,
  name: id,
  stackName,
  runnerId: 1,
  state: "running",
  ...more,
});
const web = c("web", "shop");
const all = [
  web,
  c("db", "shop"),
  c("cache", "shop"),
  c("old", "shop", { state: "exited" }),
  c("other", "blog"),
  c("alone", null),
  c("twin", "shop", { runnerId: 2 }),
];

it("names the running containers of the same stack and runner", () => {
  expect(alsoRestarted([web], all)).toEqual(["cache", "db"]);
  expect(alsoRestarted([web, all[1]], all)).toEqual(["cache"]);
});

it("names nobody for a container without a stack or on a shared network", () => {
  expect(alsoRestarted([all[5]], all)).toEqual([]);
  expect(alsoRestarted([{ ...web, usesNetworkMode: true }], all)).toEqual([]);
});
