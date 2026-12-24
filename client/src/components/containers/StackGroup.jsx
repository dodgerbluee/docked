import React from "react";
import PropTypes from "prop-types";
import SourceContainerCard from "./SourceContainerCard";
import { STACK_NAMES } from "../../constants/containersPage";
import { getContainerKey } from "../../utils/containerHelpers";
import styles from "./StackGroup.module.css";

/**
 * StackGroup Component
 * Displays a group of containers organized by stack
 */
const StackGroup = React.memo(function StackGroup({
  stack,
  containers,
  showUpdates,
  collapsed,
  selectedContainers,
  upgrading,
  isPortainerContainer,
  onToggleStack,
  onToggleSelect,
  onUpgrade,
  onOpenDetails,
  developerModeEnabled = false,
  getBlockedMessage,
}) {
  const stackContainersWithUpdates = containers.filter((c) => c.hasUpdate);
  const stackContainersUpToDate = containers.filter((c) => !c.hasUpdate && !c.registryPending);

  // If showing updates section, only show stacks with updates
  if (showUpdates && stackContainersWithUpdates.length === 0) {
    return null;
  }

  // If showing up-to-date section, only show stacks with up-to-date containers
  if (!showUpdates && stackContainersUpToDate.length === 0) {
    return null;
  }

  const stackKey = `${stack.groupKey ?? stack.stackName}-${showUpdates ? "updates" : "current"}`;
  const isCollapsed = collapsed.has(stackKey);
  const displayName =
    stack.stackName === STACK_NAMES.STANDALONE
      ? "Standalone Containers"
      : `Stack: ${stack.stackName}`;

  const containersToShow = showUpdates ? stackContainersWithUpdates : stackContainersUpToDate;

  return (
    <div className={styles.stackGroup}>
      <div
        className={styles.stackHeader}
        onClick={(e) => {
          // Ensure header receives focus before toggling to avoid hiding a focused descendant
          try {
            e.currentTarget?.focus();
          } catch {
            // Ignore focus errors (some environments may throw)
          }
          onToggleStack(stackKey);
        }}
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
            // This toggle icon is purely decorative; using aria-hidden is fine
            aria-hidden="true"
            tabIndex={-1}
          >
            {isCollapsed ? "▶" : "▼"}
          </button>
          <h3 className={styles.stackName}>{displayName}</h3>
        </div>
        {!showUpdates && (
          <span className={styles.stackCount}>
            {stackContainersUpToDate.length} container
            {stackContainersUpToDate.length !== 1 ? "s" : ""}
          </span>
        )}
      </div>
      {!isCollapsed && containersToShow.length > 0 && (
        <div className={styles.containersGrid}>
          {containersToShow.map((container) => {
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
          })}
        </div>
      )}
    </div>
  );
});

StackGroup.propTypes = {
  stack: PropTypes.object.isRequired,
  containers: PropTypes.arrayOf(PropTypes.object).isRequired,
  showUpdates: PropTypes.bool.isRequired,
  collapsed: PropTypes.instanceOf(Set).isRequired,
  selectedContainers: PropTypes.instanceOf(Set).isRequired,
  upgrading: PropTypes.object.isRequired,
  isPortainerContainer: PropTypes.func.isRequired,
  onToggleStack: PropTypes.func.isRequired,
  onToggleSelect: PropTypes.func.isRequired,
  onUpgrade: PropTypes.func.isRequired,
  onOpenDetails: PropTypes.func.isRequired,
  getBlockedMessage: PropTypes.func,
};

StackGroup.displayName = "StackGroup";

export default StackGroup;
