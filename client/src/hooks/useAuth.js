import { useState, useCallback, useRef, useEffect } from "react";
import axios from "axios";
import { API_BASE_URL } from "../utils/api";
import { clearAllCaches, getSessionGeneration, isSessionStale } from "../utils/cacheRegistry";
import { resetGraphQLClient } from "../graphql/client";
import { clearAllToasts } from "../utils/toast";
import { beginSession, endCookieSession, isCookieSession } from "../utils/session";

/**
 * Custom hook for authentication state and operations
 */
export const useAuth = () => {
  // Start with true if token exists - trust localStorage initially for better UX
  // Token will be validated in background, and backend validates all requests
  const [isAuthenticated, setIsAuthenticated] = useState(() => {
    return !!localStorage.getItem("authToken");
  });
  const [isValidating, setIsValidating] = useState(true);
  const [authToken, setAuthToken] = useState(() => {
    const token = localStorage.getItem("authToken");
    if (token) {
      axios.defaults.headers.common["Authorization"] = `Bearer ${token}`;
    }
    return token || null;
  });
  const [username, setUsername] = useState(() => {
    return localStorage.getItem("username") || null;
  });
  const [userRole, setUserRole] = useState(() => {
    return localStorage.getItem("userRole") || "Member";
  });
  const [instanceAdmin, setInstanceAdmin] = useState(() => {
    const stored = localStorage.getItem("instanceAdmin");
    // Default to false if not set, but check localStorage first
    if (stored === null) {
      return false;
    }
    return stored === "true";
  });

  // Session key: bumped on every login, logout, and cross-tab detach. App.jsx
  // uses it as the React key on the authenticated tree so every session-scoped
  // hook (avatar, batch config, upgrade state, notifications, …) is unmounted
  // and rebuilt fresh per session instead of surviving the transition.
  const [sessionKey, setSessionKey] = useState(0);

  // Mirror of the live token for callbacks that run outside React's render
  // cycle (axios interceptor, storage events) and need to tell whose request
  // they are looking at.
  const activeTokenRef = useRef(authToken);
  useEffect(() => {
    activeTokenRef.current = authToken;
  }, [authToken]);

  const logoutInProgressRef = useRef(false);
  const handleLogoutRef = useRef(null);

  // Shared teardown for both logout paths. Deliberately does NOT touch
  // localStorage: the caller decides whether shared credentials are removed.
  const resetSessionState = useCallback(() => {
    setAuthToken(null);
    setUsername(null);
    setUserRole("Member");
    setInstanceAdmin(false);
    setIsAuthenticated(false);
    // End any in-flight verification too: if a cross-tab session change lands
    // while /verify is pending, its response is stale and returns without
    // clearing validation, and the one-shot verify effect never reruns — the
    // tab would render neither Login nor the app until a manual reload.
    setIsValidating(false);
    delete axios.defaults.headers.common["Authorization"];
    setSessionKey((k) => k + 1);
    // Swap the urql+graphql-ws pair so in-flight operations of the dead session
    // can never be deduplicated into (or share a socket with) the next one,
    // then clear module-level caches and live toasts to prevent cross-user
    // data leaks.
    resetGraphQLClient();
    clearAllCaches();
    clearAllToasts();
  }, []);

  // Handle logout - defined early so it can be used in validation
  const handleLogout = useCallback(() => {
    // Ask the server to revoke the session before tearing anything down. The
    // client used to only delete its local credentials, which left the access
    // token valid for the rest of its 24h TTL (and an OAuth refresh token for
    // seven days): a copy taken from a shared machine, a browser log or a
    // support dump kept full access after the user signed out.
    //
    // Read synchronously and fire without awaiting - the local session must
    // end now regardless of the network - but use a dedicated instance so the
    // shared client's 401 interceptor cannot treat a rejected logout as an
    // expired session and re-enter this function.
    const accessToken = localStorage.getItem("authToken");
    const refreshToken = localStorage.getItem("refreshToken");
    if (isCookieSession(accessToken)) {
      endCookieSession(accessToken).catch(() =>
        console.warn("sign-out: the server could not be told to end the session")
      );
    } else if (accessToken) {
      const revoke = axios.create({
        baseURL: API_BASE_URL,
        headers: {
          "Content-Type": "application/json",
          Authorization: `Bearer ${accessToken}`,
        },
      });
      revoke
        .post("/api/auth/logout", refreshToken ? { refreshToken } : {})
        .catch(() => console.warn("logout: server-side token revocation failed"));
    }

    localStorage.removeItem("authToken");
    localStorage.removeItem("refreshToken");
    localStorage.removeItem("username");
    localStorage.removeItem("userRole");
    localStorage.removeItem("instanceAdmin");
    resetSessionState();
  }, [resetSessionState]);

  // Cross-tab session sync: another tab logged in or out (authToken changed in
  // shared localStorage). Detach THIS tab's React session without touching the
  // shared storage — the other tab owns those credentials now. Without this, a
  // second window keeps the old identity's state, axios default header, and
  // socket while its next request silently uses the new token.
  useEffect(() => {
    const onStorage = (event) => {
      if (event.key !== "authToken") return;
      const stored = localStorage.getItem("authToken");
      if ((stored || null) === (activeTokenRef.current || null)) return;
      resetSessionState();
    };
    window.addEventListener("storage", onStorage);
    return () => window.removeEventListener("storage", onStorage);
  }, [resetSessionState]);

  // Validate token on mount (guard prevents StrictMode double-fetch)
  const tokenValidatedRef = useRef(false);
  useEffect(() => {
    if (tokenValidatedRef.current) return;

    const validateToken = async () => {
      const token = localStorage.getItem("authToken");

      if (!token) {
        setIsValidating(false);
        setIsAuthenticated(false);
        return;
      }

      // Capture the session identity before awaiting: if a login/logout (or a
      // cross-tab session change) happens while /verify is in flight, the
      // response belongs to a dead session and must not write identity state,
      // must not log out the replacement session, and must not end validation.
      const generation = getSessionGeneration();
      const stale = () => isSessionStale(generation);

      try {
        const response = await axios.get(`${API_BASE_URL}/api/auth/verify`, {
          headers: {
            Authorization: `Bearer ${token}`,
          },
        });
        if (stale()) return;

        if (response.data.success) {
          // Browsers signed in by an earlier release still hold the token
          // itself. Swap it for a cookie session; if that fails, the token
          // keeps working and the next load tries again.
          if (!isCookieSession(token)) {
            try {
              const marker = await beginSession(token);
              if (stale()) return;
              activeTokenRef.current = marker;
              localStorage.setItem("authToken", marker);
              localStorage.removeItem("refreshToken");
              axios.defaults.headers.common["Authorization"] = `Bearer ${marker}`;
              setAuthToken(marker);
            } catch (error) {
              if (stale()) return;
              console.warn("The saved token could not be replaced:", error.message);
            }
          }
          // Token is valid - user exists in database
          setIsAuthenticated(true);
          if (response.data.username) {
            setUsername(response.data.username);
            localStorage.setItem("username", response.data.username);
          }
          if (response.data.role) {
            setUserRole(response.data.role);
            localStorage.setItem("userRole", response.data.role);
          }
          if (response.data.instanceAdmin !== undefined) {
            setInstanceAdmin(response.data.instanceAdmin);
            localStorage.setItem("instanceAdmin", response.data.instanceAdmin ? "true" : "false");
          }
        } else {
          // Token invalid - clear storage
          handleLogout();
        }
        setIsValidating(false);
      } catch (error) {
        if (stale()) return;
        // Only clear on 401 (unauthorized) - network errors shouldn't log out
        // If it's a 401, the token is actually invalid
        if (error.response?.status === 401) {
          console.warn("Token validation failed - unauthorized:", error.response?.status);
          handleLogout();
        } else {
          // Network error or other issue - keep user logged in, just log the error
          // The backend will validate the token on actual API calls, and the axios
          // interceptor will catch 401s and log out if the token is truly invalid
          console.warn("Token validation error (non-fatal, keeping session):", error.message);
          // Keep isAuthenticated as true since we have a token in localStorage
          // The user can still use the app, validation will retry on next refresh
        }
        setIsValidating(false);
      }
    };

    tokenValidatedRef.current = true;
    validateToken();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Handle login
  const handleLogin = useCallback((token, user, role, isInstanceAdmin = false) => {
    // Fresh urql+graphql-ws pair AND a fresh cache generation per session: no
    // in-flight operation from a previous session (or an anonymous page load)
    // can be deduplicated into this one or pass session-staleness guards.
    resetGraphQLClient();
    clearAllCaches();
    clearAllToasts();
    setSessionKey((k) => k + 1);
    axios.defaults.headers.common["Authorization"] = `Bearer ${token}`;
    setAuthToken(token);
    setUsername(user);
    if (role) {
      setUserRole(role);
      localStorage.setItem("userRole", role);
    }
    setInstanceAdmin(isInstanceAdmin);
    localStorage.setItem("instanceAdmin", isInstanceAdmin ? "true" : "false");
    setIsAuthenticated(true);
    setIsValidating(false);
  }, []);

  // Handle username update
  const handleUsernameUpdate = useCallback(async (newUsername, newToken = null) => {
    if (newToken) {
      const generation = getSessionGeneration();
      const session = await beginSession(newToken);
      if (isSessionStale(generation)) return;
      const previous = activeTokenRef.current;
      activeTokenRef.current = session;
      setAuthToken(session);
      localStorage.setItem("authToken", session);
      axios.defaults.headers.common["Authorization"] = `Bearer ${session}`;
      if (isCookieSession(previous) && previous !== session) {
        endCookieSession(previous).catch(() => {});
      }
    }
    setUsername(newUsername);
    localStorage.setItem("username", newUsername);
    // If no new token provided, keep the existing valid token — do NOT fabricate one
  }, []);

  // A new password ends every session, this one included. Sign in again with it
  // so that only the other devices are signed out.
  const handlePasswordUpdateSuccess = useCallback(
    async (newPassword) => {
      const generation = getSessionGeneration();
      const name = localStorage.getItem("username");
      try {
        const { data } = await axios.post(`${API_BASE_URL}/api/auth/login`, {
          username: name,
          password: newPassword,
        });
        if (isSessionStale(generation)) return;
        await handleUsernameUpdate(name, data.token);
      } catch {
        if (!isSessionStale(generation)) handleLogout();
      }
    },
    [handleLogout, handleUsernameUpdate]
  );

  // Keep ref updated with latest logout function
  useEffect(() => {
    handleLogoutRef.current = handleLogout;
  }, [handleLogout]);

  // Configure axios to include auth token in all requests
  useEffect(() => {
    if (authToken && isAuthenticated) {
      axios.defaults.headers.common["Authorization"] = `Bearer ${authToken}`;
    } else {
      delete axios.defaults.headers.common["Authorization"];
    }
  }, [authToken, isAuthenticated]);

  // Set up axios interceptor to handle 401 errors globally
  useEffect(() => {
    const interceptor = axios.interceptors.response.use(
      (response) => response,
      (error) => {
        // A 401 only ends the session if the failing request was actually sent
        // with the CURRENT session's token. A late 401 from a dead session's
        // request must not log out whoever is logged in now.
        const reqAuth =
          error.config?.headers?.Authorization || error.config?.headers?.authorization || "";
        const reqToken = String(reqAuth).replace(/^Bearer\s+/i, "");
        if (
          error.response?.status === 401 &&
          reqToken &&
          reqToken === activeTokenRef.current &&
          !error.config?.url?.includes("/api/auth/login") &&
          !error.config?.url?.includes("/api/auth/verify") &&
          !error.config?.url?.includes("/api/version") &&
          !error.config?.url?.includes("/api/discord/test") &&
          !logoutInProgressRef.current &&
          handleLogoutRef.current
        ) {
          console.warn("Authentication token invalid, logging out...");
          logoutInProgressRef.current = true;
          handleLogoutRef.current();
          setTimeout(() => {
            logoutInProgressRef.current = false;
          }, 1000);
        }
        return Promise.reject(error);
      }
    );

    return () => {
      axios.interceptors.response.eject(interceptor);
    };
  }, []);

  return {
    isAuthenticated,
    authToken,
    username,
    userRole,
    instanceAdmin,
    isValidating,
    sessionKey,
    handleLogin,
    handleUsernameUpdate,
    handlePasswordUpdateSuccess,
    handleLogout,
    logoutInProgressRef,
    handleLogoutRef,
  };
};
