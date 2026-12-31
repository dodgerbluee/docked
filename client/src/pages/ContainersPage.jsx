import React, { useCallback, useMemo, useState } from "react";
import { useContainerStars } from "./ContainersPage/hooks/useContainerStars";
import PropTypes from "prop-types";
import { useLocation, useNavigate } from "react-router-dom";
import { computeHasUpdate } from "../utils/containerUpdateHelpers";
import { getContainerKey } from "../utils/containerHelpers";
import ErrorModal from "../components/ErrorModal";
import ErrorBoundary from "../components/ErrorBoundary";
import LoadingSpinner from "../components/ui/LoadingSpinner";
import EmptyState from "../components/ui/EmptyState";
import ConfirmDialog from "../components/ui/ConfirmDialog";
import MobileDrawer from "../components/ui/MobileDrawer";
import SourcesSidebar from "../components/containers/SourcesSidebar";
import ContainerDetails from "../components/containers/ContainerDetails";
import ContainersTab from "../components/containers/ContainersTab";
import UnusedTab from "../components/containers/UnusedTab";
import UpgradeHistoryTab from "../components/containers/UpgradeHistoryTab";
import UpgradeProgressModal from "../components/ui/UpgradeProgressModal";
import BatchUpgradeProgressModal from "../components/ui/BatchUpgradeProgressModal";
import { useContainersPage } from "../hooks/useContainersPage";
import { useIsMobile } from "../hooks/useIsMobile";
import { CONTAINERS_CONTENT_TABS } from "../constants/containersPage";
import styles from "./ContainersPage.module.css";
import ContainersHeader from "./ContainersPage/components/ContainersHeader";
import ContainersStatusAlerts from "./ContainersPage/components/ContainersStatusAlerts";
import ContainersToolbarActions from "./ContainersPage/components/ContainersToolbarActions";
import { useDeveloperMode } from "../hooks/useDeveloperMode";
import { containerPath } from "../constants/routes";
import { usePullStatus } from "./ContainersPage/hooks/usePullStatus";
import { useContainersSearch } from "./ContainersPage/hooks/useContainersSearch";

/**
 * ContainersPage Component
 * Main page component for the Sources section with tab navigation
 */
function ContainersPage({
  sourceInstances = [],
  containers = [],
  unusedImages = [],
  unusedImagesCount = 0,
  unusedImagesError = "",
  containersBySource = {},
  loadingInstances = new Set(),
  dockerHubDataPulled = false,
  lastPullTime = null,
  successfullyUpdatedContainersRef,
  onContainersUpdate,
  onUnusedImagesUpdate,
  onUnusedImagesCountUpdate,
  fetchContainers,
  fetchUnusedImages,
  onPullDockerHub,
  pullingDockerHub = false,
  pullError = null,
  pullSuccess = null,
  activeTab: controlledActiveTab,
  onTabChange: onControlledTabChange,
  selectedSourceInstances: controlledSelectedSourceInstances,
  onSetSelectedSourceInstances,
  contentTab: controlledContentTab,
  onSetContentTab,
  containerUpgradeFromProps = null,
  onNavigateToLogs = null,
  onManageSources = null,
  onManageIntents = null,
}) {
  // A container has its own address; the list and its upgrades stay behind it.
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const showDetails = /^\/containers\/./.test(pathname);
  const detailsContainer = showDetails
    ? containers.find((container) => containerPath(container) === pathname)
    : null;
  const openDetails = useCallback((container) => navigate(containerPath(container)), [navigate]);

  // Use extracted hooks
  const { enabled: developerMode } = useDeveloperMode();
  const developerModeEnabled = Boolean(developerMode);

  const { localPullError, showCheckmark, pullingSourcesOnly, handleDismissError } = usePullStatus({
    pullingDockerHub,
    pullSuccess,
    pullError,
    fetchContainers,
  });

  const { errorModal, closeErrorModal, ...containersPage } = useContainersPage({
    sourceInstances,
    containers,
    unusedImages,
    unusedImagesCount,
    containersBySource,
    loadingInstances,
    dockerHubDataPulled,
    lastPullTime,
    successfullyUpdatedContainersRef,
    onContainersUpdate,
    onUnusedImagesUpdate,
    onUnusedImagesCountUpdate,
    fetchContainers,
    fetchUnusedImages,
    selectedSourceInstances: controlledSelectedSourceInstances,
    onSetSelectedSourceInstances,
    contentTab: controlledContentTab,
    onSetContentTab,
    containerUpgradeFromProps,
  });

  const { isStarred, toggleStar } = useContainerStars();
  const starredOnly = containersPage.contentTab === CONTAINERS_CONTENT_TABS.STARRED;

  // Image source filter state
  const [selectedImageSourceFilters, setSelectedImageSourceFilters] = useState(new Set());

  // Mobile-only sidebar drawer state (MobileDrawer handles escape, scroll lock, focus trap)
  const [mobileSidebarOpen, setMobileSidebarOpen] = useState(false);
  const isMobile = useIsMobile();

  const closeMobileSidebar = useCallback(() => {
    setMobileSidebarOpen(false);
  }, []);

  const openMobileSidebar = useCallback(() => {
    setMobileSidebarOpen(true);
  }, []);

  // Use extracted search hook
  const { searchQuery, setSearchQuery, filteredGroupedStacks } = useContainersSearch(
    containersPage.groupedStacks,
    selectedImageSourceFilters,
    starredOnly ? isStarred : null
  );

  const handleToggleCollapsed = useCallback(() => {
    containersPage.setCollapsedUnusedImages(!containersPage.collapsedUnusedImages);
  }, [containersPage]);

  // Check if we have any data at all
  const hasData =
    containersPage.aggregatedContainers.all.length > 0 ||
    containersPage.sourceUnusedImages.length > 0;

  // Calculate containers with updates for toolbar buttons.
  // Must follow the same filtering the list renders: selecting "All" while a
  // search or source filter is active would silently select (and let the user
  // upgrade) containers that are not on screen.
  const containersWithUpdates = useMemo(() => {
    if (containersPage.contentTab !== CONTAINERS_CONTENT_TABS.UPDATES) {
      return [];
    }
    return filteredGroupedStacks.flatMap((stack) =>
      stack.containers.filter((c) => computeHasUpdate(c) && !containersPage.isPortainerContainer(c))
    );
  }, [containersPage, filteredGroupedStacks]);

  // How many of the visible containers are actually selected. The selection
  // Set persists across search and source-filter changes, so its raw size
  // counts containers that are not on screen; the button has to report what
  // the batch will really act on.
  const selectedVisibleCount = useMemo(
    () =>
      containersWithUpdates.filter((c) => containersPage.selectedContainers.has(getContainerKey(c)))
        .length,
    [containersWithUpdates, containersPage.selectedContainers]
  );

  // Handle batch upgrade click - now opens modal directly
  const handleBatchUpgradeClick = useCallback(() => {
    containersPage.handleBatchUpgrade(containersWithUpdates);
  }, [containersPage, containersWithUpdates]);

  // Handle batch delete for unused images
  const [batchDeleteConfirm, setBatchDeleteConfirm] = useState(false);

  const { handleDeleteImages, executeDeleteImages } = containersPage;

  const handleBatchDeleteClick = useCallback(() => {
    const deleteData = handleDeleteImages();
    if (deleteData) {
      setBatchDeleteConfirm(true);
    }
  }, [handleDeleteImages, setBatchDeleteConfirm]);

  const handleBatchDeleteConfirm = useCallback(async () => {
    const deleteData = handleDeleteImages();
    if (deleteData?.images) {
      await executeDeleteImages(deleteData.images);
      setBatchDeleteConfirm(false);
    }
  }, [handleDeleteImages, executeDeleteImages, setBatchDeleteConfirm]);

  const toolbarActions = (
    <ContainersToolbarActions
      contentTab={containersPage.contentTab}
      containersWithUpdates={containersWithUpdates}
      selectedContainers={containersPage.selectedContainers}
      selectedCount={selectedVisibleCount}
      selectedImages={containersPage.selectedImages}
      sourceUnusedImages={containersPage.sourceUnusedImages}
      deletingImages={containersPage.deletingImages}
      onToggleSelect={containersPage.handleToggleSelect}
      onToggleImageSelect={containersPage.handleToggleImageSelect}
      onBatchUpgrade={handleBatchUpgradeClick}
      onBatchDelete={handleBatchDeleteClick}
      compactLabels={isMobile}
    />
  );

  let details = null;
  if (detailsContainer) {
    const key = getContainerKey(detailsContainer);
    details = (
      <ContainerDetails
        key={pathname}
        container={detailsContainer}
        view={containersPage.contentTab}
        busy={!!containersPage.upgrading[key]}
        blockedMessage={
          containersPage.isPortainerContainer(detailsContainer)
            ? containersPage.getBlockedMessage(detailsContainer)
            : null
        }
        onRepull={() => containersPage.handleUpgrade({ ...detailsContainer, repull: true })}
        upgrades={containersPage.activeUpgrades.filter(
          ({ container }) =>
            container.name === detailsContainer.name &&
            container.runnerId === detailsContainer.runnerId
        )}
        onDismissUpgrade={containersPage.dismissActiveUpgrade}
        onNavigateToLogs={onNavigateToLogs}
        onStarted={fetchContainers}
        developerModeEnabled={developerModeEnabled}
      />
    );
  } else if (showDetails) {
    details = containersPage.aggregatedContainers.isLoading ? (
      <LoadingSpinner size="md" message="Loading the container…" />
    ) : (
      <EmptyState message="This container is not here any more. It may have been removed or renamed." />
    );
  }

  return (
    <div className={styles.containersPage}>
      {details}
      <div hidden={showDetails}>
        <ContainersHeader
          searchQuery={searchQuery}
          onSearchChange={(e) => setSearchQuery(e.target.value)}
          onPullDockerHub={onPullDockerHub}
          pullingDockerHub={pullingDockerHub}
          showCheckmark={showCheckmark}
          sourceInstancesCount={sourceInstances.length}
          toolbarActions={toolbarActions}
          mobileSidebarOpen={mobileSidebarOpen}
          onMobileSidebarOpen={openMobileSidebar}
        />

        <ContainersStatusAlerts
          pullingDockerHub={pullingDockerHub}
          pullingSourcesOnly={pullingSourcesOnly}
          localPullError={localPullError}
          onDismissError={handleDismissError}
          blocklistError={containersPage.blocklistError}
          onRetryBlocklist={containersPage.retryBlocklist}
        />

        <div className={styles.sourcesSidebarLayout}>
          {/* Desktop: render sidebar inline */}
          {!isMobile && (
            <ErrorBoundary>
              <div
                className={styles.sourcesSidebar}
                role="complementary"
                aria-label="Container filters"
              >
                <SourcesSidebar
                  sourceInstances={containersPage.sortedSourceInstances}
                  contentTab={containersPage.contentTab}
                  onContentTabChange={(tab) => {
                    containersPage.setContentTab(tab);
                  }}
                  selectedSourceInstances={containersPage.selectedSourceInstances}
                  onSelectedSourceInstancesChange={(next) => {
                    containersPage.setSelectedSourceInstances(next);
                  }}
                  selectedImageSourceFilters={selectedImageSourceFilters}
                  onSelectedImageSourceFiltersChange={(next) => {
                    setSelectedImageSourceFilters(next);
                  }}
                  onManageSources={onManageSources}
                  onManageIntents={onManageIntents}
                />
              </div>
            </ErrorBoundary>
          )}

          {/* Mobile: render sidebar in shared MobileDrawer */}
          <MobileDrawer
            isOpen={mobileSidebarOpen}
            onClose={closeMobileSidebar}
            title="Filters"
            ariaLabel="Container filters"
          >
            <ErrorBoundary>
              <SourcesSidebar
                sourceInstances={containersPage.sortedSourceInstances}
                contentTab={containersPage.contentTab}
                onContentTabChange={(tab) => {
                  containersPage.setContentTab(tab);
                  closeMobileSidebar();
                }}
                selectedSourceInstances={containersPage.selectedSourceInstances}
                onSelectedSourceInstancesChange={(next) => {
                  containersPage.setSelectedSourceInstances(next);
                }}
                selectedImageSourceFilters={selectedImageSourceFilters}
                onSelectedImageSourceFiltersChange={(next) => {
                  setSelectedImageSourceFilters(next);
                }}
                onManageSources={
                  onManageSources
                    ? () => {
                        closeMobileSidebar();
                        onManageSources();
                      }
                    : null
                }
                onManageIntents={
                  onManageIntents
                    ? () => {
                        closeMobileSidebar();
                        onManageIntents();
                      }
                    : null
                }
              />
            </ErrorBoundary>
          </MobileDrawer>

          <div className={styles.containersContentArea}>
            {sourceInstances.length === 0 ? (
              <EmptyState
                message="No sources yet. Add one in Settings, Sources."
                className={styles.emptyState}
              />
            ) : (
              <>
                {containersPage.aggregatedContainers.isLoading && (
                  <LoadingSpinner
                    size="sm"
                    message="Loading data…"
                    className={styles.loadingIndicator}
                  />
                )}

                {/* Tab Content */}
                <div
                  className={styles.contentTabPanel}
                  role="tabpanel"
                  id={`${containersPage.contentTab}-panel`}
                  aria-labelledby={`${containersPage.contentTab}-tab`}
                >
                  <ErrorBoundary>
                    {(containersPage.contentTab === CONTAINERS_CONTENT_TABS.UPDATES ||
                      containersPage.contentTab === CONTAINERS_CONTENT_TABS.CURRENT) && (
                      <ContainersTab
                        groupedStacks={filteredGroupedStacks}
                        isLoading={containersPage.aggregatedContainers.isLoading}
                        hasData={hasData}
                        showUpdates={containersPage.contentTab === CONTAINERS_CONTENT_TABS.UPDATES}
                        dockerHubDataPulled={containersPage.dockerHubDataPulled}
                        lastPullTime={containersPage.lastPullTime}
                        collapsedStacks={containersPage.collapsedStacks}
                        selectedContainers={containersPage.selectedContainers}
                        upgrading={containersPage.upgrading}
                        isPortainerContainer={containersPage.isPortainerContainer}
                        getBlockedMessage={containersPage.getBlockedMessage}
                        onToggleStack={containersPage.toggleStack}
                        onToggleSelect={containersPage.handleToggleSelect}
                        onUpgrade={containersPage.handleUpgrade}
                        onOpenDetails={openDetails}
                        developerModeEnabled={developerModeEnabled}
                        activeUpgrades={containersPage.activeUpgrades}
                        dismissActiveUpgrade={containersPage.dismissActiveUpgrade}
                        onNavigateToLogs={onNavigateToLogs}
                      />
                    )}

                    {(containersPage.contentTab === CONTAINERS_CONTENT_TABS.ALL || starredOnly) && (
                      <ContainersTab
                        isStarred={isStarred}
                        onToggleStar={toggleStar}
                        starredOnly={starredOnly}
                        groupedStacks={filteredGroupedStacks}
                        isLoading={containersPage.aggregatedContainers.isLoading}
                        hasData={hasData}
                        showUpdates={null}
                        showAll={true}
                        dockerHubDataPulled={containersPage.dockerHubDataPulled}
                        lastPullTime={containersPage.lastPullTime}
                        collapsedStacks={containersPage.collapsedStacks}
                        selectedContainers={containersPage.selectedContainers}
                        upgrading={containersPage.upgrading}
                        isPortainerContainer={containersPage.isPortainerContainer}
                        getBlockedMessage={containersPage.getBlockedMessage}
                        onToggleStack={containersPage.toggleStack}
                        onToggleSelect={containersPage.handleToggleSelect}
                        onUpgrade={containersPage.handleUpgrade}
                        onOpenDetails={openDetails}
                        developerModeEnabled={developerModeEnabled}
                        activeUpgrades={containersPage.activeUpgrades}
                        dismissActiveUpgrade={containersPage.dismissActiveUpgrade}
                        onNavigateToLogs={onNavigateToLogs}
                      />
                    )}

                    {containersPage.contentTab === CONTAINERS_CONTENT_TABS.UNUSED && (
                      <UnusedTab
                        unusedImages={containersPage.sourceUnusedImages}
                        loadError={unusedImagesError}
                        onRetryLoad={() => fetchUnusedImages()}
                        isLoading={containersPage.aggregatedContainers.isLoading}
                        hasData={hasData}
                        selectedImages={containersPage.selectedImages}
                        deletingImages={containersPage.deletingImages}
                        formatBytes={containersPage.formatBytes}
                        onToggleImageSelect={containersPage.handleToggleImageSelect}
                        onDeleteImage={containersPage.handleDeleteImage}
                        executeDeleteImage={containersPage.executeDeleteImage}
                        onDeleteImages={containersPage.handleDeleteImages}
                        executeDeleteImages={containersPage.executeDeleteImages}
                        collapsedUnusedImages={containersPage.collapsedUnusedImages}
                        onToggleCollapsed={handleToggleCollapsed}
                      />
                    )}

                    {containersPage.contentTab === CONTAINERS_CONTENT_TABS.HISTORY && (
                      <UpgradeHistoryTab />
                    )}
                  </ErrorBoundary>
                </div>
              </>
            )}
          </div>
        </div>
      </div>

      {/* Batch Delete Confirm Dialog */}
      <ConfirmDialog
        isOpen={batchDeleteConfirm}
        onClose={() => setBatchDeleteConfirm(false)}
        onConfirm={handleBatchDeleteConfirm}
        title={`Delete ${containersPage.selectedImages.size} image${containersPage.selectedImages.size === 1 ? "" : "s"}?`}
        message="They are removed from the source. A container that needs one later has to download it again."
        confirmText="Delete images"
        busyText="Deleting…"
        variant="danger"
      />

      {/* Batch upgrade confirm – same look as before; on Upgrade, close and queue in Updating section (no second page) */}
      <BatchUpgradeProgressModal
        isOpen={(containersPage.batchUpgradeConfirmContainers?.length ?? 0) > 0}
        onClose={containersPage.closeBatchUpgradeConfirm}
        containers={containersPage.batchUpgradeConfirmContainers ?? []}
        allContainers={containers}
        onConfirm={() => {}}
        showProgressInPage={true}
        onConfirmForBanner={(containers) =>
          containersPage.confirmAndStartBatchUpgrade(
            containers,
            containersPage.setSelectedContainers
          )
        }
        onNavigateToLogs={onNavigateToLogs}
      />

      {/* Single-container upgrade confirm – same text/details as old popup; on Upgrade, close and show progress in Updating section */}
      <UpgradeProgressModal
        isOpen={!!containersPage.upgradeConfirmContainer}
        onClose={containersPage.closeUpgradeConfirm}
        containerName={containersPage.upgradeConfirmContainer?.name ?? ""}
        container={containersPage.upgradeConfirmContainer}
        allContainers={containers}
        onConfirm={() => {}}
        showProgressInPage={true}
        onConfirmForBanner={(container) => containersPage.confirmAndStartUpgrade(container)}
        onNavigateToLogs={onNavigateToLogs}
      />

      {/* Error Modal for Container Upgrade Failures */}
      <ErrorModal
        isOpen={errorModal.isOpen}
        onClose={closeErrorModal}
        title={errorModal.title}
        message={errorModal.message}
        containerName={errorModal.containerName}
        details={errorModal.details}
      />
    </div>
  );
}

ContainersPage.propTypes = {
  sourceInstances: PropTypes.arrayOf(PropTypes.object).isRequired,
  containers: PropTypes.arrayOf(PropTypes.object).isRequired,
  unusedImages: PropTypes.arrayOf(PropTypes.object).isRequired,
  unusedImagesCount: PropTypes.number.isRequired,
  unusedImagesError: PropTypes.string,
  containersBySource: PropTypes.object.isRequired,
  loadingInstances: PropTypes.instanceOf(Set).isRequired,
  dockerHubDataPulled: PropTypes.bool.isRequired,
  lastPullTime: PropTypes.instanceOf(Date),
  successfullyUpdatedContainersRef: PropTypes.object.isRequired,
  onContainersUpdate: PropTypes.func.isRequired,
  onUnusedImagesUpdate: PropTypes.func.isRequired,
  onUnusedImagesCountUpdate: PropTypes.func.isRequired,
  fetchContainers: PropTypes.func.isRequired,
  fetchUnusedImages: PropTypes.func.isRequired,
  onPullDockerHub: PropTypes.func.isRequired,
  pullingDockerHub: PropTypes.bool,
  pullError: PropTypes.string,
  pullSuccess: PropTypes.string,
  activeTab: PropTypes.string,
  onTabChange: PropTypes.func,
  selectedSourceInstances: PropTypes.instanceOf(Set),
  onSetSelectedSourceInstances: PropTypes.func,
  contentTab: PropTypes.string,
  onSetContentTab: PropTypes.func,
  containerUpgradeFromProps: PropTypes.object,
  onNavigateToLogs: PropTypes.func,
  onManageSources: PropTypes.func,
  onManageIntents: PropTypes.func,
};

ContainersPage.displayName = "ContainersPage";

export default ContainersPage;
