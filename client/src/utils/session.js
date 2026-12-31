/**
 * The browser session.
 *
 * The server keeps the token in an HttpOnly cookie that page scripts cannot
 * read. What this app stores under "authToken" and sends as its bearer value
 * is only a marker naming that cookie: it is worthless without the cookie.
 */
import axios from "axios";
import { API_BASE_URL } from "../constants/api";

const MARKER_PREFIX = "session.";

export const isCookieSession = (value) => String(value || "").startsWith(MARKER_PREFIX);

// A separately hosted API is another site to the browser, which would not send
// the cookie, so that setup keeps its token.
const apiIsSameOrigin = () =>
  !API_BASE_URL || new URL(API_BASE_URL, window.location.href).origin === window.location.origin;

/** Exchange a freshly issued token for a cookie session and return its marker. */
export async function beginSession(token) {
  if (isCookieSession(token) || !apiIsSameOrigin()) return token;
  const response = await axios.post(`${API_BASE_URL}/api/auth/session`, null, {
    headers: { Authorization: `Bearer ${token}` },
  });
  const marker = response?.data?.session;
  if (!isCookieSession(marker)) throw new Error("The server did not start a session.");
  return marker;
}

/** Revoke a cookie session on the server and drop its cookie. */
export function endCookieSession(marker) {
  return axios
    .create({ baseURL: API_BASE_URL, headers: { Authorization: `Bearer ${marker}` } })
    .delete("/api/auth/session");
}
