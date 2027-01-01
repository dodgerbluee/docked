import React from "react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import axios from "axios";
import AccountTab from "../AccountTab";
import { graphqlClient } from "../../../graphql/client";

vi.mock("../account/ProfilePicture", () => ({ default: () => null }));

vi.mock("../../../graphql/client", () => ({ graphqlClient: { mutation: vi.fn() } }));

const refreshAccount = vi.fn();
const show = (hasPassword, more) =>
  render(
    <MemoryRouter>
      <AccountTab
        account={{ username: "sam", hasPassword, ...more }}
        refreshAccount={refreshAccount}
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

describe("disconnecting single sign-on", () => {
  const answer = (result) =>
    graphqlClient.mutation.mockReturnValue({ toPromise: async () => result });
  const providers = (allowLocalLogin) =>
    vi.spyOn(axios, "get").mockResolvedValue({
      data: { providers: [{ name: "idp", displayName: "Home" }], allowLocalLogin },
    });
  const onlyWayIn = "This is the only way into your account, so it cannot be disconnected.";

  beforeEach(() => {
    vi.restoreAllMocks();
    graphqlClient.mutation.mockReset();
    refreshAccount.mockClear();
  });

  it("takes the password and stays open when it is wrong", async () => {
    providers(true);
    show(true, { ssoProvider: "idp" });
    await screen.findByText("Home");
    fireEvent.click(screen.getByRole("button", { name: "Disconnect" }));
    const dialog = screen.getByRole("dialog", { name: "Disconnect Home?" });
    const field = screen.getByLabelText(/^Current password/);
    expect(field).toBeRequired();
    expect(graphqlClient.mutation).not.toHaveBeenCalled();

    const message = "current password is incorrect";
    answer({ error: { message: `[GraphQL] ${message}`, graphQLErrors: [{ message }] } });
    fireEvent.change(field, { target: { value: "a guess" } });
    fireEvent.submit(dialog.querySelector("form"));
    expect(await screen.findByText(message)).toBeInTheDocument();
    expect(refreshAccount).not.toHaveBeenCalled();

    answer({ data: { disconnectSSO: { success: true } } });
    fireEvent.change(field, { target: { value: "mine" } });
    fireEvent.submit(dialog.querySelector("form"));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(graphqlClient.mutation.mock.calls.map((call) => call[1])).toEqual([
      { currentPassword: "a guess" },
      { currentPassword: "mine" },
    ]);
    expect(refreshAccount).toHaveBeenCalledOnce();
  });

  it("is not offered while password sign-in is off", async () => {
    providers(false);
    show(true, { ssoProvider: "idp" });
    expect(await screen.findByText(onlyWayIn)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Disconnect" })).toBeDisabled();
  });

  it("is still offered to an instance admin then", async () => {
    providers(false);
    show(true, { ssoProvider: "idp", instanceAdmin: true });
    await screen.findByText("Home");
    expect(screen.getByRole("button", { name: "Disconnect" })).toBeEnabled();
  });
});
