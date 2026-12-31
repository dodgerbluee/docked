import { useCallback, useEffect, useState } from "react";
import { graphqlClient } from "../graphql/client";
import { USER_PREFERENCES_QUERY, UPDATE_USER_PREFERENCES_MUTATION } from "../graphql/queries";
import { getSessionGeneration, isSessionStale } from "../utils/cacheRegistry";

/**
 * The account's developer mode: raw source data and test controls. `null` until
 * it has been read, so a failed read can never be saved back as "off".
 */
export function useDeveloperMode() {
  const [enabled, setEnabled] = useState(null);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    const generation = getSessionGeneration();
    const result = await graphqlClient
      .query(USER_PREFERENCES_QUERY, undefined, { requestPolicy: "network-only" })
      .toPromise();
    if (isSessionStale(generation)) return;
    if (result.error) {
      setError(result.error.message || "Your preferences could not be loaded.");
      return;
    }
    setError("");
    setEnabled(Boolean(result.data?.userPreferences?.refreshingTogglesEnabled));
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const save = useCallback(async (next) => {
    const generation = getSessionGeneration();
    const result = await graphqlClient
      .mutation(UPDATE_USER_PREFERENCES_MUTATION, { input: { refreshingTogglesEnabled: next } })
      .toPromise();
    if (isSessionStale(generation)) return;
    if (result.error || !result.data?.updateUserPreferences?.success) {
      throw new Error(result.error?.message || "Developer mode could not be changed.");
    }
    setEnabled(next);
  }, []);

  return { enabled, error, load, save };
}
