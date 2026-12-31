import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { createMemoryRouter, Link, RouterProvider } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import FormModal from "../ui/FormModal";
import LeaveGuard from "../ui/LeaveGuard";

const form = (props) => (
  <FormModal title="Edit thing" isDirty onClose={vi.fn()} onSubmit={vi.fn()} {...props}>
    <label htmlFor="thing">Thing</label>
    <input id="thing" defaultValue="typed" />
  </FormModal>
);

describe("FormModal", () => {
  it("asks before it drops unsaved changes", () => {
    const onClose = vi.fn();
    render(form({ onClose }));
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Keep editing" }));
    expect(screen.queryByText("Discard changes?")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    fireEvent.click(screen.getByRole("button", { name: "Discard changes" }));
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("closes at once when nothing was changed", () => {
    const onClose = vi.fn();
    render(form({ onClose, isDirty: false }));
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("cannot be left while saving, and keeps the values when it fails", async () => {
    let fail;
    const onClose = vi.fn();
    const onSubmit = () => new Promise((_, reject) => (fail = reject));
    render(form({ onClose, onSubmit }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.getByRole("button", { name: "Saving…" }).disabled).toBe(true);
    fireEvent.keyDown(document.activeElement, { key: "Escape" });
    expect(screen.queryByText("Discard changes?")).toBeNull();
    await act(async () => fail(new Error("The name is taken.")));
    expect(screen.getByText("The name is taken.")).toBeTruthy();
    expect(screen.getByLabelText("Thing").value).toBe("typed");
    expect(onClose).not.toHaveBeenCalled();
  });
});

describe("LeaveGuard", () => {
  it("asks before another page replaces a half-filled form", async () => {
    const router = createMemoryRouter([
      {
        path: "/",
        element: (
          <>
            <LeaveGuard />
            <Link to="/other">Other page</Link>
            {form()}
          </>
        ),
      },
      { path: "/other", element: <p>Another page</p> },
    ]);
    render(<RouterProvider router={router} />);
    await act(async () => router.navigate("/other"));
    expect(router.state.location.pathname).toBe("/");
    fireEvent.click(screen.getByRole("button", { name: "Discard changes" }));
    expect(await screen.findByText("Another page")).toBeTruthy();
  });
});
