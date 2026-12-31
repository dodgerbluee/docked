/**
 * SourcesTab Component
 * Settings tab listing connected sources (dockhand runners) and providing
 * runner enrollment. Intents and the upgrade blocklist appear below the grid
 * when at least one source exists.
 */

import React, { useState, lazy, Suspense } from "react";
import PropTypes from "prop-types";
import { Server, Wifi, WifiOff, ArrowUpCircle, Loader, Terminal } from "lucide-react";
import Card from "../ui/Card";
import ConfirmDialog from "../ui/ConfirmDialog";
import Button from "../ui/Button";
import LoadingSpinner from "../ui/LoadingSpinner";
import LoadError from "../ui/LoadError";
import { SettingRow, SettingRows, SettingSection } from "../ui/Settings";
import BlocklistModal from "./sources/BlocklistModal";
import EnrollmentModal from "./sources/EnrollmentModal";
import OperationsModal from "./sources/OperationsModal";
import RunnerDeleteDialog from "./sources/RunnerDeleteDialog";
import RunnerEditModal from "./sources/RunnerEditModal";
import RunnerDetailModal from "./RunnerDetailModal";
import RunOperationModal from "../ui/RunOperationModal";
import { hasVersionUpdate } from "../../utils/versionHelpers";
import { useBlocklist } from "../../hooks/useBlocklist";
import { useRunnerState } from "../../hooks/useRunnerState";
import { toast } from "../../utils/toast";
import styles from "./SourcesTab.module.css";

const IntentsPage = lazy(() => import("../../pages/IntentsPage"));

/* ── Main SourcesTab Component ────────────────────────────────────────── */

const SourcesTab = React.memo(function SourcesTab({
  onClearSourceData,
  containers = [],
  sourceInstancesProp = [],
}) {
  // Runner state (self-contained via hook)
  const runner = useRunnerState();

  // Clear-data confirmation
  const [clearDataConfirm, setClearDataConfirm] = useState(false);

  const blocklist = useBlocklist(containers);
  const [editingBlocklist, setEditingBlocklist] = useState(false);

  const hasAnySources = runner.runners.length > 0;

  // Runners that are online and have a pending version update
  const runnersWithUpdates = runner.runners.filter(
    (r) =>
      r.version &&
      r.latest_version &&
      hasVersionUpdate(r.version, r.latest_version) &&
      !runner.updatedRunners.has(r.id) &&
      !runner.updatingRunners.has(r.id) &&
      runner.healthStatus[r.id]?.online
  );
  const isAnyUpdating = runner.updatingRunners.size > 0;

  if (runner.loading) {
    return (
      <div className={styles.wrapper}>
        {/* Skeleton title + description */}
        <div className={`${styles.skeletonShimmer} ${styles.skeletonTitle}`} />
        <div className={`${styles.skeletonShimmer} ${styles.skeletonDesc}`} />

        {/* Skeleton section header */}
        <div className={`${styles.skeletonShimmer} ${styles.skeletonSectionTitle}`} />

        {/* Skeleton cards grid */}
        <div className={styles.skeletonGrid}>
          {[1, 2, 3].map((i) => (
            <div key={i} className={styles.skeletonCard}>
              <div className={styles.skeletonCardHeader}>
                <div className={`${styles.skeletonShimmer} ${styles.skeletonCardLogo}`} />
                <div className={styles.skeletonCardMeta}>
                  <div className={`${styles.skeletonShimmer} ${styles.skeletonCardName}`} />
                  <div className={`${styles.skeletonShimmer} ${styles.skeletonCardUrl}`} />
                </div>
                <div className={`${styles.skeletonShimmer} ${styles.skeletonCardStatus}`} />
              </div>
              <div className={styles.skeletonBadges}>
                <div className={`${styles.skeletonShimmer} ${styles.skeletonBadge}`} />
                <div className={`${styles.skeletonShimmer} ${styles.skeletonBadge}`} />
              </div>
            </div>
          ))}
        </div>
      </div>
    );
  }

  return (
    <div className={styles.wrapper}>
      {/* ── Source card grid ────────────────────────────────────────── */}
      <SettingSection
        title="Sources"
        description="The machines whose containers Docked watches. Each runs dockhand, a small agent."
        action={
          <Button size="sm" onClick={() => runner.setShowEnrollment(true)}>
            Add source
          </Button>
        }
      >
        {runner.runnersError && (
          <LoadError onRetry={runner.fetchRunners}>
            The sources could not be loaded, so some may be missing here: {runner.runnersError}
          </LoadError>
        )}
        {(runnersWithUpdates.length > 0 || isAnyUpdating) && (
          <button
            className={styles.updateAllBtn}
            onClick={runner.handleUpdateAll}
            disabled={isAnyUpdating || runnersWithUpdates.length === 0}
          >
            {isAnyUpdating ? (
              <>
                <Loader size={13} className={styles.spinIcon} />
                Updating {runner.updatingRunners.size} runner
                {runner.updatingRunners.size !== 1 ? "s" : ""}…
              </>
            ) : (
              <>
                <ArrowUpCircle size={13} />
                Update all ({runnersWithUpdates.length})
              </>
            )}
          </button>
        )}
        {!hasAnySources && !runner.runnersError && (
          <SettingRows>
            <SettingRow title="No sources yet" detail="Add one to see its containers." />
          </SettingRows>
        )}
        <div className={styles.sourceGrid}>
          {/* Runner cards, sorted alphabetically */}
          {[...runner.runners]
            .sort((a, b) => (a.name || "").localeCompare(b.name || ""))
            .map((r) => {
              const hs = runner.healthStatus[r.id];
              return (
                <Card
                  key={`runner-${r.id}`}
                  variant="default"
                  padding="sm"
                  className={styles.sourceCard}
                  onClick={() => runner.setDetailRunner(r)}
                  role="button"
                  tabIndex={0}
                  aria-label={`Open ${r.name}`}
                  onKeyDown={(e) => {
                    if (e.target === e.currentTarget && (e.key === "Enter" || e.key === " ")) {
                      e.preventDefault();
                      runner.setDetailRunner(r);
                    }
                  }}
                >
                  <div className={styles.runnerHeader}>
                    <div className={styles.runnerIcon}>
                      <Server size={18} />
                    </div>
                    <div className={styles.runnerMeta}>
                      <strong className={styles.runnerName}>{r.name}</strong>
                      <span className={styles.runnerUrl}>{r.url}</span>
                    </div>
                    <div className={styles.statusColumn}>
                      {hs && !hs.checking && (
                        <span
                          className={hs.online ? styles.statusOnline : styles.statusOffline}
                          title={hs.online ? "Online" : "Offline"}
                        >
                          {hs.online ? <Wifi size={14} /> : <WifiOff size={14} />}
                          {hs.online ? "Online" : "Offline"}
                        </span>
                      )}
                      {hs?.checking && <span className={styles.statusChecking}>Checking…</span>}
                      {(() => {
                        const liveVersion = hs?.health?.version;
                        const dbVersion = r.version;
                        const displayVersion = liveVersion || dbVersion;
                        if (!displayVersion) return null;
                        const cleanVersion = displayVersion.replace(/^v/, "");
                        return (
                          <a
                            href={`https://github.com/dockedapp/dockhand/releases/tag/v${cleanVersion}`}
                            target="_blank"
                            rel="noopener noreferrer"
                            className={styles.versionBadge}
                            title={`View dockhand v${cleanVersion} release`}
                            onClick={(e) => e.stopPropagation()}
                          >
                            v{cleanVersion}
                          </a>
                        );
                      })()}
                    </div>
                  </div>

                  <div className={styles.instanceBadges}>
                    <span className={`${styles.typeBadge} ${styles.typeBadgeRunner}`}>Runner</span>
                  </div>

                  {!!r.docker_enabled && hs && !hs.checking && (
                    <div className={styles.dockerStatus}>
                      <span
                        className={
                          hs.online && hs.health?.dockerOk
                            ? styles.dockerConnected
                            : styles.dockerUnavailable
                        }
                        title={
                          hs.online && hs.health?.dockerOk
                            ? "Container management connected"
                            : "Container management unavailable"
                        }
                      >
                        <Terminal size={12} />
                        {hs.online && hs.health?.dockerOk ? "Docker" : "Docker offline"}
                      </span>
                    </div>
                  )}

                  {r.version &&
                    r.latest_version &&
                    hasVersionUpdate(r.version, r.latest_version) &&
                    !runner.updatedRunners.has(r.id) && (
                      <div className={styles.updateBanner}>
                        <ArrowUpCircle size={13} />
                        Update available: v{r.version.replace(/^v/, "")} → v
                        {r.latest_version.replace(/^v/, "")}
                      </div>
                    )}
                </Card>
              );
            })}
        </div>
      </SettingSection>

      {/* ── Intents & Blocklist (when any sources exist) ── */}
      {hasAnySources && (
        <>
          {/* Intents Section */}
          <div className={styles.intentsSection}>
            <Suspense fallback={<LoadingSpinner size="sm" message="Loading intents…" />}>
              <IntentsPage
                containers={containers}
                sourceInstances={sourceInstancesProp}
                runners={runner.runners || []}
              />
            </Suspense>
          </div>

          <SettingSection title="Upgrades and data">
            {blocklist.error && (
              <LoadError onRetry={blocklist.load}>
                The upgrade blocklist could not be loaded: {blocklist.error}
              </LoadError>
            )}
            <SettingRows>
              <SettingRow
                title="Upgrade blocklist"
                badge={blocklist.blocked ? `${blocklist.blocked.length} blocked` : undefined}
                detail={
                  blocklist.blocked?.join(", ") || "Containers that Docked must never upgrade."
                }
              >
                <Button
                  variant="outline"
                  size="sm"
                  disabled={!blocklist.blocked}
                  onClick={() => setEditingBlocklist(true)}
                >
                  Edit blocklist
                </Button>
              </SettingRow>
              <SettingRow
                title="Stored container data"
                detail="Forget what was read from your sources and read it again. The sources stay."
              >
                <Button variant="danger" size="sm" onClick={() => setClearDataConfirm(true)}>
                  Clear data
                </Button>
              </SettingRow>
            </SettingRows>
          </SettingSection>
        </>
      )}

      {/* ── Modals ──────────────────────────────────────────────────── */}

      {editingBlocklist && (
        <BlocklistModal
          containers={containers}
          blocked={blocklist.blocked}
          onClose={() => setEditingBlocklist(false)}
          onSave={async (names) => {
            await blocklist.save(names);
            toast.success("Blocklist saved.");
          }}
        />
      )}

      <ConfirmDialog
        isOpen={clearDataConfirm}
        onClose={() => setClearDataConfirm(false)}
        onConfirm={onClearSourceData}
        title="Clear the stored container data?"
        message="Containers, stacks and unused images disappear from Docked until they are read again. Nothing changes on your machines."
        confirmText="Clear data"
        busyText="Clearing…"
      />

      {runner.editRunner && (
        <RunnerEditModal
          runner={runner.editRunner}
          onSave={runner.handleEdit}
          onClose={() => runner.setEditRunner(null)}
        />
      )}

      {runner.showEnrollment && (
        <EnrollmentModal
          onClose={() => runner.setShowEnrollment(false)}
          onEnrolled={runner.handleEnrolled}
        />
      )}

      {runner.deleteConfirm && (
        <RunnerDeleteDialog
          runner={runner.deleteConfirm}
          onClose={() => runner.setDeleteConfirm(null)}
          onDeleted={runner.fetchRunners}
        />
      )}

      {runner.showOpsRunner && (
        <OperationsModal
          runner={runner.showOpsRunner}
          onClose={() => runner.setShowOpsRunner(null)}
          onRun={(appName, operationName) => {
            runner.setRunOp({ runner: runner.showOpsRunner, appName, operationName });
            runner.setShowOpsRunner(null);
          }}
        />
      )}

      {/* Runner: Detail modal */}
      <RunnerDetailModal
        runner={runner.detailRunner}
        isOpen={!!runner.detailRunner}
        onClose={() => runner.setDetailRunner(null)}
        onEdit={(r) => {
          runner.setDetailRunner(null);
          runner.setEditRunner(r);
        }}
        onDelete={(r) => {
          runner.setDetailRunner(null);
          runner.setDeleteConfirm(r);
        }}
        onUpdate={runner.handleUpdate}
        onOperations={(r) => {
          runner.setDetailRunner(null);
          runner.setShowOpsRunner(r);
        }}
        healthStatus={runner.healthStatus}
        updatingRunner={runner.updatingRunners}
        updatedRunners={runner.updatedRunners}
        onHealthUpdate={runner.handleHealthUpdate}
        onRefreshRunners={runner.fetchRunners}
      />

      {/* Runner: Run Operation modal */}
      <RunOperationModal
        isOpen={!!runner.runOp}
        runnerId={runner.runOp?.runner?.id}
        appName={runner.runOp?.appName}
        operationName={runner.runOp?.operationName}
        onClose={() => runner.setRunOp(null)}
      />
    </div>
  );
});

SourcesTab.propTypes = {
  onClearSourceData: PropTypes.func,
  containers: PropTypes.array,
  sourceInstancesProp: PropTypes.array,
};

export default SourcesTab;
