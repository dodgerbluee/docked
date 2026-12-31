/**
 * AppsPage
 * Runner-centric applications page. Shows dockhand apps (each with multiple
 * named operations as inline buttons). Features a "All Apps" / "Updates" sub-tab,
 * a nav badge callback, and a sidebar for view/filter control.
 */

import React, { useState, useEffect, useCallback, useMemo, useRef, memo } from "react";
import axios from "axios";
import {
  ListChecks,
  RefreshCw,
  SlidersHorizontal,
  Search,
  X,
  Cpu,
  ArrowUpCircle,
  Loader,
} from "lucide-react";
import { API_BASE_URL } from "../constants/api";
import { useIsMobile } from "../hooks/useIsMobile";
import ErrorBoundary from "../components/ErrorBoundary";
import MobileDrawer from "../components/ui/MobileDrawer";
import AppsPageSkeleton from "../components/apps/AppsPageSkeleton";
import Alert from "../components/ui/Alert";
import Button from "../components/ui/Button";
import SearchInput from "../components/ui/SearchInput";
import OperationTasksModal from "../components/ui/OperationTasksModal";
import OperationTasksDock from "../components/ui/OperationTasksDock";
import { useOperationTasks } from "../hooks/useOperationTasks";
import { useDialogSemantics } from "../hooks/useDialogSemantics";
import { STATUS } from "../utils/operationLog";
import BulkAppGrid from "../components/apps/BulkAppGrid";
import AppCard from "../components/apps/AppCard";
import AppsSidebar, { APPS_VIEWS } from "../components/apps/AppsSidebar";
import AppsHistoryTab from "../components/apps/AppsHistoryTab";
import { hasVersionUpdate } from "../utils/versionHelpers";
import { checkRunnerHealth, updateRunnerBinary } from "../graphql/runnerOps";
import { registerCacheClear, getSessionGeneration, isSessionStale } from "../utils/cacheRegistry";
import { graphqlClient } from "../graphql/client";
import { RUNNERS_QUERY } from "../graphql/queries";
import { mapGraphRunner } from "../utils/runnerShape";
import styles from "./AppsPage.module.css";

// Module-level cache – survives unmount/remount so the tab renders instantly
// on re-navigation instead of showing a loading spinner.
let cachedRunners = null;
let cachedApps = null;

/** Clear module-level cache (call on logout to prevent cross-user data leaks) */
export function clearAppsPageCache() {
  cachedRunners = null;
  cachedApps = null;
}
registerCacheClear(clearAppsPageCache);

function appHasUpdate(app) {
  return (
    hasVersionUpdate(app.currentVersion, app.latestVersion) || app.systemUpdatesAvailable === true
  );
}

/* ── Runner update card ────────────────────────────────────────────────── */

const RunnerUpdateCard = memo(function RunnerUpdateCard({ runner, onUpdate, updating }) {
  return (
    <div className={styles.updateCard}>
      <div className={styles.updateCardLeft}>
        <ArrowUpCircle size={16} className={styles.updateCardIcon} />
        <div className={styles.updateCardText}>
          <span className={styles.updateCardTitle}>dockhand update available</span>
          <span className={styles.updateCardVersions}>
            v{runner.version.replace(/^v/, "")}
            <span className={styles.updateCardArrow}> → </span>v
            {runner.latest_version.replace(/^v/, "")}
          </span>
        </div>
      </div>
      <button
        className={styles.updateCardBtn}
        onClick={() => onUpdate(runner)}
        disabled={updating}
        title={`Update dockhand on ${runner.name} to ${runner.latest_version}`}
      >
        {updating ? <Loader size={12} className={styles.spinIcon} /> : <ArrowUpCircle size={12} />}
        {updating ? "Updating..." : "Update"}
      </button>
    </div>
  );
});

/* ── Collapsible runner section header (grouped view) ──────────────────── */

const RunnerSectionHeader = memo(function RunnerSectionHeader({
  sectionKey,
  runner,
  count,
  isCollapsed,
  onToggle,
}) {
  return (
    <div
      className={styles.stackHeader}
      onClick={(e) => {
        try {
          e.currentTarget?.focus();
        } catch {
          /* ignore */
        }
        onToggle(sectionKey);
      }}
      onKeyDown={(e) => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          onToggle(sectionKey);
        }
      }}
      role="button"
      tabIndex={0}
      aria-expanded={!isCollapsed}
      aria-label={`${runner.name} — ${isCollapsed ? "Expand" : "Collapse"}`}
    >
      <div className={styles.stackHeaderLeft}>
        <button className={styles.stackToggle} aria-hidden="true" tabIndex={-1}>
          {isCollapsed ? "▶" : "▼"}
        </button>
        <h3 className={styles.stackName}>{runner.name}</h3>
        <span className={styles.runnerUrl}>{runner.url}</span>
        {runner.version && (
          <span
            className={`${styles.runnerVersionBadge} ${
              hasVersionUpdate(runner.version, runner.latest_version)
                ? styles.runnerVersionOutdated
                : ""
            }`}
            title={
              hasVersionUpdate(runner.version, runner.latest_version)
                ? `Update available: ${runner.latest_version}`
                : `Dockhand v${runner.version.replace(/^v/, "")}`
            }
          >
            v{runner.version.replace(/^v/, "")}
            {hasVersionUpdate(runner.version, runner.latest_version) && (
              <span className={styles.updateDot} aria-label="Update available" />
            )}
          </span>
        )}
      </div>
      <span className={styles.stackCount}>
        {count} app{count !== 1 ? "s" : ""}
      </span>
    </div>
  );
});

/* ── AppsHeader ────────────────────────────────────────────────────────── */

const AppsHeader = memo(function AppsHeader({
  searchQuery,
  onSearchChange,
  onRefresh,
  refreshing,
  mobileSidebarOpen,
  onMobileSidebarOpen,
  bulkButton,
  isMobile,
}) {
  const [mobileSearchOpen, setMobileSearchOpen] = useState(false);

  useEffect(() => {
    if (!mobileSearchOpen) return;
    const onKeyDown = (e) => {
      if (e.key === "Escape") setMobileSearchOpen(false);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [mobileSearchOpen]);

  return (
    <div className={styles.summaryHeader}>
      <div className={styles.headerContent}>
        <h2 className={styles.summaryHeaderTitle}>
          <span className="sr-only">Apps</span>
        </h2>

        <div className={styles.headerLeft}>
          <div className={styles.desktopOnly}>
            <SearchInput
              value={searchQuery}
              onChange={onSearchChange}
              placeholder="Search apps..."
              className={styles.searchInput}
            />
          </div>
        </div>

        <div className={styles.headerActions}>
          <div className={styles.desktopActionGroup}>
            <div className={styles.buttonContainer}>
              {!isMobile && bulkButton}
              <Button
                onClick={onRefresh}
                disabled={refreshing}
                title={refreshing ? "Refreshing..." : "Refresh apps"}
                variant="outline"
                icon={RefreshCw}
                size="sm"
              >
                {refreshing ? "Refreshing..." : "Refresh"}
              </Button>
            </div>
          </div>

          <div className={styles.mobileActionRow} aria-label="Apps actions">
            <Button
              onClick={onMobileSidebarOpen}
              variant="outline"
              icon={SlidersHorizontal}
              size="sm"
              title="Filters"
              aria-label="Open filters"
              aria-controls="apps-filters-drawer"
              aria-expanded={mobileSidebarOpen ? "true" : "false"}
              className={styles.iconOnlyButton}
            >
              <span className="sr-only">Filters</span>
            </Button>

            <Button
              onClick={() => setMobileSearchOpen(true)}
              variant="outline"
              icon={Search}
              size="sm"
              title="Search"
              aria-label="Search apps"
              className={styles.iconOnlyButton}
            >
              <span className="sr-only">Search</span>
            </Button>

            {isMobile && bulkButton}
            <Button
              onClick={onRefresh}
              disabled={refreshing}
              title={refreshing ? "Refreshing..." : "Refresh"}
              aria-label="Refresh apps"
              variant="outline"
              icon={RefreshCw}
              size="sm"
              className={styles.iconOnlyButton}
            >
              <span className="sr-only">Refresh</span>
            </Button>
          </div>
        </div>
      </div>

      {mobileSearchOpen && (
        <div className={styles.mobileSearchOverlay} role="dialog" aria-label="Search apps">
          <SearchInput
            value={searchQuery}
            onChange={onSearchChange}
            placeholder="Search apps..."
            className={styles.mobileSearchInput}
            autoFocus
          />
          <Button
            onClick={() => setMobileSearchOpen(false)}
            variant="outline"
            icon={X}
            size="sm"
            title="Close search"
            aria-label="Close search"
            className={styles.iconOnlyButton}
          >
            <span className="sr-only">Close</span>
          </Button>
        </div>
      )}
    </div>
  );
});

/* ── ConfirmRunModal ───────────────────────────────────────────────────── */

function formatAge(ts) {
  if (!ts) return null;
  const secs = Math.floor((Date.now() - new Date(ts).getTime()) / 1000);
  if (secs < 60) return `${secs}s ago`;
  if (secs < 3600) return `${Math.floor(secs / 60)}m ago`;
  if (secs < 86400) return `${Math.floor(secs / 3600)}h ago`;
  return `${Math.floor(secs / 86400)}d ago`;
}

const ConfirmRunModal = memo(function ConfirmRunModal({ pending, onConfirm, onCancel }) {
  const { runner, app, op } = pending;
  const lastRun = op.lastRun;
  const dialogRef = useRef(null);

  // Mounted only while a run is pending, so this owns Escape and the Tab trap
  // until it is answered.
  useDialogSemantics(dialogRef, { isOpen: true, onClose: onCancel });

  return (
    <div
      ref={dialogRef}
      className={styles.confirmOverlay}
      role="dialog"
      aria-modal="true"
      aria-labelledby="confirm-run-title"
      tabIndex={-1}
      onClick={(e) => {
        if (e.target === e.currentTarget) onCancel();
      }}
    >
      <div className={styles.confirmModal}>
        <div className={styles.confirmHeader}>
          <span id="confirm-run-title" className={styles.confirmTitle}>
            Run Operation?
          </span>
          <button className={styles.confirmCloseBtn} onClick={onCancel} aria-label="Cancel">
            <X size={18} />
          </button>
        </div>

        <div className={styles.confirmBody}>
          <div className={styles.confirmAppName}>{app.name}</div>
          {app.description && <p className={styles.confirmAppDesc}>{app.description}</p>}

          <div className={styles.confirmMeta}>
            <div className={styles.confirmMetaRow}>
              <span className={styles.confirmMetaLabel}>Operation</span>
              <span className={styles.confirmMetaValue}>{op.label || op.name}</span>
            </div>
            <div className={styles.confirmMetaRow}>
              <span className={styles.confirmMetaLabel}>Runner</span>
              <span className={styles.confirmMetaValue}>{runner.name}</span>
            </div>
            {lastRun && (
              <div className={styles.confirmMetaRow}>
                <span className={styles.confirmMetaLabel}>Last run</span>
                <span
                  className={`${styles.confirmMetaValue} ${
                    lastRun.exitCode === 0 ? styles.confirmLastRunOk : styles.confirmLastRunFail
                  }`}
                >
                  {formatAge(lastRun.startedAt)} · exit {lastRun.exitCode}
                </span>
              </div>
            )}
          </div>

          {op.command ? (
            <div className={styles.confirmCommand}>
              <span className={styles.confirmCommandLabel}>
                Command{op.command.includes("\n") ? "s" : ""}
              </span>
              <pre className={styles.confirmCommandBlock}>{op.command}</pre>
            </div>
          ) : (
            <p className={styles.confirmCommandMissing}>
              Command not available. Update the runner to view the commands this operation runs.
            </p>
          )}

          {op.persistent && (
            <p className={styles.confirmPersistentNote}>
              This operation runs detached on the runner. It keeps going even if this page or docked
              restarts mid-run, and its real result is reconciled once the connection returns.
            </p>
          )}
        </div>

        <div className={styles.confirmFooter}>
          <button className={styles.confirmCancelBtn} onClick={onCancel}>
            Cancel
          </button>
          <button className={styles.confirmRunBtn} onClick={onConfirm} autoFocus>
            Run {op.label || op.name}
          </button>
        </div>
      </div>
    </div>
  );
});

/* ── AppsPage ──────────────────────────────────────────────────────────── */

export default function AppsPage({
  onAppsUpdatesChange,
  onNavigateToRunners,
  onNavigateToIntents,
}) {
  const isMobile = useIsMobile();

  // Data – initialise from module-level cache when available
  const hasCachedData = cachedRunners !== null;
  const [runners, setRunners] = useState(cachedRunners || []);
  const [apps, setApps] = useState(cachedApps || {}); // runnerId → app[]
  const [loading, setLoading] = useState(!hasCachedData);
  const [refreshing, setRefreshing] = useState(false);
  const [appErrors, setAppErrors] = useState({}); // runnerId → string
  // The runner list itself failed to load. Distinct from "there are no
  // runners": without it the page rendered the "No runners configured" empty
  // state over a transport failure.
  const [runnersError, setRunnersError] = useState(null);

  // UI state
  const [search, setSearch] = useState("");
  const [view, setView] = useState(APPS_VIEWS.UPDATES);
  const [selectedRunners, setSelectedRunners] = useState(new Set());
  const [collapsedSections, setCollapsedSections] = useState(new Set());
  const [mobileSidebarOpen, setMobileSidebarOpen] = useState(false);
  const [bulkMode, setBulkMode] = useState(false);
  const [pendingRun, setPendingRun] = useState(null); // { runner, app, op } — confirmation
  const [tasksOpen, setTasksOpen] = useState(false); // unified tasks modal open
  const [activeTaskId, setActiveTaskId] = useState(null); // task selected in the modal
  const [updatingRunners, setUpdatingRunners] = useState(new Set()); // runnerIds being updated
  // Runner-update poll timers, tracked so unmount can cancel a chain that was
  // scheduled after an await — the mount cleanup would already have run by then.
  const updateTimersRef = useRef(new Set());
  const mountedRef = useRef(true);
  const { tasks, startTask, startTasks, runningKeys, dismissTask, dismissAll } =
    useOperationTasks();

  /* ── Data fetching ──────────────────────────────────────────────────── */

  const fetchAppsForRunner = useCallback(async (runner) => {
    // Session guard: a response that lands after logout must never repopulate
    // the module cache — the next user would be served the previous user's
    // private runner/app data while their own request is still pending.
    const gen = getSessionGeneration();
    try {
      const { data } = await axios.get(`${API_BASE_URL}/api/runners/${runner.id}/apps`);
      if (isSessionStale(gen)) return;
      const runnerApps = data.apps || [];
      setApps((prev) => {
        const next = { ...prev, [runner.id]: runnerApps };
        cachedApps = next;
        return next;
      });
      setAppErrors((prev) => ({ ...prev, [runner.id]: null }));
    } catch (err) {
      if (isSessionStale(gen)) return;
      setAppErrors((prev) => ({
        ...prev,
        [runner.id]: err.response?.data?.error || err.message,
      }));
      setApps((prev) => {
        const next = { ...prev, [runner.id]: [] };
        cachedApps = next;
        return next;
      });
    }
  }, []);

  const fetchAll = useCallback(
    async (isRefresh = false) => {
      const gen = getSessionGeneration();
      if (isRefresh) setRefreshing(true);
      else setLoading(true);

      try {
        const runnersResult = await graphqlClient.query(RUNNERS_QUERY).toPromise();
        if (isSessionStale(gen)) return; // logout mid-flight: not this session's data
        // A GraphQL error must not be mistaken for "no runners": committing
        // and caching an empty list would blank the page for the whole session.
        if (runnersResult.error) throw new Error(runnersResult.error.message);
        const list = (runnersResult.data?.runners || [])
          .map(mapGraphRunner)
          .filter((r) => r.enabled !== 0);
        setRunnersError(null);
        setRunners(list);
        cachedRunners = list;
        await Promise.all(list.map(fetchAppsForRunner));
      } catch (err) {
        console.error("AppsPage: failed to fetch runners", err);
        if (!isSessionStale(gen)) {
          setRunnersError(err.message || "The runner list could not be loaded.");
        }
      } finally {
        if (!isSessionStale(gen)) {
          setLoading(false);
          setRefreshing(false);
        }
      }
    },
    [fetchAppsForRunner]
  );

  const initialFetchDoneRef = useRef(false);
  useEffect(() => {
    if (initialFetchDoneRef.current) return;
    initialFetchDoneRef.current = true;
    // If we have cached data, refresh silently in the background;
    // otherwise do a full load (shows spinner).
    fetchAll(hasCachedData);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- hasCachedData is captured once at mount
  }, [fetchAll]);

  // Refresh runner/app data every 5 minutes to pick up version updates
  const lastFetchTimeRef = useRef(Date.now());
  useEffect(() => {
    const VISIBILITY_COOLDOWN_MS = 60_000; // 60s minimum between refocus refreshes

    const handleVisibilityChange = () => {
      if (document.visibilityState === "visible") {
        const elapsed = Date.now() - lastFetchTimeRef.current;
        if (elapsed >= VISIBILITY_COOLDOWN_MS) {
          lastFetchTimeRef.current = Date.now();
          fetchAll(true);
        }
      }
    };

    document.addEventListener("visibilitychange", handleVisibilityChange);

    const id = setInterval(
      () => {
        if (document.visibilityState === "visible") {
          lastFetchTimeRef.current = Date.now();
          fetchAll(true);
        }
      },
      5 * 60 * 1000
    );

    return () => {
      document.removeEventListener("visibilitychange", handleVisibilityChange);
      clearInterval(id);
    };
  }, [fetchAll]);

  /* ── Derived data ──────────────────────────────────────────────────── */

  const enabledRunners = useMemo(() => runners.filter((r) => r.enabled !== 0), [runners]);

  const filteredRunners = useMemo(
    () =>
      selectedRunners.size === 0
        ? enabledRunners
        : enabledRunners.filter((r) => selectedRunners.has(r.id)),
    [enabledRunners, selectedRunners]
  );

  // Flat list of all apps across all filtered runners (search applied)
  const allApps = useMemo(() => {
    const q = search.trim().toLowerCase();
    return filteredRunners.flatMap((runner) =>
      (apps[runner.id] || [])
        .filter(
          (app) =>
            !q ||
            app.name.toLowerCase().includes(q) ||
            (app.description || "").toLowerCase().includes(q) ||
            runner.name.toLowerCase().includes(q)
        )
        .map((app) => ({ app, runner }))
    );
  }, [filteredRunners, apps, search]);

  // Apps that have version or system updates
  const appsWithUpdatesList = useMemo(
    () =>
      enabledRunners.flatMap((runner) =>
        (apps[runner.id] ?? []).filter(appHasUpdate).map((app) => ({ app, runner }))
      ),
    [enabledRunners, apps]
  );

  const totalApps = useMemo(
    () => enabledRunners.reduce((sum, r) => sum + (apps[r.id]?.length ?? 0), 0),
    [enabledRunners, apps]
  );

  // Notify parent of update count changes
  useEffect(() => {
    if (onAppsUpdatesChange) {
      onAppsUpdatesChange(appsWithUpdatesList.length);
    }
  }, [appsWithUpdatesList.length, onAppsUpdatesChange]);

  /* ── Handlers ──────────────────────────────────────────────────────── */

  const handleToggleSection = useCallback((key) => {
    setCollapsedSections((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  }, []);

  const changeView = (next) => {
    if (next !== view) setBulkMode(false);
    setView(next);
  };

  const handleBulkRun = (items, action) => {
    const id = startTasks(items, action);
    setBulkMode(false);
    setActiveTaskId(id);
    setTasksOpen(true);
  };

  const handleRun = useCallback((runner, app, op) => {
    setPendingRun({ runner, app, op });
  }, []);

  const handleConfirmRun = useCallback(() => {
    if (!pendingRun) return;
    const { runner, app, op } = pendingRun;
    setPendingRun(null);
    const id = startTask(runner, app, op);
    setActiveTaskId(id);
    setTasksOpen(true);
  }, [pendingRun, startTask]);

  // Auto-close the tasks modal once every task has been dismissed.
  useEffect(() => {
    if (tasksOpen && tasks.length === 0) setTasksOpen(false);
  }, [tasksOpen, tasks.length]);

  // When a task truly finishes (done/error), refresh apps so op.active / lastRun
  // / version badges reflect the completed run. Reconnecting tasks are still
  // running on the runner, so we don't refresh for those.
  const seenFinishedRef = useRef(new Set());
  useEffect(() => {
    const newly = tasks.filter(
      (t) =>
        (t.status === STATUS.DONE || t.status === STATUS.ERROR) &&
        !seenFinishedRef.current.has(t.id)
    );
    if (newly.length) {
      newly.forEach((t) => seenFinishedRef.current.add(t.id));
      // Several operations can finish together. Refresh only affected hosts,
      // once each, rather than reloading the entire fleet per completion.
      const affected = new Set(newly.map((t) => t.runnerId));
      enabledRunners.filter((r) => affected.has(r.id)).forEach(fetchAppsForRunner);
    }
  }, [tasks, enabledRunners, fetchAppsForRunner]);

  const closeMobileSidebar = useCallback(() => setMobileSidebarOpen(false), []);
  const openMobileSidebar = useCallback(() => setMobileSidebarOpen(true), []);

  // Track every update-poll timer so unmount can cancel the chain, and stop
  // firing health mutations / refreshes once this instance is gone.
  useEffect(() => {
    mountedRef.current = true;
    const timers = updateTimersRef.current;
    return () => {
      mountedRef.current = false;
      timers.forEach(clearTimeout);
      timers.clear();
    };
  }, []);

  const scheduleTimer = useCallback((fn, ms) => {
    const id = setTimeout(() => {
      updateTimersRef.current.delete(id);
      fn();
    }, ms);
    updateTimersRef.current.add(id);
  }, []);

  const handleUpdate = useCallback(
    async (runner) => {
      // Captured before the first mutation: the poll below keeps firing health
      // mutations for up to 90s, and a timer started by a dead session must not
      // keep pinging (or refreshing) under whoever is signed in now.
      const gen = getSessionGeneration();
      const clearUpdating = () =>
        setUpdatingRunners((prev) => {
          const next = new Set(prev);
          next.delete(runner.id);
          return next;
        });
      setUpdatingRunners((prev) => new Set(prev).add(runner.id));
      try {
        await updateRunnerBinary(runner.id);
        // Unmounted or logged out mid-flight: creating the poll chain here
        // would outlive the unmount cleanup, which already ran.
        if (!mountedRef.current || isSessionStale(gen)) return;

        // Poll health until the runner comes back with the new version (up to 90s)
        const targetVersion = runner.latest_version?.replace(/^v/, "");
        let attempts = 0;
        const maxAttempts = 30; // 30 × 3s = 90s

        const poll = async () => {
          if (!mountedRef.current || isSessionStale(gen)) return;
          if (attempts >= maxAttempts) {
            clearUpdating();
            fetchAll(true);
            return;
          }
          attempts++;
          try {
            const data = await checkRunnerHealth(runner.id);
            if (!mountedRef.current || isSessionStale(gen)) return;
            const currentVersion = data.health?.version?.replace(/^v/, "");
            if (data.online && currentVersion && currentVersion === targetVersion) {
              clearUpdating();
              fetchAll(true);
              return;
            }
          } catch {
            // Runner still restarting — keep polling
            if (!mountedRef.current || isSessionStale(gen)) return;
          }
          scheduleTimer(poll, 3000);
        };

        // Give the runner a few seconds to begin the update before polling
        scheduleTimer(poll, 5000);
      } catch (err) {
        console.error("AppsPage: runner update failed", err);
        if (mountedRef.current && !isSessionStale(gen)) clearUpdating();
      }
    },
    [fetchAll, scheduleTimer]
  );

  /* ── Render helpers ────────────────────────────────────────────────── */

  const renderGrid = (items, showRunner = true) => (
    <div className={styles.grid}>
      {items.map(({ app, runner }) => (
        <AppCard
          key={`${runner.id}:${app.name}`}
          app={app}
          runner={runner}
          onRun={handleRun}
          showRunner={showRunner}
          runningKeys={runningKeys}
        />
      ))}
    </div>
  );

  const renderGrouped = (items) =>
    filteredRunners.map((runner) => {
      const q = search.trim().toLowerCase();
      const runnerApps = (apps[runner.id] || []).filter(
        (app) =>
          !q ||
          app.name.toLowerCase().includes(q) ||
          (app.description || "").toLowerCase().includes(q)
      );

      const visibleApps = runnerApps;

      const sectionKey = String(runner.id);
      const isCollapsed = collapsedSections.has(sectionKey);
      const error = appErrors[runner.id];

      return (
        <div key={runner.id} className={styles.section}>
          <RunnerSectionHeader
            sectionKey={sectionKey}
            runner={runner}
            count={visibleApps.length}
            isCollapsed={isCollapsed}
            onToggle={handleToggleSection}
          />
          {!isCollapsed && (
            <>
              {hasVersionUpdate(runner.version, runner.latest_version) && (
                <RunnerUpdateCard
                  runner={runner}
                  onUpdate={handleUpdate}
                  updating={updatingRunners.has(runner.id)}
                />
              )}
              {error && <p className={styles.runnerError}>{error}</p>}
              {!error && visibleApps.length === 0 && (
                <p className={styles.noOps}>No apps configured on this runner.</p>
              )}
              {!error &&
                visibleApps.length > 0 &&
                renderGrid(
                  visibleApps.map((app) => ({ app, runner })),
                  false
                )}
            </>
          )}
        </div>
      );
    });

  /* ── Content area ─────────────────────────────────────────────────── */

  const renderContent = () => {
    if (loading) {
      return <AppsPageSkeleton />;
    }

    // Which runners this page could not read, named. Every "nothing here"
    // state below has to say so, otherwise an unreachable fleet is rendered
    // identically to a genuinely empty one.
    const failedRunners = enabledRunners.filter((r) => appErrors[r.id]);
    const failedRunnerNotice =
      failedRunners.length === 0 ? null : (
        <Alert variant="error" role="alert">
          Could not read apps from {failedRunners.map((r) => r.name).join(", ")}:{" "}
          {failedRunners.map((r) => appErrors[r.id]).join("; ")}
        </Alert>
      );
    // Apps whose latest version could not be looked up. They cannot show an
    // update, so without this a GitHub outage or rate limit reads as "no apps
    // with pending updates".
    const uncheckedApps = filteredRunners.flatMap((r) =>
      (apps[r.id] || []).filter((app) => app.latestVersionError)
    );
    const uncheckedNotice = uncheckedApps.length > 0 && (
      <Alert variant="warning" role="status">
        Could not check the latest version of{" "}
        {[...new Set(uncheckedApps.map((app) => app.name))].join(", ")}:{" "}
        {[...new Set(uncheckedApps.map((app) => app.latestVersionError))].join("; ")}
      </Alert>
    );
    // True when there is no successful read left to speak for an empty list.
    const everyReadFailed =
      failedRunners.length > 0 && failedRunners.length === enabledRunners.length;

    if (enabledRunners.length === 0) {
      // The banner above already explains this case: an empty list that came
      // from a failed read is not the same fact as "no runners configured".
      if (runnersError) return null;
      return (
        <div className={styles.emptyStateMessage}>
          <Cpu size={40} style={{ opacity: 0.3, marginBottom: 12 }} />
          <p className={styles.emptyStateText}>
            No runners configured. Add a runner in{" "}
            <span className={styles.emptyStateLink}>Settings → Runners</span> to see apps here.
          </p>
        </div>
      );
    }

    // History view — full-width, bypasses sidebar grid layout. Checked before
    // the "no apps" empty state: a failed app read leaves zero apps behind, and
    // History is exactly where the user goes to find out what happened.
    if (view === APPS_VIEWS.HISTORY) {
      return <AppsHistoryTab runners={enabledRunners} />;
    }

    if (totalApps === 0) {
      return (
        <>
          {failedRunnerNotice}
          {!everyReadFailed && (
            <div className={styles.emptyStateMessage}>
              <p className={styles.emptyStateText}>
                No apps found. Add apps to your dockhand config file on each runner.
              </p>
            </div>
          )}
        </>
      );
    }

    // Updates filter
    if (view === APPS_VIEWS.UPDATES) {
      const updateItems = appsWithUpdatesList.filter(({ app, runner }) => {
        if (selectedRunners.size > 0 && !selectedRunners.has(runner.id)) return false;
        const q = search.trim().toLowerCase();
        return !q || app.name.toLowerCase().includes(q) || runner.name.toLowerCase().includes(q);
      });

      if (!bulkMode && updateItems.length === 0) {
        return (
          <>
            {failedRunnerNotice}
            {uncheckedNotice}
            {!everyReadFailed && (
              <div className={styles.emptyStateMessage}>
                <p className={styles.emptyStateText}>No apps with pending updates.</p>
              </div>
            )}
          </>
        );
      }

      return (
        <div className={styles.appsContainer}>
          {failedRunnerNotice}
          {uncheckedNotice}
          {bulkMode ? (
            <BulkAppGrid
              items={updateItems}
              runningKeys={runningKeys}
              onRun={handleBulkRun}
              refreshing={refreshing || !!runnersError}
            />
          ) : (
            renderGrid(updateItems)
          )}
        </div>
      );
    }

    if (allApps.length === 0 && search) {
      return (
        <>
          {failedRunnerNotice}
          <div className={styles.emptyStateMessage}>
            <p className={styles.emptyStateText}>
              No apps match <strong>&ldquo;{search}&rdquo;</strong>.
            </p>
          </div>
        </>
      );
    }

    if (view === APPS_VIEWS.GROUPED) {
      return <div className={styles.appsContainer}>{renderGrouped(allApps)}</div>;
    }

    const updateableRunners = filteredRunners.filter((r) =>
      hasVersionUpdate(r.version, r.latest_version)
    );
    return (
      <div className={styles.appsContainer}>
        {failedRunnerNotice}
        {uncheckedNotice}
        {updateableRunners.length > 0 && (
          <div className={styles.updateCards}>
            {updateableRunners.map((r) => (
              <RunnerUpdateCard
                key={r.id}
                runner={r}
                onUpdate={handleUpdate}
                updating={updatingRunners.has(r.id)}
              />
            ))}
          </div>
        )}
        {renderGrid(allApps)}
      </div>
    );
  };

  const sidebar = (
    <AppsSidebar
      view={view}
      onViewChange={changeView}
      runners={enabledRunners}
      selectedRunners={selectedRunners}
      onSelectedRunnersChange={setSelectedRunners}
      totalOps={totalApps}
      updatesCount={appsWithUpdatesList.length}
      onManageSources={onNavigateToRunners}
      onManageIntents={onNavigateToIntents}
    />
  );

  return (
    <div className={styles.appsPage}>
      <AppsHeader
        isMobile={isMobile}
        bulkButton={
          view === APPS_VIEWS.UPDATES && (
            <Button
              size="sm"
              variant="outline"
              icon={bulkMode ? X : ListChecks}
              aria-expanded={bulkMode}
              disabled={!bulkMode && (loading || !appsWithUpdatesList.length || !!runnersError)}
              onClick={() => setBulkMode((value) => !value)}
            >
              {bulkMode ? "Cancel" : "Bulk actions"}
            </Button>
          )
        }
        searchQuery={search}
        onSearchChange={(e) => setSearch(e.target.value)}
        onRefresh={() => fetchAll(true)}
        refreshing={refreshing}
        mobileSidebarOpen={mobileSidebarOpen}
        onMobileSidebarOpen={openMobileSidebar}
      />

      <div className={styles.sidebarLayout}>
        {/* Desktop sidebar */}
        {!isMobile && (
          <ErrorBoundary>
            <div className={styles.sidebar} role="complementary" aria-label="Apps filters">
              {sidebar}
            </div>
          </ErrorBoundary>
        )}

        {/* Mobile drawer */}
        <ErrorBoundary>
          <MobileDrawer
            isOpen={mobileSidebarOpen}
            onClose={closeMobileSidebar}
            title="Filters"
            ariaLabel="Apps filters"
          >
            <AppsSidebar
              view={view}
              onViewChange={(v) => {
                changeView(v);
                closeMobileSidebar();
              }}
              runners={enabledRunners}
              selectedRunners={selectedRunners}
              onSelectedRunnersChange={setSelectedRunners}
              totalOps={totalApps}
              updatesCount={appsWithUpdatesList.length}
              onManageSources={onNavigateToRunners}
              onManageIntents={onNavigateToIntents}
            />
          </MobileDrawer>
        </ErrorBoundary>

        {/* Content */}
        <div className={styles.contentArea}>
          {runnersError && (
            <Alert variant="error" role="alert" className={styles.loadError}>
              The runner list could not be loaded: {runnersError} The apps shown here are only what
              an earlier read returned.{" "}
              <Button onClick={() => fetchAll(true)} size="sm">
                Retry
              </Button>
            </Alert>
          )}
          {renderContent()}
        </div>
      </div>

      {pendingRun && (
        <ConfirmRunModal
          pending={pendingRun}
          onConfirm={handleConfirmRun}
          onCancel={() => setPendingRun(null)}
        />
      )}

      {!tasksOpen && (
        <OperationTasksDock
          tasks={tasks}
          onOpen={() => {
            if (!tasks.find((t) => t.id === activeTaskId)) {
              const firstActive = tasks.find(
                (t) => t.status === STATUS.RUNNING || t.status === STATUS.RECONNECTING
              );
              setActiveTaskId((firstActive || tasks[0])?.id ?? null);
            }
            setTasksOpen(true);
          }}
        />
      )}

      {tasksOpen && (
        <OperationTasksModal
          tasks={tasks}
          activeTaskId={activeTaskId}
          onSelectTask={setActiveTaskId}
          onDismiss={dismissTask}
          onDismissAll={dismissAll}
          onClose={() => setTasksOpen(false)}
        />
      )}
    </div>
  );
}
