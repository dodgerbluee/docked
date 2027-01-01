import React from "react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { act, render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import axios from "axios";
import AccountTab from "../AccountTab";
import { graphqlClient } from "../../../graphql/client";
import { formatDate } from "../../../utils/batchFormatters";

vi.mock("../account/ProfilePicture", () => ({ default: () => null }));

vi.mock("../../../graphql/client", () => ({ graphqlClient: { mutation: vi.fn() } }));

const home = { provider: "idp", displayName: "Home", enabled: true };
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
      fireEvent.click(await screen.findByRole("button", { name: "Connect Home" }));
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

  it("says when the providers could not be loaded, and tries again", async () => {
    const loaded = axios.get.getMockImplementation();
    axios.get.mockRejectedValue(new Error("429"));
    show(true, { ssoConnections: [{ ...home, provider: "work", displayName: "Work" }] });
    expect(await screen.findByText(/could not be loaded/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Disconnect Work" })).toBeInTheDocument();
    axios.get.mockImplementation(loaded);
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByRole("button", { name: "Connect Home" })).toBeInTheDocument();
    expect(screen.queryByText(/could not be loaded/)).not.toBeInTheDocument();
  });

  it("sends an account without a password to an admin", async () => {
    show(false);
    expect(await screen.findByRole("button", { name: "Connect Home" })).toBeDisabled();
    expect(screen.getByText("Ask an admin to set a password for you first.")).toBeInTheDocument();
  });
});

describe("the providers of an account", () => {
  const answer = (providers) =>
    vi.spyOn(axios, "get").mockResolvedValue({ data: { providers, allowLocalLogin: true } });
  const section = () => screen.queryByRole("region", { name: "Single sign-on" });
  const rows = () =>
    within(screen.getByRole("table"))
      .getAllByRole("row")
      .slice(1)
      .map((row) =>
        within(row)
          .getAllByRole("cell")
          .map((cell) => cell.textContent)
      );
  beforeEach(() => vi.restoreAllMocks());

  it("are a table, with Connect for the rest", async () => {
    answer([
      { name: "idp", displayName: "Home" },
      { name: "work", displayName: "Work" },
      { name: "third", displayName: "Third" },
    ]);
    const connectedAt = "2026-05-01T10:00:00Z";
    show(true, {
      ssoConnections: [
        home,
        {
          provider: "old",
          displayName: "Old",
          enabled: false,
          connectedAt,
          lastUsedAt: connectedAt,
        },
      ],
    });
    expect(await screen.findByRole("button", { name: "Connect Work" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Connect Third" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Connect Home" })).toBeNull();
    expect(rows()).toEqual([
      ["Home", "Before this was recorded", "Not yet", "Disconnect"],
      ["OldOff", formatDate(connectedAt), formatDate(connectedAt), "Disconnect"],
    ]);
  });

  it("say so when nothing is connected", async () => {
    answer([{ name: "idp", displayName: "Home" }]);
    show(true);
    expect(await screen.findByText("You have not connected any yet.")).toBeInTheDocument();
  });

  it("are left out when there are none", async () => {
    answer([]);
    await act(async () => show(true));
    expect(section()).toBeNull();
  });
});

describe("disconnecting single sign-on", () => {
  const answer = (result) =>
    graphqlClient.mutation.mockReturnValue({ toPromise: async () => result });
  const providers = (allowLocalLogin) =>
    vi.spyOn(axios, "get").mockResolvedValue({
      data: { providers: [{ name: "idp", displayName: "Home" }], allowLocalLogin },
    });
  const onlyWayIn = "Signing in with a password is turned off, so you can’t disconnect these.";

  beforeEach(() => {
    vi.restoreAllMocks();
    graphqlClient.mutation.mockReset();
    refreshAccount.mockClear();
  });

  it("takes the password and stays open when it is wrong", async () => {
    providers(true);
    show(true, { ssoConnections: [home] });
    await screen.findByText("Home");
    fireEvent.click(screen.getByRole("button", { name: "Disconnect Home" }));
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
      { provider: "idp", currentPassword: "a guess" },
      { provider: "idp", currentPassword: "mine" },
    ]);
    expect(refreshAccount).toHaveBeenCalledOnce();
  });

  it("is not offered while password sign-in is off", async () => {
    providers(false);
    show(true, { ssoConnections: [home] });
    expect(await screen.findByText(onlyWayIn)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Disconnect Home" })).toBeDisabled();
  });

  it("is still offered to an instance admin then", async () => {
    providers(false);
    show(true, { ssoConnections: [home], instanceAdmin: true });
    await screen.findByText("Home");
    expect(screen.getByRole("button", { name: "Disconnect Home" })).toBeEnabled();
  });
});
