import { useCallback } from "react";
import axios from "axios";
import { API_BASE_URL } from "../utils/api";
import { graphqlClient } from "../graphql/client";
import { getSessionGeneration, isSessionStale } from "../utils/cacheRegistry";
import {
  DELETE_ACCOUNT_MUTATION,
  DISCONNECT_SSO_MUTATION,
  UPDATE_PASSWORD_MUTATION,
  UPDATE_PROFILE_MUTATION,
} from "../graphql/queries";

/**
 * Changes to the signed-in account. Each rejects with a readable message.
 *
 * Every one captures the session before its request: an answer that lands after
 * a sign-out belongs to a session that is gone, and must not hand its token to,
 * or sign out, whoever is signed in now.
 */
export function useAccountActions({
  refreshAccount,
  onUsernameUpdate,
  onPasswordUpdateSuccess,
  onSignOut,
}) {
  const run = useCallback(async (mutation, variables, field, fallback) => {
    const generation = getSessionGeneration();
    const result = await graphqlClient.mutation(mutation, variables).toPromise();
    if (isSessionStale(generation)) return null;
    const payload = result.data?.[field];
    if (result.error || !payload?.success) {
      const error = result.error?.graphQLErrors?.[0] || result.error;
      throw new Error(error?.message || payload?.message || fallback);
    }
    return payload;
  }, []);

  const updateProfile = useCallback(
    async (input) => {
      const payload = await run(
        UPDATE_PROFILE_MUTATION,
        { input },
        "updateProfile",
        "Your profile could not be saved."
      );
      if (!payload) return;
      if (payload.token) await onUsernameUpdate(payload.username, payload.token);
      await refreshAccount();
    },
    [run, onUsernameUpdate, refreshAccount]
  );

  const updatePassword = useCallback(
    async (currentPassword, newPassword) => {
      const payload = await run(
        UPDATE_PASSWORD_MUTATION,
        { input: { currentPassword, newPassword } },
        "updatePassword",
        "Your password could not be changed."
      );
      if (!payload) return;
      await onPasswordUpdateSuccess(newPassword);
    },
    [run, onPasswordUpdateSuccess]
  );

  const connectSSO = useCallback(async (provider, currentPassword) => {
    try {
      const { data } = await axios.post(`${API_BASE_URL}/api/auth/oauth/connect`, {
        provider,
        currentPassword,
      });
      window.location.assign(data.url);
    } catch (err) {
      throw new Error(err.response?.data?.error || "The provider could not be reached.", {
        cause: err,
      });
    }
  }, []);

  const disconnectSSO = useCallback(
    async (provider, currentPassword) => {
      const payload = await run(
        DISCONNECT_SSO_MUTATION,
        { provider, currentPassword },
        "disconnectSSO",
        "The provider could not be disconnected."
      );
      if (payload) await refreshAccount();
    },
    [run, refreshAccount]
  );

  const deleteAccount = useCallback(
    async (currentPassword) => {
      const payload = await run(
        DELETE_ACCOUNT_MUTATION,
        { currentPassword },
        "deleteAccount",
        "Your account could not be deleted."
      );
      if (payload) onSignOut();
    },
    [run, onSignOut]
  );

  return { updateProfile, updatePassword, connectSSO, disconnectSSO, deleteAccount };
}
