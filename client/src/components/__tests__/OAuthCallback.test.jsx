import React from "react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import axios from "axios";
import OAuthCallback from "../OAuthCallback";

vi.mock("../../utils/session", () => ({ beginSession: async () => "session.invented" }));

const show = (search = "") => {
  const onLogin = vi.fn();
  render(
    <MemoryRouter initialEntries={[`/auth/oauth/complete${search}`]}>
      <OAuthCallback onLogin={onLogin} />
    </MemoryRouter>
  );
  return onLogin;
};

const fails = (status, error) => ({ response: { status, data: { error } } });

describe("coming back from a sign-in provider", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.stubGlobal("localStorage", { setItem: vi.fn(), removeItem: vi.fn() });
  });

  it("connects the account the server names, never one from the address", async () => {
    vi.spyOn(axios, "get").mockResolvedValue({ data: { username: "sam", provider: "Home" } });
    const post = vi
      .spyOn(axios, "post")
      .mockRejectedValueOnce(fails(401, "Incorrect password"))
      .mockResolvedValueOnce({ data: { token: "t", username: "sam", role: "Member" } });
    const onLogin = show("?linkRequired=true&linkToken=from-someone-else&username=mallory");

    const field = await screen.findByLabelText(/^Password for sam/);
    expect(screen.queryByText(/mallory/)).toBeNull();
    fireEvent.change(field, { target: { value: "a guess" } });
    fireEvent.click(screen.getByRole("button", { name: "Connect" }));
    expect(await screen.findByText("Incorrect password")).toBeInTheDocument();
    expect(onLogin).not.toHaveBeenCalled();

    fireEvent.change(field, { target: { value: "the password" } });
    fireEvent.click(screen.getByRole("button", { name: "Connect" }));
    await waitFor(() =>
      expect(onLogin).toHaveBeenCalledWith("session.invented", "sam", "Member", undefined)
    );
    expect(post).toHaveBeenLastCalledWith(expect.stringContaining("/api/auth/oauth/link"), {
      password: "the password",
    });
  });

  it("says so when there is nothing to connect in this browser", async () => {
    vi.spyOn(axios, "get").mockRejectedValue(fails(400, "This connection has expired."));
    show();
    expect(await screen.findByRole("alert")).toHaveTextContent("This connection has expired.");
    expect(screen.queryByLabelText(/Password/)).toBeNull();
  });

  it("forgets the pending connection on Cancel", async () => {
    vi.spyOn(axios, "get").mockResolvedValue({ data: { username: "sam", provider: "Home" } });
    const del = vi.spyOn(axios, "delete").mockResolvedValue({});
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    expect(del).toHaveBeenCalledWith(expect.stringContaining("/api/auth/oauth/link"));
  });

  it("keeps the reason of a refusal on the page", async () => {
    show("?error=Ask%20an%20admin%20to%20set%20one.");
    expect(await screen.findByRole("alert")).toHaveTextContent("Ask an admin to set one.");
    expect(screen.getByRole("button", { name: "Back to sign in" })).toBeInTheDocument();
  });
});
