import { useCallback, useLayoutEffect, useRef, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { TAB_NAMES } from "../constants/apiConstants";
import { CONTAINERS_CONTENT_TABS } from "../constants/containersPage";
import { PAGE_PATHS, containersPath, pageForPath } from "../constants/routes";

const DEFAULT_VIEW = CONTAINERS_CONTENT_TABS.UPDATES;
const CONTAINERS_PATH = PAGE_PATHS[TAB_NAMES.CONTAINERS];
const VIEWS = Object.values(CONTAINERS_CONTENT_TABS);

/**
 * useTabState Hook
 * The address bar is the state: which page is open, and which view of the
 * containers list, so both survive a reload and can be linked to.
 */
export function useTabState() {
  const { pathname, search } = useLocation();
  const navigate = useNavigate();
  const activeTab = pageForPath(pathname) || TAB_NAMES.SUMMARY;

  const requested = new URLSearchParams(search).get("view");
  const view = VIEWS.includes(requested) ? requested : DEFAULT_VIEW;

  // Other pages, and a container's own page, keep the view the list was left in.
  const [contentTab, setView] = useState(view);
  if (pathname === CONTAINERS_PATH && contentTab !== view) setView(view);

  // Callers open the page and pick the view in one event handler, in either
  // order, before React renders the first step. These refs carry the result of
  // the first call to the second.
  const pathRef = useRef(pathname);
  const viewRef = useRef(contentTab);
  useLayoutEffect(() => {
    pathRef.current = pathname;
    viewRef.current = contentTab;
  }, [pathname, contentTab]);

  const setActiveTab = useCallback(
    (tab) => {
      const path = PAGE_PATHS[tab];
      if (!path || pathRef.current === path) return;
      pathRef.current = path;
      navigate(tab === TAB_NAMES.CONTAINERS ? containersPath(viewRef.current) : path);
    },
    [navigate]
  );

  const setContentTab = useCallback(
    (nextView) => {
      viewRef.current = nextView;
      if (pathRef.current === CONTAINERS_PATH) {
        navigate(containersPath(nextView), { replace: true });
      } else {
        setView(nextView);
      }
    },
    [navigate]
  );

  return { activeTab, contentTab, setActiveTab, setContentTab };
}
