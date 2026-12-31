/**
 * Session-isolation tests for the account changes (were useUserSettings').
 *
 * A changed username hands back a NEW token that the caller installs, and a
 * changed password signs the device in again. Neither may survive a session
 * change that happened while the request was on its way.
 */
import { describe, it, expect, vi, beforeEach } from "vitest";
import { renderHook, act } from "@testing-library/react";

const mutationMock = vi.fn();
vi.mock("../../graphql/client", () => ({
  graphqlClient: { mutation: (...args) => mutationMock(...args) },
}));

import { useAccountActions } from "../useAccountActions";
import { clearAllCaches } from "../../utils/cacheRegistry";

function deferred() {
  let resolve;
  const promise = new Promise((r) => {
    resolve = r;
  });
  return { promise, resolve };
}

const op = (promise) => ({ toPromise: () => promise });

describe("useAccountActions session guards", () => {
  let callbacks;
  let actions;
  beforeEach(() => {
    vi.stubGlobal("localStorage", { getItem: () => null, setItem() {}, removeItem() {} });
    callbacks = {
      refreshAccount: vi.fn(),
      onUsernameUpdate: vi.fn(),
      onPasswordUpdateSuccess: vi.fn(),
      onSignOut: vi.fn(),
    };
    actions = renderHook(() => useAccountActions(callbacks)).result;
  });

  const during = async (start, data, meanwhile) => {
    const d = deferred();
    mutationMock.mockReturnValue(op(d.promise));
    const running = start();
    meanwhile?.();
    d.resolve({ data });
    await act(() => running);
  };
  const newSession = () => {
    clearAllCaches(); // sign out
    clearAllCaches(); // sign in
  };

  const profile = { updateProfile: { success: true, username: "bob", token: "T" } };
  it("does not install a token that lands after sign-out", async () => {
    await during(() => actions.current.updateProfile({ username: "bob" }), profile, newSession);
    expect(callbacks.onUsernameUpdate).not.toHaveBeenCalled();
    expect(callbacks.refreshAccount).not.toHaveBeenCalled();
  });

  it("installs the token of the live session", async () => {
    await during(() => actions.current.updateProfile({ username: "bob" }), profile);
    expect(callbacks.onUsernameUpdate).toHaveBeenCalledWith("bob", "T");
  });

  const password = { updatePassword: { success: true } };
  it("does not let a dead session's password change touch the new session", async () => {
    await during(() => actions.current.updatePassword("old", "new"), password, newSession);
    expect(callbacks.onPasswordUpdateSuccess).not.toHaveBeenCalled();
  });

  it("signs in again after a password change in the live session, once", async () => {
    await during(() => actions.current.updatePassword("old", "new"), password);
    expect(callbacks.onPasswordUpdateSuccess).toHaveBeenCalledExactlyOnceWith("new");
  });

  it("does not sign the new session out when an old account deletion lands", async () => {
    const deleted = { deleteAccount: { success: true } };
    await during(() => actions.current.deleteAccount("pw"), deleted, newSession);
    expect(callbacks.onSignOut).not.toHaveBeenCalled();
    await during(() => actions.current.deleteAccount("pw"), deleted);
    expect(callbacks.onSignOut).toHaveBeenCalledOnce();
  });

  it("rejects with the server's message", async () => {
    mutationMock.mockReturnValue(op(Promise.resolve({ error: { message: "Wrong password" } })));
    await expect(actions.current.updatePassword("old", "new")).rejects.toThrow("Wrong password");
    expect(callbacks.onPasswordUpdateSuccess).not.toHaveBeenCalled();
  });
});
