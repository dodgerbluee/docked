import { useCallback, useEffect, useState } from "react";
import { graphqlClient } from "../graphql/client";
import { LATEST_RELEASE_QUERY } from "../graphql/queries";
import { useVersion } from "./useVersion";

const STORAGE_KEY = "versionUpdateInfo"; // read by useNotifications

const numbers = (version) =>
  String(version)
    .replace(/^v/i, "")
    .replace(/-.*$/, "")
    .split(".")
    .map((part) => parseInt(part, 10) || 0);

/** Whether release `a` is older than release `b`; a pre-release counts as its release. */
export function isOlder(a, b) {
  const [left, right] = [numbers(a), numbers(b)];
  for (let i = 0; i < Math.max(left.length, right.length); i++) {
    if ((left[i] || 0) !== (right[i] || 0)) return (left[i] || 0) < (right[i] || 0);
  }
  return false;
}

/** The running version of Docked against the newest one on GitHub. */
export function useUpdateCheck() {
  const { version, isDevBuild } = useVersion();
  const [latest, setLatest] = useState(null);
  const [error, setError] = useState("");
  const released = Boolean(version) && !isDevBuild && /^v?\d/.test(version);

  const check = useCallback(async () => {
    const result = await graphqlClient.query(LATEST_RELEASE_QUERY).toPromise();
    const tag = result.data?.latestRelease?.tagName;
    if (result.error || !tag) {
      setError(result.error?.message || "GitHub did not answer.");
      return;
    }
    setError("");
    setLatest(tag);
  }, []);

  useEffect(() => {
    if (released) check();
  }, [released, check]);

  const hasUpdate = released && latest !== null && isOlder(version, latest);
  useEffect(() => {
    if (!latest) return;
    if (hasUpdate) {
      localStorage.setItem(
        STORAGE_KEY,
        JSON.stringify({
          hasUpdate,
          latestVersion: latest,
          currentVersion: version,
          checkedAt: new Date().toISOString(),
        })
      );
    } else {
      localStorage.removeItem(STORAGE_KEY);
    }
  }, [latest, hasUpdate, version]);

  return { version, released, latest, hasUpdate, error, check };
}
