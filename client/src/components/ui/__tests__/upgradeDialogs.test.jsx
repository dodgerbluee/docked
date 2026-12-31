import React from "react";
import { it, expect, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import UpgradeProgressModal from "../UpgradeProgressModal";
import BatchUpgradeProgressModal from "../BatchUpgradeProgressModal";

const container = (id) => ({ id, name: id, stackName: "shop", runnerId: 1, state: "running" });
const all = ["web", "db", "cache"].map(container);
const rest = { isOpen: true, onClose: vi.fn(), onConfirm: vi.fn(), allContainers: all };

it("says which other containers of the stack restart", () => {
  const { unmount } = render(
    <UpgradeProgressModal {...rest} container={all[0]} containerName="web" />
  );
  expect(screen.getByText("cache, db")).toBeInTheDocument();
  unmount();
  render(<BatchUpgradeProgressModal {...rest} containers={all.slice(0, 2)} />);
  expect(screen.getByText(/in the same stack and restarts too/)).toHaveTextContent("cache");
});
