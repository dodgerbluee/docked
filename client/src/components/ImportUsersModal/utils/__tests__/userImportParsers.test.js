import { it, expect } from "vitest";
import { parseUserImportFile } from "../userImportParsers";

it("puts instance admins first, since the first account sets up the server", () => {
  const { data } = parseUserImportFile(
    JSON.stringify({
      users: [{ username: "sam" }, { username: "robin", instanceAdmin: true }, { username: "kim" }],
    })
  );
  expect(data.users.map((u) => u.username)).toEqual(["robin", "sam", "kim"]);
});
