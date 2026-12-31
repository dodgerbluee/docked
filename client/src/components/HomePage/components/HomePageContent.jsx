/**
 * HomePage content component
 */

import React, { lazy, Suspense, useCallback, useEffect, useRef, useState } from "react";
import PropTypes from "prop-types";
import { useNavigate } from "react-router-dom";
import TabNavigation from "../../TabNavigation/TabNavigation";
import MobileNavigation from "../../Navigation/MobileNavigation";
import RateLimitError from "../../ErrorDisplay/RateLimitError";
import LoadingSpinner from "../../ui/LoadingSpinner";
import { TAB_NAMES, CONTENT_TABS } from "../../../constants/apiConstants";
import { SETTINGS_TABS } from "../../../constants/settings";
import { ADMIN_TABS } from "../../../constants/admin";
import { adminPath, settingsPath } from "../../../constants/routes";

// Lazy-loaded tab pages — only one is active at a time
const SummaryPage = lazy(() => import("../../../pages/SummaryPage"));
const TrackedAppsPage = lazy(() => import("../../../pages/TrackedAppsPage"));
const ContainersPage = lazy(() => import("../../../pages/ContainersPage"));
const AppsPage = lazy(() => import("../../../pages/AppsPage"));
const AnalyticsPage = lazy(() => import("../../../pages/AnalyticsPage"));
const SettingsPage = lazy(() => import("../../../pages/SettingsPage"));
const AdminPage = lazy(() => import("../../../pages/AdminPage"));

/**
 * HomePage content component
 * @param {Object} props
 */
const HomePageContent = ({
  instanceAdmin,
  activeTab,
  contentTab,
  containers,
  containersWithUpdates,
  trackedAppsBehind,
  loading,
  pulling,
  error,
  pullError,
  pullSuccess,
  sourceInstances,
  unusedImages,
  unusedImagesCount,
  unusedImagesError,
  trackedApps,
  dismissedTrackedAppNotifications,
  containersBySource,
  loadingInstances,
  dockerHubDataPulled,
  dataFetched,
  lastPullTime,
  successfullyUpdatedContainersRef,
  selectedSourceInstances,
  account,
  accountError,
  refreshAccount,
  avatar,
  colorScheme,
  setActiveTab,
  setContentTab,
  setSelectedSourceInstances,
  setError,
  setContainers,
  setUnusedImages,
  setUnusedImagesCount,
  fetchContainers,
  fetchUnusedImages,
  fetchTrackedApps,
  handlePull,
  handleBatchPull,
  handleBatchTrackedAppsCheck,
  handleUsernameUpdate,
  handlePasswordUpdateSuccessWithNavigation,
  handleAvatarChange,
  handleRecentAvatarsChange,
  handleAvatarUploaded,
  handleBatchConfigUpdate,
  handleColorSchemeChange,
  handleClear,
  handleClearGitHubCache,
  handleLogoutWithCleanup,
  containerUpgrade,
}) => {
  const [appsWithUpdates, setAppsWithUpdates] = useState(0);

  const navigate = useNavigate();
  const openSources = useCallback(() => navigate(settingsPath(SETTINGS_TABS.SOURCES)), [navigate]);
  const openRepoSettings = useCallback(
    () => navigate(settingsPath(SETTINGS_TABS.REPOS)),
    [navigate]
  );
  // The server log belongs to the admin; the hint about it is not for others.
  const openLogs = useCallback(() => navigate(adminPath(ADMIN_TABS.LOGS)), [navigate]);

  // Render summary page
  const renderSummary = useCallback(() => {
    const isLoading = loading;
    return (
      <SummaryPage
        sourceInstances={sourceInstances}
        containers={containers}
        unusedImages={unusedImages}
        unusedImagesCount={unusedImagesCount}
        trackedApps={trackedApps}
        dismissedTrackedAppNotifications={dismissedTrackedAppNotifications}
        onNavigateToContainers={() => setActiveTab(TAB_NAMES.CONTAINERS)}
        onNavigateToTrackedApps={() => setActiveTab(TAB_NAMES.TRACKED_APPS)}
        onNavigateToAnalytics={() => setActiveTab(TAB_NAMES.ANALYTICS)}
        onSetSelectedSourceInstances={setSelectedSourceInstances}
        onSetContentTab={setContentTab}
        isLoading={isLoading}
        dataFetched={dataFetched}
        onAddInstance={openSources}
      />
    );
  }, [
    loading,
    dataFetched,
    containers,
    sourceInstances,
    unusedImages,
    unusedImagesCount,
    trackedApps,
    dismissedTrackedAppNotifications,
    setActiveTab,
    setSelectedSourceInstances,
    setContentTab,
    openSources,
  ]);

  // Render tracked apps
  const renderTrackedApps = useCallback(() => {
    return (
      <TrackedAppsPage
        onDeleteTrackedApp={fetchTrackedApps}
        onUpgradeTrackedApp={fetchTrackedApps}
        onEditTrackedApp={fetchTrackedApps}
        onNavigateToSettings={openRepoSettings}
      />
    );
  }, [fetchTrackedApps, openRepoSettings]);

  // Track previous tab to detect navigation
  const previousTabRef = useRef(activeTab);
  // Track last fetchContainers time to avoid re-fetching on rapid tab switches
  const lastContainerFetchRef = useRef(0);
  const MIN_FETCH_INTERVAL_MS = 30000; // 30 seconds minimum between tab-switch fetches

  // Scroll to top on tab change (important for mobile UX)
  useEffect(() => {
    if (previousTabRef.current !== activeTab) {
      window.scrollTo(0, 0);
    }
  }, [activeTab]);

  // Automatically refresh containers when navigating to Containers or Summary tabs
  // This ensures containers are refreshed and update status is re-evaluated
  useEffect(() => {
    const previousTab = previousTabRef.current;
    const currentTab = activeTab;

    // Update ref unconditionally so the guard never re-fires due to a stale ref
    // (e.g. when fetchContainers identity changes but the tab didn't)
    previousTabRef.current = currentTab;

    // Only refresh if we're navigating TO Containers or Summary (not FROM them)
    // This prevents unnecessary refreshes when already on those tabs
    if (
      previousTab !== currentTab &&
      (currentTab === TAB_NAMES.CONTAINERS || currentTab === TAB_NAMES.SUMMARY)
    ) {
      // Skip if we fetched recently (e.g. user switching tabs rapidly)
      const now = Date.now();
      if (now - lastContainerFetchRef.current < MIN_FETCH_INTERVAL_MS) {
        return;
      }

      // Refresh containers with update status re-evaluation
      // This fetches fresh data from the runners and re-checks if updates are still needed
      if (fetchContainers) {
        // Use a small delay to avoid refreshing too frequently during rapid navigation
        // But don't delay too much - we want fresh data quickly
        const timeoutId = setTimeout(() => {
          lastContainerFetchRef.current = Date.now();
          fetchContainers(false, null); // showLoading=false, instanceUrl=null
        }, 100); // Reduced delay from 300ms to 100ms for faster refresh

        return () => clearTimeout(timeoutId);
      }
    }
  }, [activeTab, fetchContainers]);

  const isSection = activeTab === TAB_NAMES.SETTINGS || activeTab === TAB_NAMES.ADMIN;
  const navigation = {
    activeTab,
    containersWithUpdates,
    trackedAppsBehind,
    appsWithUpdates,
    // The links change the page; coming back to the containers starts afresh.
    onTabChange: (tab) => {
      if (tab === TAB_NAMES.CONTAINERS) {
        setSelectedSourceInstances(new Set());
        setContentTab(CONTENT_TABS.UPDATES);
      }
    },
  };

  return (
    <div className="homepage-container">
      {!isSection && <TabNavigation {...navigation} />}
      <MobileNavigation {...navigation} />

      {/* Tab Content */}
      <main className="tab-content">
        <Suspense fallback={<LoadingSpinner />}>
          {activeTab === TAB_NAMES.SETTINGS && (
            <SettingsPage
              account={account}
              accountError={accountError}
              refreshAccount={refreshAccount}
              avatar={avatar}
              containers={containers}
              sourceInstances={sourceInstances}
              onUsernameUpdate={handleUsernameUpdate}
              onLogout={handleLogoutWithCleanup}
              onPasswordUpdateSuccess={handlePasswordUpdateSuccessWithNavigation}
              onAvatarChange={handleAvatarChange}
              onRecentAvatarsChange={handleRecentAvatarsChange}
              onAvatarUploaded={handleAvatarUploaded}
              onBatchConfigUpdate={handleBatchConfigUpdate}
              onTriggerBatch={handleBatchPull}
              onTriggerTrackedAppsBatch={handleBatchTrackedAppsCheck}
              colorScheme={colorScheme}
              onColorSchemeChange={handleColorSchemeChange}
              onClearSourceData={handleClear}
              onClearTrackedAppData={handleClearGitHubCache}
            />
          )}
          {activeTab === TAB_NAMES.ADMIN && <AdminPage account={account} />}
          {!isSection && (
            <>
              {/* Only show container-fetch errors on tabs that use container data */}
              {(activeTab === TAB_NAMES.SUMMARY || activeTab === TAB_NAMES.CONTAINERS) && (
                <RateLimitError
                  error={error}
                  onDismiss={() => setError(null)}
                  onRetry={handlePull}
                  pulling={pulling}
                  loading={loading}
                />
              )}

              {activeTab === TAB_NAMES.SUMMARY && renderSummary()}
              {/* AppsPage is always mounted so it can report update counts for the tab badge */}
              <div style={activeTab !== TAB_NAMES.APPS ? { display: "none" } : undefined}>
                <AppsPage
                  onAppsUpdatesChange={setAppsWithUpdates}
                  onNavigateToRunners={openSources}
                  onNavigateToIntents={openSources}
                />
              </div>
              {activeTab === TAB_NAMES.ANALYTICS && (
                <AnalyticsPage sourceInstances={sourceInstances} />
              )}
              {activeTab === TAB_NAMES.CONTAINERS && (
                <ContainersPage
                  sourceInstances={sourceInstances}
                  containers={containers}
                  unusedImages={unusedImages}
                  unusedImagesCount={unusedImagesCount}
                  unusedImagesError={unusedImagesError}
                  containersBySource={containersBySource}
                  loadingInstances={loadingInstances}
                  dockerHubDataPulled={dockerHubDataPulled}
                  lastPullTime={lastPullTime}
                  successfullyUpdatedContainersRef={successfullyUpdatedContainersRef}
                  onContainersUpdate={setContainers}
                  onUnusedImagesUpdate={setUnusedImages}
                  onUnusedImagesCountUpdate={setUnusedImagesCount}
                  onPullDockerHub={handlePull}
                  pullingDockerHub={pulling}
                  pullError={pullError}
                  pullSuccess={pullSuccess}
                  selectedSourceInstances={selectedSourceInstances}
                  onSetSelectedSourceInstances={setSelectedSourceInstances}
                  contentTab={contentTab}
                  onSetContentTab={setContentTab}
                  containerUpgradeFromProps={containerUpgrade}
                  fetchContainers={fetchContainers}
                  fetchUnusedImages={fetchUnusedImages}
                  onNavigateToLogs={instanceAdmin ? openLogs : undefined}
                  onManageSources={openSources}
                  onManageIntents={openSources}
                />
              )}
              {activeTab === TAB_NAMES.TRACKED_APPS && renderTrackedApps()}
            </>
          )}
        </Suspense>
      </main>
    </div>
  );
};

HomePageContent.propTypes = {
  instanceAdmin: PropTypes.bool,
  activeTab: PropTypes.string.isRequired,
  contentTab: PropTypes.string.isRequired,
  containers: PropTypes.array.isRequired,
  containersWithUpdates: PropTypes.array.isRequired,
  trackedAppsBehind: PropTypes.number.isRequired,
  loading: PropTypes.bool.isRequired,
  pulling: PropTypes.bool.isRequired,
  error: PropTypes.string,
  pullError: PropTypes.string,
  pullSuccess: PropTypes.string,
  sourceInstances: PropTypes.array.isRequired,
  unusedImages: PropTypes.array.isRequired,
  unusedImagesCount: PropTypes.number.isRequired,
  unusedImagesError: PropTypes.string,
  trackedApps: PropTypes.array.isRequired,
  dismissedTrackedAppNotifications: PropTypes.object.isRequired,
  containersBySource: PropTypes.object.isRequired,
  loadingInstances: PropTypes.instanceOf(Set).isRequired,
  dockerHubDataPulled: PropTypes.bool.isRequired,
  lastPullTime: PropTypes.instanceOf(Date),
  successfullyUpdatedContainersRef: PropTypes.object.isRequired,
  selectedSourceInstances: PropTypes.instanceOf(Set).isRequired,
  account: PropTypes.object,
  accountError: PropTypes.string,
  refreshAccount: PropTypes.func.isRequired,
  avatar: PropTypes.string,
  colorScheme: PropTypes.string.isRequired,
  setActiveTab: PropTypes.func.isRequired,
  setContentTab: PropTypes.func.isRequired,
  setSelectedSourceInstances: PropTypes.func.isRequired,
  setError: PropTypes.func.isRequired,
  setContainers: PropTypes.func.isRequired,
  setUnusedImages: PropTypes.func.isRequired,
  setUnusedImagesCount: PropTypes.func.isRequired,
  fetchContainers: PropTypes.func.isRequired,
  fetchUnusedImages: PropTypes.func.isRequired,
  fetchTrackedApps: PropTypes.func.isRequired,
  handlePull: PropTypes.func.isRequired,
  handleBatchPull: PropTypes.func.isRequired,
  handleBatchTrackedAppsCheck: PropTypes.func.isRequired,
  handleUsernameUpdate: PropTypes.func.isRequired,
  handlePasswordUpdateSuccessWithNavigation: PropTypes.func.isRequired,
  handleAvatarChange: PropTypes.func.isRequired,
  handleRecentAvatarsChange: PropTypes.func.isRequired,
  handleAvatarUploaded: PropTypes.func.isRequired,
  handleBatchConfigUpdate: PropTypes.func.isRequired,
  handleColorSchemeChange: PropTypes.func.isRequired,
  handleClear: PropTypes.func.isRequired,
  handleClearGitHubCache: PropTypes.func.isRequired,
  handleLogoutWithCleanup: PropTypes.func.isRequired,
  containerUpgrade: PropTypes.object,
};

export default HomePageContent;
