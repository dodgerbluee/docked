import React from "react";
import PropTypes from "prop-types";
import { CheckCircle2, RefreshCw, Package } from "lucide-react";
import StackGroup from "./StackGroup";
import SourceContainerCard from "./SourceContainerCard";
import UpdatingCard from "./UpdatingCard";
import LoadingSpinner from "../ui/LoadingSpinner";
import EmptyState from "../ui/EmptyState";
import { DATE_FORMAT_OPTIONS, STACK_NAMES } from "../../constants/containersPage";
import { getContainerKey } from "../../utils/containerHelpers";
import styles from "./ContainersTab.module.css";

/**
 * ContainersTab Component
 * Unified component for displaying containers (updates or current)
 */
const ContainersTab = React.memo(function ContainersTab({
  groupedStacks,
  isLoading,
  hasData,
  showUpdates,
  showAll = false,
  dockerHubDataPulled,
  lastPullTime,
  collapsedStacks,
  selectedContainers,
  upgrading,
  isPortainerContainer,
  getBlockedMessage,
  onToggleStack,
  onToggleSelect,
  onUpgrade,
  onOpenDetails,
  isStarred,
  onToggleStar,
  starredOnly,
  developerModeEnabled = false,
  activeUpgrades = [],
  dismissActiveUpgrade,
  onNavigateToLogs,
}) {
  if (isLoading && !hasData) {
    return (
      <LoadingSpinner
        size="md"
        message="Loading container data..."
        className={styles.loadingState}
      />
    );
  }

  // For All tab: show all containers grouped by stack, with showUpdates per container
  if (showAll) {
    if (groupedStacks.length === 0) {
      const emptyMessage = starredOnly
        ? "No starred containers match. Use the star beside a container name in All to add it."
        : hasData
          ? "No containers found."
          : "No containers found. Data will appear once fetched.";

      return <EmptyState message={emptyMessage} className={styles.emptyState} />;
    }

    return (
      <div className={styles.contentTabPanel}>
        <div className={styles.stacksContainer}>
          {[...groupedStacks]
            .filter((stack) => stack.containers.length > 0)
            .sort((a, b) => {
              // Always put Standalone at the bottom
              const aIsStandalone = a.stackName === STACK_NAMES.STANDALONE;
              const bIsStandalone = b.stackName === STACK_NAMES.STANDALONE;

              if (aIsStandalone && !bIsStandalone) return 1;
              if (!aIsStandalone && bIsStandalone) return -1;

              // Check if stack has any containers with updates
              const aHasUpdates = a.containers.some((c) => c.hasUpdate);
              const bHasUpdates = b.containers.some((c) => c.hasUpdate);

              // First sort by hasUpdates (stacks with updates first)
              if (aHasUpdates && !bHasUpdates) return -1;
              if (!aHasUpdates && bHasUpdates) return 1;

              // Then sort alphabetically by stack name
              const nameA = (a.stackName || "").toLowerCase();
              const nameB = (b.stackName || "").toLowerCase();
              return nameA.localeCompare(nameB);
            })
            .map((stack) => {
              // Collapse state is keyed by source+stack so identically named
              // stacks on different runners collapse independently.
              const stackKey = `${stack.groupKey ?? stack.stackName}-all`;
              const isCollapsed = collapsedStacks.has(stackKey);
              const displayName =
                stack.stackName === STACK_NAMES.STANDALONE
                  ? "Standalone Containers"
                  : `Stack: ${stack.stackName}`;

              return (
                <div key={stackKey} className={styles.stackGroup}>
                  <div
                    className={styles.stackHeader}
                    onClick={() => onToggleStack(stackKey)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" || e.key === " ") {
                        e.preventDefault();
                        onToggleStack(stackKey);
                      }
                    }}
                    role="button"
                    tabIndex={0}
                    aria-expanded={!isCollapsed}
                    aria-label={`${displayName} - ${isCollapsed ? "Expand" : "Collapse"}`}
                  >
                    <div className={styles.stackHeaderLeft}>
                      <button
                        className={styles.stackToggle}
                        aria-label={isCollapsed ? "Expand stack" : "Collapse stack"}
                        aria-hidden="true"
                        tabIndex={-1}
                      >
                        {isCollapsed ? "▶" : "▼"}
                      </button>
                      <h3 className={styles.stackName}>{displayName}</h3>
                    </div>
                    <span className={styles.stackCount}>
                      {stack.containers.length} container
                      {stack.containers.length !== 1 ? "s" : ""}
                    </span>
                  </div>
                  {!isCollapsed && stack.containers.length > 0 && (
                    <div className={styles.portainerGrid}>
                      {[...stack.containers]
                        .sort((a, b) => {
                          // First sort by hasUpdate (updates first)
                          if (a.hasUpdate && !b.hasUpdate) return -1;
                          if (!a.hasUpdate && b.hasUpdate) return 1;
                          // Then sort alphabetically by container name
                          const nameA = (a.name || "").toLowerCase();
                          const nameB = (b.name || "").toLowerCase();
                          return nameA.localeCompare(nameB);
                        })
                        .map((container) => {
                          const isPortainer = isPortainerContainer(container);
                          return (
                            <SourceContainerCard
                              key={getContainerKey(container)}
                              starred={isStarred?.(container)}
                              onToggleStar={onToggleStar}
                              container={container}
                              isPortainer={isPortainer}
                              selected={selectedContainers.has(getContainerKey(container))}
                              upgrading={upgrading[getContainerKey(container)] || false}
                              showUpdates={container.hasUpdate}
                              onToggleSelect={onToggleSelect}
                              onUpgrade={onUpgrade}
                              onOpenDetails={onOpenDetails}
                              developerModeEnabled={developerModeEnabled}
                              disabledMessage={getBlockedMessage?.(container)}
                            />
                          );
                        })}
                    </div>
                  )}
                </div>
              );
            })}
        </div>
        {lastPullTime && (
          <div className={styles.lastPullTime} aria-live="polite">
            Last scanned: {lastPullTime.toLocaleString("en-US", DATE_FORMAT_OPTIONS)}
          </div>
        )}
      </div>
    );
  }

  // For Updates tab: "Updating" section (if any) then "Updates" section
  if (showUpdates) {
    // Collect all containers with updates, grouped by source
    const allContainersWithUpdates = groupedStacks.flatMap((stack) =>
      stack.containers.filter((c) => c.hasUpdate)
    );

    const hasUpdating = activeUpgrades?.length > 0;
    const updatesKey = "updates-all";
    const isUpdatesCollapsed = collapsedStacks.has(updatesKey);

    if (allContainersWithUpdates.length === 0 && !hasUpdating) {
      const emptyMessage = dockerHubDataPulled
        ? "All up to date! No containers with updates available!"
        : hasData
          ? "No containers with updates available! Pull from Docker Hub to check for available upgrades."
          : "Pull from Docker Hub to check for available upgrades!";

      const icon = dockerHubDataPulled ? CheckCircle2 : RefreshCw;

      return <EmptyState message={emptyMessage} icon={icon} className={styles.emptyState} />;
    }

    const hasUpdates = allContainersWithUpdates.length > 0;

    // Group containers by source and sort
    const containersBySource = allContainersWithUpdates.reduce((acc, container) => {
      const sourceName = container.sourceName || container.runnerName || "Unknown";
      if (!acc[sourceName]) {
        acc[sourceName] = [];
      }
      acc[sourceName].push(container);
      return acc;
    }, {});

    const sortedSourceNames = Object.keys(containersBySource).sort((a, b) => {
      if (a === "Unknown") return 1;
      if (b === "Unknown") return -1;
      return a.localeCompare(b);
    });

    return (
      <div className={styles.contentTabPanel}>
        <div className={styles.stacksContainer}>
          {/* Updating cards float above Updates (no header) */}
          {hasUpdating && (
            <div className={`${styles.portainerGrid} ${styles.updatingSection}`}>
              {activeUpgrades.map((item) => (
                <UpdatingCard
                  key={item.key}
                  item={item}
                  onDismiss={dismissActiveUpgrade}
                  onNavigateToLogs={onNavigateToLogs}
                />
              ))}
            </div>
          )}

          {/* Updates section */}
          <div className={styles.stackGroup}>
            <div
              className={styles.stackHeader}
              onClick={() => onToggleStack(updatesKey)}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === " ") {
                  e.preventDefault();
                  onToggleStack(updatesKey);
                }
              }}
              role="button"
              tabIndex={0}
              aria-expanded={!isUpdatesCollapsed}
              aria-label={`Updates - ${isUpdatesCollapsed ? "Expand" : "Collapse"}`}
            >
              <div className={styles.stackHeaderLeft}>
                <button
                  className={styles.stackToggle}
                  aria-label={isUpdatesCollapsed ? "Expand updates" : "Collapse updates"}
                  aria-hidden="true"
                  tabIndex={-1}
                >
                  {isUpdatesCollapsed ? "▶" : "▼"}
                </button>
                <h3 className={styles.stackName}>Updates</h3>
              </div>
            </div>
            {!isUpdatesCollapsed && (
              <div className={styles.portainerGrid}>
                {hasUpdates ? (
                  sortedSourceNames.map((sourceName) =>
                    containersBySource[sourceName].map((container) => {
                      const isPortainer = isPortainerContainer(container);
                      return (
                        <SourceContainerCard
                          key={container.id}
                          container={container}
                          isPortainer={isPortainer}
                          selected={selectedContainers.has(getContainerKey(container))}
                          upgrading={upgrading[getContainerKey(container)] || false}
                          showUpdates={showUpdates}
                          onToggleSelect={onToggleSelect}
                          onUpgrade={onUpgrade}
                          onOpenDetails={onOpenDetails}
                          developerModeEnabled={developerModeEnabled}
                          disabledMessage={getBlockedMessage?.(container)}
                        />
                      );
                    })
                  )
                ) : (
                  <div className={styles.updatesEmpty}>
                    {dockerHubDataPulled
                      ? "All up to date! No containers with updates available."
                      : "Pull from Docker Hub to check for available upgrades."}
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
        {lastPullTime && (
          <div className={styles.lastPullTime} aria-live="polite">
            Last scanned: {lastPullTime.toLocaleString("en-US", DATE_FORMAT_OPTIONS)}
          </div>
        )}
      </div>
    );
  }

  // For Current tab: keep stack grouping
  const filteredStacks = groupedStacks.filter((stack) =>
    stack.containers.some((c) => !c.hasUpdate && !c.registryPending)
  );

  if (filteredStacks.length === 0) {
    const emptyMessage = hasData
      ? "No up-to-date containers found."
      : "No containers found. Data will appear once fetched.";

    const icon = hasData ? CheckCircle2 : Package;

    return <EmptyState message={emptyMessage} icon={icon} className={styles.emptyState} />;
  }

  return (
    <div className={styles.contentTabPanel}>
      <div className={styles.stacksContainer}>
        {filteredStacks.map((stack) => (
          <StackGroup
            key={`${stack.stackName}-current`}
            stack={stack}
            containers={stack.containers}
            showUpdates={showUpdates}
            collapsed={collapsedStacks}
            selectedContainers={selectedContainers}
            upgrading={upgrading}
            isPortainerContainer={isPortainerContainer}
            getBlockedMessage={getBlockedMessage}
            onToggleStack={onToggleStack}
            onToggleSelect={onToggleSelect}
            onUpgrade={onUpgrade}
            onOpenDetails={onOpenDetails}
            developerModeEnabled={developerModeEnabled}
          />
        ))}
      </div>
      {lastPullTime && (
        <div className={styles.lastPullTime} aria-live="polite">
          Last scanned: {lastPullTime.toLocaleString("en-US", DATE_FORMAT_OPTIONS)}
        </div>
      )}
    </div>
  );
});

ContainersTab.propTypes = {
  groupedStacks: PropTypes.arrayOf(PropTypes.object).isRequired,
  isLoading: PropTypes.bool.isRequired,
  hasData: PropTypes.bool.isRequired,
  showUpdates: PropTypes.bool,
  showAll: PropTypes.bool,
  dockerHubDataPulled: PropTypes.bool,
  lastPullTime: PropTypes.instanceOf(Date),
  collapsedStacks: PropTypes.instanceOf(Set).isRequired,
  selectedContainers: PropTypes.instanceOf(Set).isRequired,
  upgrading: PropTypes.object.isRequired,
  isPortainerContainer: PropTypes.func.isRequired,
  getBlockedMessage: PropTypes.func,
  onToggleStack: PropTypes.func.isRequired,
  onToggleSelect: PropTypes.func.isRequired,
  onUpgrade: PropTypes.func.isRequired,
  isStarred: PropTypes.func,
  onToggleStar: PropTypes.func,
  starredOnly: PropTypes.bool,
  onOpenDetails: PropTypes.func.isRequired,
  developerModeEnabled: PropTypes.bool,
  activeUpgrades: PropTypes.arrayOf(PropTypes.object),
  dismissActiveUpgrade: PropTypes.func,
  onNavigateToLogs: PropTypes.func,
};

ContainersTab.displayName = "ContainersTab";

export default ContainersTab;
