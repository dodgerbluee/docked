import React from "react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import axios from "axios";
import AccountTab from "../AccountTab";

vi.mock("../account/ProfilePicture", () => ({ default: () => null }));

const show = (hasPassword) =>
  render(
    <MemoryRouter>
      <AccountTab
        account={{ username: "sam", hasPassword }}
        refreshAccount={vi.fn()}
        onAvatarChange={vi.fn()}
        onUsernameUpdate={vi.fn()}
        onPasswordUpdateSuccess={vi.fn()}
        onSignOut={vi.fn()}
      />
    </MemoryRouter>
  );

describe("connecting single sign-on", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.spyOn(axios, "get").mockResolvedValue({
      data: { providers: [{ name: "idp", displayName: "Home" }] },
    });
  });

  it.each(["The current password is incorrect.", "Too many tries. Try again in a few minutes."])(
    "asks for the password and keeps the modal open: %s",
    async (error) => {
      const post = vi.spyOn(axios, "post").mockRejectedValue({ response: { data: { error } } });
      show(true);
      fireEvent.click(await screen.findByRole("button", { name: "Connect" }));
      expect(post).not.toHaveBeenCalled();
      const dialog = screen.getByRole("dialog");
      const field = screen.getByLabelText(/^Current password/);
      expect(field).toBeRequired();
      fireEvent.change(field, { target: { value: "a guess" } });
      fireEvent.submit(dialog.querySelector("form"));
      expect(await screen.findByText(error)).toBeInTheDocument();
      expect(post).toHaveBeenCalledWith(expect.stringContaining("/api/auth/oauth/connect"), {
        provider: "idp",
        currentPassword: "a guess",
      });
      expect(screen.getByRole("dialog")).toBeInTheDocument();
    }
  );

  it("sends an account without a password to an admin", async () => {
    show(false);
    expect(await screen.findByRole("button", { name: "Connect" })).toBeDisabled();
    expect(screen.getByText("Ask an admin to set a password for you first.")).toBeInTheDocument();
  });
});
