/**
 * Session-isolation regression tests for useUserCreation's bootstrap login.
 *
 * When the wizard creates the first instance admin it logs in with the
 * credentials it just set and writes them straight into localStorage. That is
 * a real session transition: it must not happen for a session that died while
 * the request was in flight, and it must reset the graphql client + caches
 * the same way useAuth.handleLogin does.
 */
import { describe, it, expect, vi, beforeEach } from "vitest";
import { renderHook, act } from "@testing-library/react";

beforeEach(() => {
  const store = new Map();
  vi.stubGlobal("localStorage", {
    getItem: (k) => (store.has(k) ? store.get(k) : null),
    setItem: (k, v) => store.set(k, String(v)),
    removeItem: (k) => store.delete(k),
  });
});

const createPostMock = vi.fn();
const loginPostMock = vi.fn();
vi.mock("axios", () => ({
  default: {
    post: (...args) => loginPostMock(...args),
    create: () => ({
      defaults: { headers: { common: {} } },
      post: (...args) => createPostMock(...args),
    }),
  },
}));

const resetClientMock = vi.fn();
vi.mock("../../../../graphql/client", () => ({
  resetGraphQLClient: () => resetClientMock(),
}));

import { useUserCreation } from "../useUserCreation";
import { clearAllCaches, getSessionGeneration } from "../../../../utils/cacheRegistry";

function deferred() {
  let resolve;
  const promise = new Promise((r) => {
    resolve = r;
  });
  return { promise, resolve };
}

function setup(extra = {}) {
  const currentUser = { username: "owner", instanceAdmin: true };
  return renderHook(() =>
    useUserCreation({
      currentUser,
      userPasswords: { owner: "pw-123" },
      userCredentials: {},
      userSkippedSteps: {},
      verificationStatus: { owner: true },
      verificationInputTokens: {},
      setImporting: vi.fn(),
      setError: vi.fn(),
      setImportedUsers: vi.fn(),
      setImportErrors: vi.fn(),
      setVerificationTokens: vi.fn(),
      ...extra,
    })
  );
}

describe("useUserCreation bootstrap login", () => {
  beforeEach(() => {
    resetClientMock.mockClear();
    loginPostMock.mockReset();
    createPostMock.mockReset();
  });

  it("does not install bootstrap credentials for a session that died mid-request", async () => {
    const d = deferred();
    createPostMock.mockReturnValue(d.promise);
    loginPostMock.mockResolvedValue({
      data: { success: true, token: "TOKEN-A", role: "Administrator" },
    });

    const { result } = setup();

    let run;
    act(() => {
      run = result.current.createUserWithConfig();
    });

    // Logout + login of a different account while the create is in flight.
    act(() => {
      clearAllCaches();
    });

    d.resolve({ data: { success: true } });
    await act(async () => {
      await run;
    });

    expect(localStorage.getItem("authToken")).toBeNull();
    expect(localStorage.getItem("userRole")).toBeNull();
    expect(resetClientMock).not.toHaveBeenCalled();
  });

  it("installs bootstrap credentials and mirrors handleLogin for the live session", async () => {
    createPostMock.mockResolvedValue({ data: { success: true } });
    // The login's token is exchanged for a cookie session; only its marker is kept.
    loginPostMock.mockImplementation(async (url) =>
      url.endsWith("/api/auth/session")
        ? { data: { session: "session.a" } }
        : {
            data: { success: true, token: "TOKEN-A", role: "Administrator", instanceAdmin: true },
          }
    );

    const genBefore = getSessionGeneration();
    const { result } = setup();

    await act(async () => {
      await result.current.createUserWithConfig();
    });

    expect(loginPostMock.mock.calls.map(([url]) => url)).toEqual([
      expect.stringContaining("/api/auth/login"),
      expect.stringContaining("/api/auth/session"),
    ]);
    expect(loginPostMock.mock.calls[1][2].headers.Authorization).toBe("Bearer TOKEN-A");
    expect(localStorage.getItem("authToken")).toBe("session.a");
    expect(localStorage.getItem("userRole")).toBe("Administrator");
    // Mirrors useAuth.handleLogin: fresh urql+graphql-ws pair and a fresh
    // cache generation before the credentials go in.
    expect(resetClientMock).toHaveBeenCalledTimes(1);
    expect(getSessionGeneration()).toBe(genBefore + 1);
  });

  it("does not bootstrap when a session already exists", async () => {
    localStorage.setItem("authToken", "EXISTING");
    createPostMock.mockResolvedValue({ data: { success: true } });

    const { result } = setup({ ownPassword: "mine" });
    await act(async () => {
      await result.current.createUserWithConfig();
    });

    expect(createPostMock).toHaveBeenCalled();
    expect(loginPostMock).not.toHaveBeenCalled();
    expect(localStorage.getItem("authToken")).toBe("EXISTING");
  });
});

describe("confirming an import", () => {
  beforeEach(() => {
    createPostMock.mockReset();
    localStorage.setItem("authToken", "session.a");
  });

  it("asks for the own password before anything is sent", async () => {
    const setError = vi.fn();
    const { result } = setup({ ownPassword: "", setError });
    await act(() => result.current.createUserWithConfig());
    expect(createPostMock).not.toHaveBeenCalled();
    expect(setError).toHaveBeenLastCalledWith("Enter your own current password.");
  });

  it("sends it, and a refusal can be corrected", async () => {
    const setError = vi.fn();
    const setImportErrors = vi.fn();
    createPostMock.mockRejectedValue({
      response: { status: 403, data: { error: "The current password is incorrect." } },
    });
    const { result } = setup({ ownPassword: "mine", setError, setImportErrors });
    let outcome;
    await act(async () => {
      outcome = await result.current.createUserWithConfig();
    });
    expect(createPostMock.mock.calls[0][1].currentPassword).toBe("mine");
    expect(outcome.success).toBe(false);
    expect(setError).toHaveBeenLastCalledWith("The current password is incorrect.");
    expect(setImportErrors).not.toHaveBeenCalled();
  });

  it("sends it for an ordinary account too, but not before there is a session", async () => {
    createPostMock.mockResolvedValue({ data: { success: true } });
    const { result } = setup({ ownPassword: "mine", verificationStatus: {} });
    await act(() => result.current.createUserWithConfig());
    expect(createPostMock.mock.calls[0][1].currentPassword).toBe("mine");
    localStorage.removeItem("authToken");
    await act(() => result.current.createUserWithConfig());
    expect(createPostMock.mock.calls[1][1]).not.toHaveProperty("currentPassword");
  });
});
