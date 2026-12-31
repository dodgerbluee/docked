import { useCallback, useEffect, useState } from "react";
import { graphqlClient } from "../graphql/client";
import { BATCH_CONFIGS_QUERY, UPDATE_BATCH_CONFIG_MUTATION } from "../graphql/queries";
import { getSessionGeneration, isSessionStale } from "../utils/cacheRegistry";

/**
 * When each scheduled job runs. `schedules` stays null until it has been read:
 * a failed read must not look like "nothing is scheduled", or be saved as it.
 */
export function useBatchSchedules(onSaved) {
  const [schedules, setSchedules] = useState(null);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    const generation = getSessionGeneration();
    const result = await graphqlClient.query(BATCH_CONFIGS_QUERY).toPromise();
    if (isSessionStale(generation)) return;
    if (result.error) {
      setError(result.error.message || "The schedules could not be loaded.");
      return;
    }
    const loaded = {};
    (result.data?.batchConfigs || []).forEach((config) => {
      loaded[config.jobType.toLowerCase().replace(/_/g, "-")] = {
        enabled: config.enabled,
        intervalMinutes: config.intervalMinutes || 60,
      };
    });
    setError("");
    setSchedules(loaded);
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const save = useCallback(
    async (jobType, { enabled, intervalMinutes }) => {
      const generation = getSessionGeneration();
      const result = await graphqlClient
        .mutation(UPDATE_BATCH_CONFIG_MUTATION, {
          input: {
            jobType: jobType.toUpperCase().replace(/-/g, "_"),
            enabled,
            intervalMinutes,
          },
        })
        .toPromise();
      if (isSessionStale(generation)) return;
      if (result.error || !result.data?.updateBatchConfig?.success) {
        throw new Error(
          result.error?.message ||
            result.data?.updateBatchConfig?.message ||
            "The schedule could not be saved."
        );
      }
      await load();
      if (!isSessionStale(generation)) onSaved?.();
    },
    [load, onSaved]
  );

  return { schedules, error, load, save };
}
