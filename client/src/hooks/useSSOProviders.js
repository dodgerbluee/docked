import { useState, useEffect, useCallback } from "react";
import { graphqlClient } from "../graphql/client";
import {
  SSO_PROVIDERS_QUERY,
  SSO_SETTINGS_QUERY,
  CREATE_SSO_PROVIDER_MUTATION,
  UPDATE_SSO_PROVIDER_MUTATION,
  DELETE_SSO_PROVIDER_MUTATION,
  TEST_SSO_PROVIDER_MUTATION,
  SET_SSO_SETTINGS_MUTATION,
  SET_ALLOW_REGISTRATION_MUTATION,
} from "../graphql/queries";

/**
 * useSSOProviders Hook
 * Manages SSO/OAuth provider CRUD and global SSO settings for the admin UI
 * (served by the GraphQL backend; all ops require instance admin).
 */

// urql resolves instead of rejecting, so a GraphQL error is only half of the
// story: these payloads also carry an application-level success flag, and
// ignoring it turned a rejected write into a reported success.
function requireSuccess(payload, fallback) {
  if (!payload?.success) throw new Error(payload?.message || fallback);
}

export function useSSOProviders() {
  const [providers, setProviders] = useState([]);
  const [settings, setSettings] = useState({ allowLocalLogin: true });
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(null);
  const [settingsError, setSettingsError] = useState(null);

  const fetchProviders = useCallback(async () => {
    try {
      const { data, error: gqlError } = await graphqlClient.query(SSO_PROVIDERS_QUERY).toPromise();
      if (gqlError) throw new Error(gqlError.message);
      setProviders(data?.ssoProviders || []);
    } catch (err) {
      console.error("Error fetching SSO providers:", err);
      setError(err.message || "Failed to load SSO providers");
    }
  }, []);

  const fetchSettings = useCallback(async () => {
    try {
      const { data, error: gqlError } = await graphqlClient.query(SSO_SETTINGS_QUERY).toPromise();
      if (gqlError) throw new Error(gqlError.message);
      if (data?.ssoSettings) {
        setSettings(data.ssoSettings);
        setSettingsError(null);
      }
    } catch (err) {
      console.error("Error fetching SSO settings:", err);
      // settings stays at its allowLocalLogin:true default. Without this the
      // admin sees the default, and saving writes that default over whatever
      // is actually stored - potentially re-enabling local logins they had
      // deliberately turned off.
      setSettingsError(err.message || "Failed to load SSO settings");
    }
  }, []);

  const refreshProviders = useCallback(async () => {
    setLoading(true);
    setError(null);
    await Promise.all([fetchProviders(), fetchSettings()]);
    setLoading(false);
  }, [fetchProviders, fetchSettings]);

  useEffect(() => {
    refreshProviders();
  }, [refreshProviders]);

  const createProvider = useCallback(
    async (providerData) => {
      const { data, error: gqlError } = await graphqlClient
        .mutation(CREATE_SSO_PROVIDER_MUTATION, { input: providerData })
        .toPromise();
      if (gqlError) {
        const first = gqlError.graphQLErrors?.[0];
        const err = new Error(first?.message || gqlError.message);
        err.code = first?.extensions?.code;
        err.providerName = first?.extensions?.name;
        throw err;
      }
      requireSuccess(data?.createSSOProvider, "Could not create the provider");
      await fetchProviders();
      return { success: true };
    },
    [fetchProviders]
  );

  const updateProvider = useCallback(
    async (id, providerData) => {
      const { data, error: gqlError } = await graphqlClient
        .mutation(UPDATE_SSO_PROVIDER_MUTATION, { id: String(id), input: providerData })
        .toPromise();
      if (gqlError) throw new Error(gqlError.graphQLErrors?.[0]?.message || gqlError.message);
      requireSuccess(data?.updateSSOProvider, "Could not update the provider");
      await fetchProviders();
      return { success: true };
    },
    [fetchProviders]
  );

  const deleteProvider = useCallback(
    async (id) => {
      const { data, error: gqlError } = await graphqlClient
        .mutation(DELETE_SSO_PROVIDER_MUTATION, { id: String(id) })
        .toPromise();
      if (gqlError) throw new Error(gqlError.graphQLErrors?.[0]?.message || gqlError.message);
      requireSuccess(data?.deleteSSOProvider, "Could not delete the provider");
      await fetchProviders();
      return { success: true };
    },
    [fetchProviders]
  );

  // Resolves to { works, reason }; works is null when the client ID and secret
  // could not be checked. An id alone tries the saved settings.
  const testConnection = useCallback(async (input) => {
    const { data, error: gqlError } = await graphqlClient
      .mutation(TEST_SSO_PROVIDER_MUTATION, { input })
      .toPromise();
    if (gqlError) throw new Error(gqlError.graphQLErrors?.[0]?.message || gqlError.message);
    return data.testSSOProvider;
  }, []);

  const updateSettings = useCallback(
    async (newSettings) => {
      if (settingsError) {
        return {
          success: false,
          error:
            "SSO settings could not be loaded, so saving is disabled. Saving now would replace them with defaults.",
        };
      }
      if (newSettings.allowLocalLogin !== undefined) {
        const { data, error: gqlError } = await graphqlClient
          .mutation(SET_SSO_SETTINGS_MUTATION, { allowLocalLogin: newSettings.allowLocalLogin })
          .toPromise();
        if (gqlError) throw new Error(gqlError.message);
        requireSuccess(data?.setSSOSettings, "The setting could not be saved.");
      }
      if (newSettings.allowRegistration !== undefined) {
        const { data, error: gqlError } = await graphqlClient
          .mutation(SET_ALLOW_REGISTRATION_MUTATION, { allowed: newSettings.allowRegistration })
          .toPromise();
        if (gqlError) throw new Error(gqlError.message);
        requireSuccess(data?.setAllowRegistration, "The setting could not be saved.");
      }
      await fetchSettings();
      return { success: true };
    },
    [fetchSettings, settingsError]
  );

  return {
    providers,
    settings,
    loading,
    error,
    settingsError,
    createProvider,
    updateProvider,
    deleteProvider,
    testConnection,
    updateSettings,
    refreshProviders,
  };
}
