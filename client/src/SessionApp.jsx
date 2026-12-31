import React, { useState, useRef } from "react";
import { Navigate, useLocation } from "react-router-dom";
import { useNotifications } from "./hooks/useNotifications";
import { useContainersData } from "./hooks/useContainersData";
import { useBatchProcessing } from "./hooks/useBatchProcessing";
import { useContainerOperations } from "./hooks/useContainerOperations";
import { useSelectionHandlers } from "./hooks/useSelectionHandlers";
import { useAvatarManagement } from "./hooks/useAvatarManagement";
import { useNavigation } from "./hooks/useNavigation";
import { useTheme } from "./hooks/useTheme";
import { useBatchConfig } from "./hooks/useBatchConfig";
import { useTrackedApps } from "./hooks/useTrackedApps";
import { useSourceInstances } from "./hooks/useSourceInstances";
import { useSidebarHeight } from "./hooks/useSidebarHeight";
import { useVersion } from "./hooks/useVersion";
import { useAccount } from "./hooks/useAccount";
import { useTabState } from "./hooks/useTabState";
import { useGitHubCache } from "./hooks/useGitHubCache";
import { useAppInitialization } from "./hooks/useAppInitialization";
import { useContainerUpgrade } from "./hooks/useContainersPage/hooks/useContainerUpgrade";
import HomePage from "./components/HomePage";
import { TAB_NAMES } from "./constants/apiConstants";
import { adminPath, pageForPath, settingsPath } from "./constants/routes";

// Addresses that worked in earlier releases.
const MOVED_PATHS = { "/logs": adminPath("logs"), "/batch": settingsPath("batch") };

/**
 * The entire session-scoped application tree.
 *
 * App.jsx renders this with key={sessionKey}, where sessionKey is bumped on
 * every login/logout/cross-tab session change. That means the WHOLE subtree is
 * unmounted and rebuilt when the identity changes: avatar, batch config,
 * upgrade progress state, pull/clear state, notification dismissals, tab and
 * selection state — every hook that holds user data — die with the session
 * instead of surviving into the next user's view. Hook-level generation guards
 * protect against late async writes; the remount guarantees no *state* crosses
 * the session boundary even when a guard is forgotten.
 */
function SessionApp({
  authToken,
  username,
  userRole,
  instanceAdmin,
  handleUsernameUpdate,
  handlePasswordUpdateSuccess,
  handleLogoutWithCleanup,
}) {
  const { pathname } = useLocation();
  const { account, accountError, refreshAccount } = useAccount();
  const { activeTab, contentTab, setActiveTab, setContentTab } = useTabState();

  // Selection state
  const [selectedSourceInstances, setSelectedSourceInstances] = useState(new Set());
  const [selectedContainers, setSelectedContainers] = useState(new Set());
  const [selectedImages, setSelectedImages] = useState(new Set());
  const [collapsedStacks, setCollapsedStacks] = useState(new Set());
  const [pulling, setPulling] = useState(false);
  const [pullSuccess, setPullSuccess] = useState(null);
  const [pullError, setPullError] = useState(null);
  const [lastPullTime, setLastPullTime] = useState(() => {
    try {
      const stored = localStorage.getItem("lastPullTime");
      if (stored) {
        return new Date(stored);
      }
    } catch (err) {
      console.error("Error loading lastPullTime:", err);
    }
    return null;
  });

  // Theme management - using custom hook
  const { colorScheme, darkMode, fetchColorScheme, handleColorSchemeChange, handleThemeToggle } =
    useTheme(true, authToken);

  // Docker Hub credentials removed - crane/skopeo use system Docker credentials

  // Tracked apps - using custom hook
  const { trackedApps, setTrackedApps, fetchTrackedApps } = useTrackedApps(true, authToken);

  // Avatar management - using custom hook
  const avatarManagement = useAvatarManagement(true, authToken);
  const {
    avatar,
    recentAvatars,
    setRecentAvatars,
    fetchAvatar,
    fetchRecentAvatars,
    handleAvatarChange,
  } = avatarManagement;

  // Version - using custom hook
  const { version } = useVersion();

  // Batch config - using custom hook
  const {
    batchConfig,
    batchConfigError,
    setBatchConfig,
    handleBatchConfigUpdate,
    refetchBatchConfig,
  } = useBatchConfig(true, authToken);

  // Container data management - using custom hook
  // Containers whose upgrade just succeeded, mapped to when that grace period
  // expires (see containerStateHelpers). Suppresses the transient hasUpdate:true
  // from a runner that has not re-reported the container yet.
  const successfullyUpdatedContainersRef = useRef(new Map());
  const containersData = useContainersData(successfullyUpdatedContainersRef);
  const {
    containers,
    stacks,
    runners,
    loading,
    error,
    unusedImages,
    unusedImagesCount,
    unusedImagesError,
    loadingInstances,
    dockerHubDataPulled,
    dataFetched,
    setContainers,
    setStacks,
    setError,
    setUnusedImages,
    setUnusedImagesCount,
    setDockerHubDataPulled,
    setDataFetched,
    fetchContainers,
    fetchUnusedImages,
    updateLastImageDeleteTime,
  } = containersData;

  // GitHub cache management - using custom hook (moved after fetchTrackedApps is available)
  const { handleClearGitHubCache } = useGitHubCache(fetchTrackedApps);

  // Batch processing - using custom hook
  const batchProcessing = useBatchProcessing({
    isAuthenticated: true,
    authToken,
    batchConfig,
    containersData,
    successfullyUpdatedContainersRef,
    setPulling,
    setError,
    setLastPullTime,
    fetchTrackedApps,
    fetchContainers,
  });
  const { handleBatchPull, handleBatchTrackedAppsCheck } = batchProcessing;

  // Container operations - using custom hook
  const containerOperations = useContainerOperations({
    unusedImages,
    setContainers,
    setStacks,
    setUnusedImages,
    setUnusedImagesCount,
    setSelectedContainers,
    setSelectedImages,
    setDockerHubDataPulled,
    setDataFetched,
    setError,
    setPulling,
    setPullSuccess,
    setPullError,
    setClearing: () => {}, // Will be set below
    setDeletingImages: () => {}, // Will be set below
    successfullyUpdatedContainersRef,
    fetchContainers,
    fetchUnusedImages,
    updateLastImageDeleteTime,
  });
  const { handleClear, handlePull } = containerOperations;

  // Container upgrade state lifted to SessionApp so completed upgrade cards persist 10 min when switching tabs
  const containerUpgrade = useContainerUpgrade({
    successfullyUpdatedContainersRef,
    onContainersUpdate: setContainers,
    fetchContainers,
  });

  // Selection handlers - using custom hook
  const selectionHandlers = useSelectionHandlers({
    selectedContainers,
    setSelectedContainers,
    selectedImages,
    setSelectedImages,
    unusedImages,
  });
  const { handleToggleSelect, handleSelectAll, handleToggleImageSelect, handleSelectAllImages } =
    selectionHandlers;

  // Navigation handlers - using custom hook
  const navigation = useNavigation({
    setActiveTab,
    setContentTab,
    setSelectedSourceInstances,
  });
  const { handleNavigateToSummary, handleNavigateToContainers, handleNavigateToTrackedApps } =
    navigation;

  // App initialization - using custom hook
  useAppInitialization({
    isAuthenticated: true,
    authToken,
    fetchColorScheme,
    fetchContainers,
    fetchAvatar,
    fetchRecentAvatars,
    fetchTrackedApps,
    setDataFetched,
    setDockerHubDataPulled,
    setContainers,
    setStacks,
    setUnusedImages,
    setUnusedImagesCount,
    setTrackedApps,
  });

  // Notification management - using custom hook
  const {
    activeContainersWithUpdates,
    activeTrackedAppsBehind,
    versionUpdateInfo,
    notificationCount,
    trackedAppsStats,
    dismissedTrackedAppNotifications,
    handleDismissContainerNotification,
    handleDismissTrackedAppNotification,
    handleDismissVersionUpdateNotification,
  } = useNotifications(containers, trackedApps, instanceAdmin);

  const { trackedAppsBehind } = trackedAppsStats;

  // Source instances management - using custom hook
  const { sourceInstances, containersBySource } = useSourceInstances({ containers, runners });

  // Match sidebar height to stacks container height - using custom hook
  useSidebarHeight(activeTab);

  const toggleStack = (stackKey) => {
    setCollapsedStacks((prev) => {
      const next = new Set(prev);
      if (next.has(stackKey)) {
        next.delete(stackKey);
      } else {
        next.add(stackKey);
      }
      return next;
    });
  };

  if (MOVED_PATHS[pathname]) return <Navigate to={MOVED_PATHS[pathname]} replace />;
  const page = pageForPath(pathname);
  if (!page || (page === TAB_NAMES.ADMIN && !instanceAdmin)) return <Navigate to="/" replace />;

  return (
    <HomePage
      username={username}
      avatar={avatar}
      recentAvatars={recentAvatars}
      account={account}
      accountError={accountError}
      refreshAccount={refreshAccount}
      darkMode={darkMode}
      userRole={userRole}
      instanceAdmin={instanceAdmin}
      authToken={authToken}
      activeTab={activeTab}
      contentTab={contentTab}
      selectedSourceInstances={selectedSourceInstances}
      selectedContainers={selectedContainers}
      selectedImages={selectedImages}
      collapsedStacks={collapsedStacks}
      pulling={pulling}
      loading={loading}
      error={error}
      pullError={pullError}
      pullSuccess={pullSuccess}
      containers={containers}
      stacks={stacks}
      unusedImages={unusedImages}
      unusedImagesCount={unusedImagesCount}
      unusedImagesError={unusedImagesError}
      trackedApps={trackedApps}
      sourceInstances={sourceInstances || []}
      containersBySource={containersBySource}
      loadingInstances={loadingInstances}
      dockerHubDataPulled={dockerHubDataPulled}
      dataFetched={dataFetched}
      lastPullTime={lastPullTime}
      successfullyUpdatedContainersRef={successfullyUpdatedContainersRef}
      notificationCount={notificationCount}
      activeContainersWithUpdates={activeContainersWithUpdates}
      activeTrackedAppsBehind={activeTrackedAppsBehind}
      versionUpdateInfo={versionUpdateInfo}
      dismissedTrackedAppNotifications={dismissedTrackedAppNotifications}
      trackedAppsBehind={trackedAppsBehind}
      setActiveTab={setActiveTab}
      setContentTab={setContentTab}
      setSelectedSourceInstances={setSelectedSourceInstances}
      setError={setError}
      handleNavigateToSummary={handleNavigateToSummary}
      handleNavigateToContainers={handleNavigateToContainers}
      handleNavigateToTrackedApps={handleNavigateToTrackedApps}
      handleDismissContainerNotification={handleDismissContainerNotification}
      handleDismissTrackedAppNotification={handleDismissTrackedAppNotification}
      onDismissVersionUpdateNotification={handleDismissVersionUpdateNotification}
      handleThemeToggle={handleThemeToggle}
      handleLogoutWithCleanup={handleLogoutWithCleanup}
      handleUsernameUpdate={handleUsernameUpdate}
      handlePasswordUpdateSuccessWithNavigation={handlePasswordUpdateSuccess}
      handleAvatarChange={handleAvatarChange}
      handleRecentAvatarsChange={(avatars) => {
        setRecentAvatars(avatars);
        fetchRecentAvatars();
      }}
      handleAvatarUploaded={async () => {
        await fetchAvatar();
      }}
      handleBatchConfigUpdate={handleBatchConfigUpdate}
      handleClear={handleClear}
      handleClearGitHubCache={handleClearGitHubCache}
      handlePull={handlePull}
      handleToggleSelect={handleToggleSelect}
      handleSelectAll={handleSelectAll}
      handleToggleImageSelect={handleToggleImageSelect}
      handleSelectAllImages={handleSelectAllImages}
      handleBatchPull={handleBatchPull}
      handleBatchTrackedAppsCheck={handleBatchTrackedAppsCheck}
      fetchContainers={fetchContainers}
      fetchUnusedImages={fetchUnusedImages}
      fetchRecentAvatars={fetchRecentAvatars}
      fetchAvatar={fetchAvatar}
      fetchTrackedApps={fetchTrackedApps}
      setContainers={setContainers}
      setStacks={setStacks}
      setUnusedImages={setUnusedImages}
      setUnusedImagesCount={setUnusedImagesCount}
      colorScheme={colorScheme}
      handleColorSchemeChange={handleColorSchemeChange}
      batchConfig={batchConfig}
      batchConfigError={batchConfigError}
      refetchBatchConfig={refetchBatchConfig}
      setBatchConfig={setBatchConfig}
      version={version}
      toggleStack={toggleStack}
      containerUpgrade={containerUpgrade}
    />
  );
}

export default SessionApp;
