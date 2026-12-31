import { useCallback, useEffect, useState } from "react";
import { graphqlClient } from "../graphql/client";
import {
  DISALLOWED_CONTAINERS_QUERY,
  SET_DISALLOWED_CONTAINERS_MUTATION,
} from "../graphql/queries";

const DEFAULT_PATTERNS = ["portainer", "docked", "nginx-proxy-manager"];
const key = (name) => name.toLowerCase();

/** Container names once each, with what helps to recognise them. */
export function containersByName(containers) {
  const byName = new Map();
  containers.forEach((container) => {
    const name = (container.name || "").replace(/^\//, "");
    if (!name) return;
    const entry = byName.get(key(name)) || { name, image: "", sources: new Set() };
    entry.image ||= container.image || container.imageName || "";
    const source = container.sourceName || container.runnerName;
    if (source) entry.sources.add(source);
    byName.set(key(name), entry);
  });
  return [...byName.values()].sort((a, b) => a.name.localeCompare(b.name));
}

/** Names that are blocked: what was saved, or the server's defaults until then. */
export function blockedNames(settings, containers) {
  if (settings.containers) return [...new Set(settings.containers)];
  const patterns = settings.defaultPatterns || DEFAULT_PATTERNS;
  return containersByName(containers)
    .filter(({ name, image }) =>
      patterns.some((pattern) => key(name).includes(pattern) || key(image).includes(pattern))
    )
    .map(({ name }) => name);
}

/**
 * Containers that Docked must not upgrade, by name. `blocked` stays null until
 * it has been read: saving replaces the whole list, so an unread one would
 * erase what is stored.
 */
export function useBlocklist(containers) {
  const [settings, setSettings] = useState(null);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    const result = await graphqlClient.query(DISALLOWED_CONTAINERS_QUERY).toPromise();
    setError(result.error?.message || "");
    if (result.data?.disallowedContainers) setSettings(result.data.disallowedContainers);
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const save = useCallback(async (names) => {
    const result = await graphqlClient
      .mutation(SET_DISALLOWED_CONTAINERS_MUTATION, { containers: names })
      .toPromise();
    if (result.error) throw new Error(result.error.message);
    setSettings((current) => ({ ...current, containers: names }));
  }, []);

  return { blocked: settings && blockedNames(settings, containers), error, load, save };
}
