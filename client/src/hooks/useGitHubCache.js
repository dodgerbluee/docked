import { useCallback } from "react";
import { graphqlClient } from "../graphql/client";
import { CLEAR_TRACKED_APP_CACHE_MUTATION } from "../graphql/queries";
import { getSessionGeneration, isSessionStale } from "../utils/cacheRegistry";

/** Forgets the latest versions of every repo. Rejects with a readable message. */
export function useGitHubCache(fetchTrackedApps) {
  const handleClearGitHubCache = useCallback(async () => {
    // A completion landing after a sign-out must not refresh the next
    // session's repos.
    const generation = getSessionGeneration();
    const result = await graphqlClient.mutation(CLEAR_TRACKED_APP_CACHE_MUTATION).toPromise();
    if (isSessionStale(generation)) return;
    // urql reports failures on the result instead of throwing, and the
    // mutation can also answer success:false.
    if (result.error || !result.data?.clearTrackedAppCache?.success) {
      throw new Error(result.error?.message || "The versions could not be cleared.");
    }
    await fetchTrackedApps();
  }, [fetchTrackedApps]);

  return { handleClearGitHubCache };
}
