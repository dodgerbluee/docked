/**
 * The page a sign-in provider sends the browser back to.
 *
 * It finds one of three outcomes: an error in the address; short-lived cookies
 * that say who signed in; or a pending connection, when the identity's name or
 * email belongs to an account here. The server keeps that one and ties it to
 * this browser, so the page asks for it and nothing about it is in the address.
 */

import React, { useEffect, useState, useRef, useCallback } from "react";
import PropTypes from "prop-types";
import { useSearchParams, useNavigate } from "react-router-dom";
import axios from "axios";
import Cookies from "js-cookie";
import Alert from "./ui/Alert";
import Button from "./ui/Button";
import Input from "./ui/Input";
import LoadingSpinner from "./ui/LoadingSpinner";
import { API_BASE_URL } from "../constants/api";
import { beginSession } from "../utils/session";
import styles from "./OAuthCallback.module.css";

const LINK_URL = `${API_BASE_URL}/api/auth/oauth/link`;
const SESSION_FAILED = "The session could not be started. Please try again.";

function OAuthCallback({ onLogin }) {
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const [error, setError] = useState(null);
  const [pending, setPending] = useState(null);
  const processedRef = useRef(false);

  const backToSignIn = useCallback(() => navigate("/", { replace: true }), [navigate]);

  const completeLogin = useCallback(
    async ({ token: issued, username, role, instanceAdmin }) => {
      let token;
      try {
        token = await beginSession(issued);
      } catch {
        setError(SESSION_FAILED);
        return;
      }
      localStorage.setItem("authToken", token);
      localStorage.setItem("username", username);
      if (role) {
        localStorage.setItem("userRole", role);
      }
      localStorage.setItem("instanceAdmin", instanceAdmin ? "true" : "false");
      // Clear welcome modal flag on new login
      localStorage.removeItem("welcomeModalShown");

      // Clear cookies after reading
      Cookies.remove("authToken");
      Cookies.remove("username");
      Cookies.remove("userRole");
      Cookies.remove("instanceAdmin");

      onLogin(token, username, role || "Administrator", instanceAdmin);
      backToSignIn();
    },
    [onLogin, backToSignIn]
  );

  useEffect(() => {
    // Prevent double-processing in React strict mode
    if (processedRef.current) return;
    processedRef.current = true;

    const errorParam = searchParams.get("error");
    if (errorParam) {
      setError(errorParam);
      return;
    }

    const token = Cookies.get("authToken");
    const username = Cookies.get("username");
    if (token && username) {
      completeLogin({
        token,
        username,
        role: Cookies.get("userRole"),
        instanceAdmin: Cookies.get("instanceAdmin") === "true",
      });
      return;
    }

    axios
      .get(LINK_URL)
      .then(({ data }) => setPending({ username: data.username, provider: data.provider }))
      .catch((err) =>
        setError(err.response?.data?.error || "The server could not be reached. Try again.")
      );
  }, [searchParams, completeLogin]);

  if (error) {
    return (
      <div className={styles.page}>
        <main className={styles.card}>
          <h1 className={styles.title}>Sign-in failed</h1>
          <Alert variant="error" role="alert">
            {error}
          </Alert>
          <div className={styles.actions}>
            <Button onClick={backToSignIn}>Back to sign in</Button>
          </div>
        </main>
      </div>
    );
  }

  if (pending) {
    return (
      <ConnectAccount
        pending={pending}
        onConnected={completeLogin}
        onExpired={setError}
        onCancel={() => {
          axios.delete(LINK_URL).catch(() => {}); // it expires by itself
          backToSignIn();
        }}
      />
    );
  }

  return (
    <div className={styles.page}>
      <LoadingSpinner size="md" message="Completing sign-in…" />
    </div>
  );
}

OAuthCallback.propTypes = { onLogin: PropTypes.func.isRequired };

/** Only the account's password connects it: a matching name proves nothing. */
function ConnectAccount({ pending, onConnected, onExpired, onCancel }) {
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async (e) => {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      const { data } = await axios.post(LINK_URL, { password });
      await onConnected(data);
    } catch (err) {
      const message = err.response?.data?.error || "The account could not be connected. Try again.";
      if (err.response?.status === 400) onExpired(message);
      else setError(message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className={styles.page}>
      <main className={styles.card}>
        <h1 className={styles.title}>Connect your account</h1>
        <p className={styles.text}>
          An account named <strong>{pending.username}</strong> already exists. Enter its password to
          connect it. After that you can sign in with {pending.provider} or with the password.
        </p>
        <form onSubmit={submit}>
          <input type="hidden" name="username" autoComplete="username" value={pending.username} />
          <Input
            label={`Password for ${pending.username}`}
            type="password"
            autoComplete="current-password"
            value={password}
            onChange={(e) => {
              setPassword(e.target.value);
              setError("");
            }}
            required
            autoFocus
            disabled={busy}
            error={error}
          />
          <div className={styles.actions}>
            <Button variant="outline" onClick={onCancel} disabled={busy}>
              Cancel
            </Button>
            <Button type="submit" disabled={busy || !password} aria-busy={busy}>
              {busy ? "Connecting…" : "Connect"}
            </Button>
          </div>
        </form>
      </main>
    </div>
  );
}

ConnectAccount.propTypes = {
  pending: PropTypes.shape({
    username: PropTypes.string.isRequired,
    provider: PropTypes.string.isRequired,
  }).isRequired,
  onConnected: PropTypes.func.isRequired,
  onExpired: PropTypes.func.isRequired,
  onCancel: PropTypes.func.isRequired,
};

export default OAuthCallback;
