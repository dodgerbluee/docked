import { useCallback, useEffect, useState } from "react";
import { graphqlClient } from "../graphql/client";
import { ME_QUERY } from "../graphql/queries";
import { getSessionGeneration, isSessionStale } from "../utils/cacheRegistry";

/** The signed-in person's own account: names, email and ways to sign in. */
export function useAccount() {
  const [account, setAccount] = useState(null);
  const [accountError, setAccountError] = useState("");

  const refreshAccount = useCallback(async () => {
    const generation = getSessionGeneration();
    const { data, error } = await graphqlClient
      .query(ME_QUERY, {}, { requestPolicy: "network-only" })
      .toPromise();
    if (isSessionStale(generation)) return;
    if (error || !data?.me) {
      setAccountError(error?.message || "The server did not answer.");
      return;
    }
    setAccountError("");
    setAccount(data.me);
  }, []);

  useEffect(() => {
    refreshAccount();
  }, [refreshAccount]);

  return { account, accountError, refreshAccount };
}
