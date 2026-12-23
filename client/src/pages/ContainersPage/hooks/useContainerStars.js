import { useState, useCallback } from "react";
import { toast } from "../../../utils/toast";

// Docker IDs change when the container is recreated.
const starKey = (container) => JSON.stringify([String(container.runnerId), container.name]);

export function useContainerStars() {
  const [storageKey] = useState(() => {
    try {
      const username = localStorage.getItem("username");
      return username ? `containerStars:${username}` : null;
    } catch {
      return null;
    }
  });
  const [stars, setStars] = useState(() => {
    if (!storageKey) return new Set();
    try {
      return new Set(JSON.parse(localStorage.getItem(storageKey) || "[]"));
    } catch {
      return new Set();
    }
  });
  const isStarred = useCallback((container) => stars.has(starKey(container)), [stars]);
  const toggleStar = useCallback(
    (container) => {
      const next = new Set(stars);
      const key = starKey(container);
      if (!next.delete(key)) next.add(key);
      setStars(next);
      if (!storageKey) return;
      try {
        localStorage.setItem(storageKey, JSON.stringify([...next]));
      } catch {
        toast.warning("Unable to save stars in this browser.");
      }
    },
    [stars, storageKey]
  );
  return { isStarred, toggleStar };
}
