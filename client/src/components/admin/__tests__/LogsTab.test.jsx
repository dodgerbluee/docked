import React from "react";
import { it, expect, vi, afterEach } from "vitest";
import { act, screen, render, fireEvent } from "@testing-library/react";
import LogsTab from "../LogsTab";
import { graphqlClient } from "../../../graphql/client";

vi.mock("../../../graphql/client", () => ({ graphqlClient: { query: vi.fn() } }));
afterEach(() => vi.useRealTimers());

it("tails Go JSON logs by byte offset newest first, until it is paused", async () => {
  vi.useFakeTimers();
  const read = (msg, fileSize) => ({
    toPromise: async () => ({
      data: {
        logs: {
          logs: JSON.stringify({ msg, level: "INFO", time: "2026-01-01T01:00:00Z" }),
          fileSize,
        },
      },
    }),
  });
  graphqlClient.query
    .mockReturnValueOnce(read("first", 70))
    .mockReturnValueOnce(read("second", 141));
  await act(async () => {
    render(<LogsTab />);
  });
  expect(screen.getByText("first")).toBeInTheDocument();
  await act(async () => vi.advanceTimersByTimeAsync(2000));
  expect(graphqlClient.query).toHaveBeenLastCalledWith(expect.anything(), { offset: 70 });
  expect(screen.getByText("second")).toBeInTheDocument();
  expect(screen.getAllByText(/^(first|second)$/).map((el) => el.textContent)).toEqual([
    "second",
    "first",
  ]);
  fireEvent.click(screen.getByRole("button", { name: "Pause" }));
  await act(async () => vi.advanceTimersByTimeAsync(6000));
  expect(graphqlClient.query).toHaveBeenCalledTimes(2);

  fireEvent.click(screen.getByText("Errors"));
  expect(screen.getByText("No errors in the last 500 lines.")).toBeInTheDocument();
});

it("says which request a line is about", async () => {
  const line = { msg: "request", level: "INFO", time: "2026-01-01T01:00:00Z" };
  const request = { method: "POST", path: "/graphql", operation: "AddWebhook", status: 200 };
  graphqlClient.query.mockReturnValue({
    toPromise: async () => ({
      data: { logs: { logs: JSON.stringify({ ...line, ...request }), fileSize: 70 } },
    }),
  });
  await act(async () => {
    render(<LogsTab />);
  });
  expect(screen.getByText("POST /graphql AddWebhook 200")).toBeInTheDocument();
});
