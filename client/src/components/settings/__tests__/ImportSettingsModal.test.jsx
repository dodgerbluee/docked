import React from "react";
import { beforeEach, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import axios from "axios";
import ImportSettingsModal from "../ImportSettingsModal";
import { toast } from "../../../utils/toast";

const choose = (text) => {
  const file = new File([text], "docked.json", { type: "application/json" });
  file.text = async () => text;
  fireEvent.change(screen.getByLabelText("Settings file"), { target: { files: [file] } });
  fireEvent.click(screen.getByRole("button", { name: "Import" }));
};

beforeEach(() => vi.restoreAllMocks());

it("sends the file and says what is still missing", async () => {
  const post = vi.spyOn(axios, "post").mockResolvedValue({
    data: { appsAdded: 2, appsKnown: 1, sourcesLeftOut: 1, webhooksLeftOut: 0 },
  });
  const success = vi.spyOn(toast, "success").mockImplementation(() => {});
  const onClose = vi.fn();
  render(<ImportSettingsModal onClose={onClose} />);
  choose('{"trackedApps":[]}');
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(post.mock.calls[0][1]).toEqual({ trackedApps: [] });
  expect(success).toHaveBeenCalledWith(
    "Settings imported. 2 repos added, 1 already there. Add 1 source again yourself."
  );
});

it("stays open with the reason when the file is not a settings file", async () => {
  const post = vi.spyOn(axios, "post").mockRejectedValue({
    response: { data: { error: "This is not a settings file from Docked." } },
  });
  const onClose = vi.fn();
  render(<ImportSettingsModal onClose={onClose} />);
  choose("not json");
  expect(await screen.findByText(/could not be read/)).toBeInTheDocument();
  expect(post).not.toHaveBeenCalled();
  choose("{}");
  expect(await screen.findByText("This is not a settings file from Docked.")).toBeInTheDocument();
  expect(onClose).not.toHaveBeenCalled();
});
