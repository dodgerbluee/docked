import React from "react";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import axios from "axios";
import Login from "../Login";

vi.mock("../../graphql/client", () => ({
  graphqlClient: { query: () => ({ toPromise: () => Promise.resolve({ data: null }) }) },
}));

const failed = /Other ways to sign in could not be loaded/;

describe("the sign-in page", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("says when the providers could not be loaded, and tries again", async () => {
    const get = vi.spyOn(axios, "get").mockRejectedValueOnce({ response: { status: 429 } });
    render(<Login onLogin={vi.fn()} />);
    expect(await screen.findByText(failed)).toBeInTheDocument();
    expect(screen.getByLabelText("Password")).toBeInTheDocument();

    get.mockResolvedValue({
      data: { allowLocalLogin: false, providers: [{ name: "idp", displayName: "Home" }] },
    });
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByRole("button", { name: "Sign in with Home" })).toBeInTheDocument();
    expect(screen.queryByText(failed)).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Password")).not.toBeInTheDocument();
  });

  it("says nothing when there are no providers", async () => {
    const get = vi.spyOn(axios, "get").mockResolvedValue({ data: { providers: [] } });
    render(<Login onLogin={vi.fn()} />);
    await waitFor(() => expect(get).toHaveBeenCalled());
    await waitFor(() => expect(screen.queryByText(failed)).not.toBeInTheDocument());
    expect(screen.getByLabelText("Password")).toBeInTheDocument();
  });
});
