import { useCallback, useEffect, useState } from "react";
import { getSessionGeneration, isSessionStale } from "../utils/cacheRegistry";
import { graphqlClient } from "../graphql/client";
import {
  BATCH_LOG_LEVEL_QUERY,
  SET_BATCH_LOG_LEVEL_MUTATION,
  DEBUG_ENDPOINTS_ENABLED_QUERY,
  SET_DEBUG_ENDPOINTS_ENABLED_MUTATION,
} from "../graphql/queries";

/**
 * Log level and debug endpoints of the server. Both stay null until read, so
 * a failed read is never shown, or saved back, as the default.
 */
export function useServerSettings() {
  const [logLevel, setLogLevel] = useState(null);
  const [debugEndpoints, setDebugEndpoints] = useState(null);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    const generation = getSessionGeneration();
    const [level, debug] = await Promise.all([
      graphqlClient.query(BATCH_LOG_LEVEL_QUERY).toPromise(),
      graphqlClient.query(DEBUG_ENDPOINTS_ENABLED_QUERY).toPromise(),
    ]);
    if (isSessionStale(generation)) return;
    setError((level.error || debug.error)?.message || "");
    if (!level.error) setLogLevel((level.data?.batchLogLevel || "info").toLowerCase());
    if (!debug.error) setDebugEndpoints(Boolean(debug.data?.debugEndpointsEnabled));
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const saveLogLevel = useCallback(async (next) => {
    const generation = getSessionGeneration();
    const { data, error: failure } = await graphqlClient
      .mutation(SET_BATCH_LOG_LEVEL_MUTATION, { logLevel: next.toUpperCase() })
      .toPromise();
    if (isSessionStale(generation)) return;
    if (failure || !data?.setBatchLogLevel?.success) {
      throw new Error(failure?.message || "The log level could not be changed.");
    }
    setLogLevel(next);
  }, []);

  const saveDebugEndpoints = useCallback(async (enabled) => {
    const generation = getSessionGeneration();
    const { data, error: failure } = await graphqlClient
      .mutation(SET_DEBUG_ENDPOINTS_ENABLED_MUTATION, { enabled })
      .toPromise();
    if (isSessionStale(generation)) return;
    if (failure || !data?.setDebugEndpointsEnabled?.success) {
      throw new Error(failure?.message || "The debug endpoints could not be changed.");
    }
    setDebugEndpoints(enabled);
  }, []);

  return { logLevel, debugEndpoints, error, load, saveLogLevel, saveDebugEndpoints };
}
