/**
 * Tracked Apps page constants
 */

export const TRACKED_APPS_CONTENT_TABS = {
  ALL: "all",
  UPDATES: "updates",
  UP_TO_DATE: "up-to-date",
  UPGRADE_HISTORY: "upgrade-history",
};

export const TRACKED_APPS_CONTENT_TAB_LABELS = {
  [TRACKED_APPS_CONTENT_TABS.ALL]: "All",
  [TRACKED_APPS_CONTENT_TABS.UPDATES]: "Updates",
  [TRACKED_APPS_CONTENT_TABS.UP_TO_DATE]: "Up to date",
  [TRACKED_APPS_CONTENT_TABS.UPGRADE_HISTORY]: "History",
};

export const TRACKED_APPS_SOURCE_FILTERS = {
  GITHUB: "github",
  GITLAB: "gitlab",
  DOCKERHUB: "dockerhub",
};

export const TRACKED_APPS_SOURCE_FILTER_LABELS = {
  [TRACKED_APPS_SOURCE_FILTERS.GITHUB]: "GitHub",
  [TRACKED_APPS_SOURCE_FILTERS.GITLAB]: "GitLab",
  [TRACKED_APPS_SOURCE_FILTERS.DOCKERHUB]: "Docker Hub",
};
