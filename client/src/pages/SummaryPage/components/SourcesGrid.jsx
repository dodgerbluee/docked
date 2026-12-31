import React from "react";
import PropTypes from "prop-types";
import { Server } from "lucide-react";
import styles from "./SourcesGrid.module.css";

/**
 * Modern Sources component with integrated dashboard design
 */
const SourcesGrid = ({ sourceStats, shouldShowEmptyState, onInstanceClick, onStatClick }) => {
  // Every tile in here is a navigation control, so each one has to respond to
  // Enter/Space as well as to a pointer. Guarding on currentTarget keeps a key
  // pressed on the inner stat tile from also firing the outer card.
  const onActivate = (fn) => (e) => {
    if (e.target !== e.currentTarget) return;
    if (e.key === "Enter" || e.key === " " || e.key === "Spacebar") {
      e.preventDefault();
      fn();
    }
  };

  return (
    <div className={styles.instancesContainer}>
      <div className={styles.header}>
        <div className={styles.headerContent}>
          <Server size={20} className={styles.headerIcon} />
          <h2 className={styles.title}>Sources</h2>
        </div>
      </div>

      <div className={styles.content}>
        {shouldShowEmptyState || sourceStats.length === 0 ? (
          <div className={styles.emptyState}>
            <Server size={32} className={styles.emptyIcon} />
            <p className={styles.emptyText}>No sources configured</p>
          </div>
        ) : (
          <div className={styles.instancesGrid}>
            {sourceStats.map((instance) => (
              <div
                key={instance.name}
                className={styles.instanceCard}
                onClick={() => onInstanceClick && onInstanceClick(instance.name)}
              >
                <div className={styles.cardHeader}>
                  <h3 className={styles.instanceName}>
                    <button
                      type="button"
                      className="card-name"
                      aria-label={`Open containers for ${instance.name}`}
                      onClick={(e) => {
                        e.stopPropagation();
                        onInstanceClick?.(instance.name);
                      }}
                    >
                      {instance.name}
                    </button>
                  </h3>
                </div>

                <div className={styles.instanceStats}>
                  <div
                    className={`${styles.statItem} ${styles.updates}`}
                    onClick={(e) => {
                      e.stopPropagation();
                      onStatClick && onStatClick(instance.name, "updates");
                    }}
                    role="button"
                    tabIndex={0}
                    onKeyDown={onActivate(
                      () => onStatClick && onStatClick(instance.name, "updates")
                    )}
                  >
                    <div className={styles.statContent}>
                      <div
                        className={`${styles.statValue} ${instance.withUpdates > 0 ? styles.hasUpdates : ""}`}
                      >
                        {instance.withUpdates}
                      </div>
                      <div className={styles.statLabel}>
                        Updates<span className="sr-only"> on {instance.name}</span>
                      </div>
                    </div>
                  </div>

                  <div
                    className={`${styles.statItem} ${styles.current}`}
                    onClick={(e) => {
                      e.stopPropagation();
                      onStatClick && onStatClick(instance.name, "current");
                    }}
                    role="button"
                    tabIndex={0}
                    onKeyDown={onActivate(
                      () => onStatClick && onStatClick(instance.name, "current")
                    )}
                  >
                    <div className={styles.statContent}>
                      <div className={styles.statValue}>{instance.upToDate}</div>
                      <div className={styles.statLabel}>
                        Current<span className="sr-only"> on {instance.name}</span>
                      </div>
                    </div>
                  </div>

                  <div
                    className={`${styles.statItem} ${styles.unused}`}
                    onClick={(e) => {
                      e.stopPropagation();
                      onStatClick && onStatClick(instance.name, "unused");
                    }}
                    role="button"
                    tabIndex={0}
                    onKeyDown={onActivate(
                      () => onStatClick && onStatClick(instance.name, "unused")
                    )}
                  >
                    <div className={styles.statContent}>
                      <div className={styles.statValue}>{instance.unusedImages}</div>
                      <div className={styles.statLabel}>
                        Unused<span className="sr-only"> on {instance.name}</span>
                      </div>
                    </div>
                  </div>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
};

SourcesGrid.propTypes = {
  sourceStats: PropTypes.array,
  shouldShowEmptyState: PropTypes.bool,
  onInstanceClick: PropTypes.func,
  onStatClick: PropTypes.func,
};

SourcesGrid.defaultProps = {
  sourceStats: [],
  shouldShowEmptyState: false,
};

export default SourcesGrid;
