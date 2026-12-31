import { useState, useEffect, useCallback } from "react";
import { graphqlClient } from "../graphql/client";
import { USER_PREFERENCES_QUERY } from "../graphql/queries";
import { getSessionGeneration, isSessionStale } from "../utils/cacheRegistry";

const STORAGE_KEY = "theme";
const SCHEMES = ["system", "light", "dark"];

function storedScheme() {
  try {
    const saved = localStorage.getItem(STORAGE_KEY);
    return SCHEMES.includes(saved) ? saved : null;
  } catch {
    return null;
  }
}

function storeScheme(scheme) {
  try {
    localStorage.setItem(STORAGE_KEY, scheme);
  } catch {
    // Private windows can refuse storage; the choice then lasts until reload.
  }
}

/** Paint the page. index.html does the same before the app loads. */
export function applyTheme(dark) {
  document.documentElement.dataset.theme = dark ? "dark" : "light";
  document.body.classList.toggle("dark-mode", dark);
  document
    .querySelector('meta[name="theme-color"]')
    ?.setAttribute("content", dark ? "#1a1a2e" : "#005a9c");
}

/**
 * Custom hook for the theme: light, dark or the system's, chosen per device.
 */
export const useTheme = (isAuthenticated, authToken) => {
  const [colorScheme, setColorScheme] = useState(() => storedScheme() || "system");
  const [systemDark, setSystemDark] = useState(
    () => window.matchMedia("(prefers-color-scheme: dark)").matches
  );
  const darkMode = colorScheme === "system" ? systemDark : colorScheme === "dark";

  // Earlier releases kept the choice with the account. A device that has not
  // chosen yet takes it over once, so nobody's theme changes with the update.
  const fetchColorScheme = useCallback(async () => {
    if (!isAuthenticated || !authToken || storedScheme()) return;
    const generation = getSessionGeneration();
    const res = await graphqlClient
      .query(USER_PREFERENCES_QUERY, undefined, { requestPolicy: "network-only" })
      .toPromise();
    if (isSessionStale(generation) || res.error || storedScheme()) return;
    const saved = res.data?.userPreferences?.colorScheme;
    if (SCHEMES.includes(saved)) {
      storeScheme(saved);
      setColorScheme(saved);
    }
  }, [isAuthenticated, authToken]);

  const handleColorSchemeChange = useCallback((next) => {
    storeScheme(next);
    setColorScheme(next);
  }, []);

  const handleThemeToggle = useCallback(() => {
    handleColorSchemeChange(darkMode ? "light" : "dark");
  }, [darkMode, handleColorSchemeChange]);

  useEffect(() => {
    const query = window.matchMedia("(prefers-color-scheme: dark)");
    const update = (e) => setSystemDark(e.matches);
    query.addEventListener("change", update);
    return () => query.removeEventListener("change", update);
  }, []);

  useEffect(() => applyTheme(darkMode), [darkMode]);

  return {
    colorScheme,
    darkMode,
    fetchColorScheme,
    handleColorSchemeChange,
    handleThemeToggle,
  };
};
