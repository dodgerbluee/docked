import React from "react";
import { expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import AppIntentCard from "../AppIntentCard";

const intent = {
  id: "1",
  name: "Nightly",
  enabled: true,
  dryRun: false,
  scheduleType: "IMMEDIATE",
  appPolicy: { action: "update", scope: "all", runnerIds: ["1"] },
};
const show = (props) => {
  const nothing = vi.fn();
  render(
    <AppIntentCard
      intent={intent}
      onToggle={nothing}
      onEdit={nothing}
      onDelete={nothing}
      onDryRun={nothing}
      onExecute={nothing}
      fetchExecutions={nothing}
      {...props}
    />
  );
};

it("keeps the question open, busy, until the run has started, and says why it has not", async () => {
  let answer;
  const onExecute = vi.fn(() => new Promise((resolve) => (answer = resolve)));
  const fetchExecutions = vi.fn().mockResolvedValue({ executions: [] });
  show({ onExecute, fetchExecutions });
  fireEvent.click(screen.getByRole("button", { name: "Run now" }));
  fireEvent.click(screen.getByRole("button", { name: "Run update" }));
  expect(await screen.findByRole("button", { name: "Starting…" })).toBeDisabled();
  answer({ success: false, error: "The runner is offline" });
  expect(await screen.findByText("The runner is offline")).toBeInTheDocument();

  fireEvent.click(screen.getByRole("button", { name: "Run update" }));
  await screen.findByRole("button", { name: "Starting…" });
  answer({ success: true });
  expect(await screen.findByText("No executions yet.")).toBeInTheDocument();
  expect(onExecute).toHaveBeenCalledTimes(2);
});

it("offers to load the history again", async () => {
  const fetchExecutions = vi
    .fn()
    .mockResolvedValueOnce({ success: false, error: "no connection" })
    .mockResolvedValueOnce({ success: true, executions: [] });
  show({ fetchExecutions });
  fireEvent.click(screen.getByRole("button", { name: "History" }));
  expect(await screen.findByText(/no connection/)).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  expect(await screen.findByText("No executions yet.")).toBeInTheDocument();
});
