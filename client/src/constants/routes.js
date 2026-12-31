import { TAB_NAMES } from "./apiConstants";
import { CONTAINERS_CONTENT_TABS } from "./containersPage";

/** URL of every top-level page. */
export const PAGE_PATHS = {
  [TAB_NAMES.SUMMARY]: "/",
  [TAB_NAMES.CONTAINERS]: "/containers",
  [TAB_NAMES.APPS]: "/apps",
  [TAB_NAMES.TRACKED_APPS]: "/repos",
  [TAB_NAMES.ANALYTICS]: "/analytics",
  [TAB_NAMES.SETTINGS]: "/settings",
  [TAB_NAMES.ADMIN]: "/admin",
};

/** Page that a path belongs to, or null for an unknown one. */
export const pageForPath = (pathname) => {
  const section = `/${pathname.split("/")[1] || ""}`;
  return Object.keys(PAGE_PATHS).find((page) => PAGE_PATHS[page] === section) || null;
};

export const settingsPath = (tab) => `${PAGE_PATHS[TAB_NAMES.SETTINGS]}/${tab}`;
export const adminPath = (tab) => `${PAGE_PATHS[TAB_NAMES.ADMIN]}/${tab}`;

/** The list of containers in one of its views. */
export const containersPath = (view) =>
  !view || view === CONTAINERS_CONTENT_TABS.UPDATES
    ? PAGE_PATHS[TAB_NAMES.CONTAINERS]
    : `${PAGE_PATHS[TAB_NAMES.CONTAINERS]}?view=${view}`;

/** A container's page. Its Docker id changes with every upgrade, its name does not. */
export const containerPath = (container) =>
  `${PAGE_PATHS[TAB_NAMES.CONTAINERS]}/${encodeURIComponent(container.runnerId)}/${encodeURIComponent(container.name)}`;
