import React from "react";
import { it, expect, vi } from "vitest";
import { screen, render, fireEvent, waitFor } from "@testing-library/react";
import AppIntentForm from "../AppIntentForm";

vi.mock("../../../graphql/client", () => ({
  graphqlClient: {
    query: (_, args) => ({
      toPromise: async () => ({
        data: {
          runners: [{ id: "7", name: "host", enabled: true }],
          previewAppIntent: {
            items: ["One", "Two"].map((name) => ({
              runnerId: 7,
              runner: "host",
              name,
              operation: args?.policy?.action,
              status: "eligible",
            })),
          },
        },
      }),
    }),
  },
}));

it("keeps future apps in scope and applies explicit exclusions to a scheduled backup", async () => {
  const onSubmit = vi.fn(async () => ({ success: true }));
  render(<AppIntentForm onSubmit={onSubmit} onCancel={() => {}} />);
  fireEvent.change(screen.getByLabelText("Intent name"), { target: { value: "Weekly backups" } });
  fireEvent.click(screen.getByRole("button", { name: /backup/i }));
  fireEvent.click(await screen.findByLabelText("host"));
  fireEvent.click(await screen.findByLabelText("Two · host"));
  expect(screen.getByText(/1 eligible/)).toBeInTheDocument();
  expect(screen.queryByText("When a scan finds a new update")).toBeNull();
  fireEvent.change(screen.getByLabelText("Frequency"), { target: { value: "0 3 * * 0" } });
  fireEvent.click(screen.getByLabelText("Dry run mode"));
  fireEvent.click(screen.getByText("Review intent"));
  expect(onSubmit).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("Create live intent"));
  await waitFor(() => expect(onSubmit).toHaveBeenCalledTimes(1));
  expect(onSubmit.mock.calls[0][0]).toMatchObject({
    dryRun: false,
    scheduleType: "SCHEDULED",
    scheduleCron: "0 3 * * 0",
    appPolicy: {
      runnerIds: [7],
      scope: "all",
      action: "backup",
      exclude: [{ runnerId: 7, name: "Two" }],
      updatesOnly: false,
    },
  });
});
