import { useState, useEffect, useCallback } from "react";
import { graphqlClient } from "../graphql/client";
import { DISCORD_WEBHOOKS_QUERY, DELETE_DISCORD_WEBHOOK_MUTATION } from "../graphql/queries";

/** The account's Discord webhooks. */
export function useDiscordSettings() {
  const [discordWebhooks, setDiscordWebhooks] = useState([]);
  const [loaded, setLoaded] = useState(false);
  // Without this the settings show "no webhooks" for what is really an outage.
  const [discordError, setDiscordError] = useState("");

  const fetchDiscordWebhooks = useCallback(async () => {
    const result = await graphqlClient.query(DISCORD_WEBHOOKS_QUERY).toPromise();
    setLoaded(true);
    setDiscordError(result.error?.message || "");
    if (result.data?.discordWebhooks) setDiscordWebhooks(result.data.discordWebhooks);
  }, []);

  useEffect(() => {
    fetchDiscordWebhooks();
  }, [fetchDiscordWebhooks]);

  const deleteDiscordWebhook = useCallback(
    async (id) => {
      const result = await graphqlClient
        .mutation(DELETE_DISCORD_WEBHOOK_MUTATION, { id })
        .toPromise();
      if (result.error || !result.data?.deleteDiscordWebhook?.success) {
        throw new Error(
          result.error?.message ||
            result.data?.deleteDiscordWebhook?.message ||
            "The webhook could not be removed."
        );
      }
      await fetchDiscordWebhooks();
    },
    [fetchDiscordWebhooks]
  );

  return { discordWebhooks, loaded, discordError, fetchDiscordWebhooks, deleteDiscordWebhook };
}
