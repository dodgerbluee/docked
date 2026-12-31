import React, { useEffect, useState } from "react";
import PropTypes from "prop-types";
import { Link } from "react-router-dom";
import {
  AlertCircle,
  ArrowLeft,
  ChevronRight,
  Database,
  History,
  Package,
  RefreshCw,
} from "lucide-react";
import { graphqlClient } from "../../graphql/client";
import { CONTAINER_DETAILS_QUERY } from "../../graphql/queries";
import { START_CONTAINER_MUTATION } from "../../graphql/containers";
import { getSessionGeneration, isSessionStale } from "../../utils/cacheRegistry";
import { toast } from "../../utils/toast";
import { containersPath } from "../../constants/routes";
import LoadError from "../ui/LoadError";
import UpdatingCard from "./UpdatingCard";
import StatusBadge from "../ui/StatusBadge";
import Button from "../ui/Button";
import LoadingSpinner from "../ui/LoadingSpinner";
import styles from "./ContainerDetails.module.css";

function formatDate(value) {
  if (!value) return "Not available";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

function recordValue(value) {
  if (value == null) return <span className={styles.nullValue}>null</span>;
  return typeof value === "object" ? JSON.stringify(value, null, 2) : String(value);
}

function RecordSection({ title, records, icon: Icon = Database }) {
  if (!records) return null;
  const isList = Array.isArray(records);
  const rows = isList ? records : [records];
  const columns = [...new Set(rows.flatMap((row) => Object.keys(row)))];
  return (
    <details className={styles.section}>
      <summary className={styles.sectionHeader} tabIndex={0}>
        <span className={styles.sectionTitle}>
          <ChevronRight size={20} className={styles.chevron} aria-hidden="true" />
          <Icon size={20} className={styles.sectionIcon} aria-hidden="true" />
          {title}
          {isList && rows.length > 0 && <span>({rows.length})</span>}
        </span>
      </summary>
      <div className={styles.sectionContent}>
        {rows.length === 0 ? (
          <p className={styles.emptyMessage}>No records found</p>
        ) : (
          <div className={styles.tableWrapper}>
            <table className={styles.dataTable} aria-label={title}>
              <thead>
                <tr>
                  {(isList ? columns : ["Field", "Value"]).map((column) => (
                    <th scope="col" key={column}>
                      {column}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {isList
                  ? rows.map((row, i) => (
                      <tr key={row.id ?? i} className={i === 0 ? styles.highlightedRow : undefined}>
                        {columns.map((column) => (
                          <td key={column} className={styles.fieldValue}>
                            {recordValue(row[column])}
                          </td>
                        ))}
                      </tr>
                    ))
                  : Object.entries(records).map(([field, value]) => (
                      <tr key={field}>
                        <th scope="row" className={styles.fieldName}>
                          {field}
                        </th>
                        <td className={styles.fieldValue}>{recordValue(value)}</td>
                      </tr>
                    ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </details>
  );
}

RecordSection.propTypes = {
  title: PropTypes.string.isRequired,
  records: PropTypes.oneOfType([PropTypes.array, PropTypes.object]),
  icon: PropTypes.elementType,
};

/** One container's own page. Every lookup carries the runner's identity. */
export default function ContainerDetails({
  container,
  view,
  developerModeEnabled = false,
  busy,
  blockedMessage,
  onRepull,
  upgrades = [],
  onDismissUpgrade,
  onNavigateToLogs,
  onStarted,
}) {
  const [info, setInfo] = useState(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    let active = true;
    setLoading(true);
    setError("");
    setInfo(null);
    const load = async () => {
      try {
        if (!container.id || !container.runnerId)
          throw new Error("Container runner identity is missing.");
        const result = await graphqlClient
          .query(CONTAINER_DETAILS_QUERY, {
            containerId: String(container.id),
            runnerId: String(container.runnerId),
          })
          .toPromise();
        if (result.error) throw result.error;
        if (!result.data?.containerDetails)
          throw new Error("Container no longer exists or is unavailable.");
        if (active) setInfo(result.data.containerDetails);
      } catch (err) {
        if (active) setError(err.message || "Unable to load container details.");
      } finally {
        if (active) setLoading(false);
      }
    };
    load();
    return () => {
      active = false;
    };
  }, [container.id, container.runnerId, revision]);

  const [starting, setStarting] = useState(false);
  const state = (info?.container?.state || container.state || "").toLowerCase();
  const canStart = ["exited", "stopped", "created"].includes(state);
  const start = async () => {
    const generation = getSessionGeneration();
    setStarting(true);
    try {
      const result = await graphqlClient
        .mutation(START_CONTAINER_MUTATION, {
          containerId: String(container.id),
          runnerId: String(container.runnerId),
        })
        .toPromise();
      if (isSessionStale(generation)) return;
      if (result.error || !result.data?.startContainer?.success) {
        throw result.error || new Error("Runner did not confirm start.");
      }
      toast.success(`Started ${container.name}`);
      setRevision((value) => value + 1);
      onStarted?.();
    } catch (err) {
      if (!isSessionStale(generation))
        toast.error(`Unable to start ${container.name}. ${err.message}`);
    } finally {
      setStarting(false);
    }
  };

  const currentDigests = info?.repoDigests?.length
    ? info.repoDigests
    : [info?.currentDigest].filter(Boolean);
  return (
    <article aria-busy={loading}>
      <Link to={containersPath(view)} className={styles.back}>
        <ArrowLeft size={18} aria-hidden="true" />
        Containers
      </Link>
      <header className={styles.header}>
        <h2 className={styles.title}>{container.name}</h2>
        {state && (
          <StatusBadge tone={state === "running" ? "good" : "neutral"}>
            {state[0].toUpperCase() + state.slice(1)}
          </StatusBadge>
        )}
        {info?.hasUpdate && <StatusBadge tone="bad">Update available</StatusBadge>}
        <div className={styles.headerActions}>
          <Button
            size="sm"
            variant="outline"
            icon={RefreshCw}
            disabled={loading || starting}
            onClick={() => setRevision((v) => v + 1)}
          >
            Refresh
          </Button>
          {onRepull && canStart && (
            <Button
              size="sm"
              variant="outline"
              disabled={busy || starting || !info}
              onClick={start}
            >
              {starting ? "Starting…" : "Start"}
            </Button>
          )}
          {onRepull && (
            <Button
              size="sm"
              disabled={busy || starting || !info || !!blockedMessage}
              onClick={onRepull}
            >
              Pull and recreate
            </Button>
          )}
        </div>
      </header>
      {upgrades.length > 0 && (
        <div className={styles.upgrades} role="status">
          {upgrades.map((item) => (
            <UpdatingCard
              key={item.key}
              item={item}
              onDismiss={onDismissUpgrade}
              onNavigateToLogs={onNavigateToLogs}
            />
          ))}
        </div>
      )}
      {onRepull && blockedMessage && <p className={styles.footerNote}>{blockedMessage}</p>}
      <div>
        {loading && <LoadingSpinner size="md" message="Loading the container…" />}
        {error && (
          <LoadError onRetry={() => setRevision((v) => v + 1)}>
            This container could not be loaded: {error}
          </LoadError>
        )}
        {info && (
          <>
            <div className={styles.topSection}>
              <section className={styles.metadataCard} aria-label="Container information">
                <h3 className={styles.cardTitle}>About</h3>
                <dl className={styles.metadataGrid}>
                  {Object.entries({
                    Name: info.container?.container_name || container.name,
                    Source: info.container?.runner_name,
                    "Container ID": container.id,
                    "Read at": formatDate(info.metadata?.queried_at),
                    Image: info.container?.image,
                    State: info.container?.state,
                    Stack: info.container?.stackName,
                  }).map(([label, value]) => (
                    <div
                      className={`${styles.metadataItem} ${label === "Image" ? styles.metadataImage : ""}`}
                      key={label}
                    >
                      <dt className={styles.metadataLabel}>{label}</dt>
                      <dd
                        className={`${styles.metadataValue} ${label === "Container ID" ? styles.monoValue : ""}`}
                      >
                        {value || <span className={styles.nullValue}>Not available</span>}
                      </dd>
                    </div>
                  ))}
                </dl>
              </section>
              <section className={styles.comparisonCard} aria-label="Image digest comparison">
                <h3 className={styles.cardTitle}>Image digests</h3>
                <div className={styles.comparisonGrid}>
                  <div className={styles.digestColumn}>
                    <div className={styles.digestHeader}>
                      <h4 className={styles.digestLabel}>Running</h4>
                      {currentDigests.length > 1 && (
                        <span className={styles.countBadge}>{currentDigests.length} digests</span>
                      )}
                    </div>
                    <div className={styles.digestBox}>
                      {currentDigests.length ? (
                        <div className={styles.digestList}>
                          {currentDigests.map((digest) => (
                            <code className={styles.digestCode} key={digest}>
                              {digest}
                            </code>
                          ))}
                        </div>
                      ) : (
                        <span className={styles.nullValue}>Not available</span>
                      )}
                    </div>
                  </div>
                  <div className={styles.vsDivider}>
                    <span className={styles.vsText}>VS</span>
                  </div>
                  <div className={styles.digestColumn}>
                    <div className={styles.digestHeader}>
                      <h4 className={styles.digestLabel}>Newest in the registry</h4>
                      {info.hasUpdate && (
                        <span className={styles.updateBadge}>Update available</span>
                      )}
                    </div>
                    <div
                      className={`${styles.digestBox} ${info.hasUpdate ? styles.digestBoxUpdated : ""}`}
                    >
                      {info.latestDigest ? (
                        <code className={styles.digestCode}>{info.latestDigest}</code>
                      ) : (
                        <span className={styles.nullValue}>Not available</span>
                      )}
                    </div>
                  </div>
                </div>
                <dl className={styles.providerInfo}>
                  <div className={styles.providerItem}>
                    <dt className={styles.providerLabel}>Provider</dt>
                    <dd className={styles.providerValue}>
                      {info.registryImageVersion?.provider || "Not available"}
                    </dd>
                  </div>
                  <div className={styles.providerItem}>
                    <dt className={styles.providerLabel}>Last checked</dt>
                    <dd className={styles.providerValue}>
                      {formatDate(info.registryImageVersion?.last_checked)}
                    </dd>
                  </div>
                </dl>
              </section>
            </div>
            <div className={styles.sectionsContainer}>
              <RecordSection title="Upgrade history" records={info.upgradeHistory} icon={History} />
              {developerModeEnabled && (
                <>
                  <div className={styles.debuggingHeader}>
                    <Database size={20} className={styles.debuggingIcon} aria-hidden="true" />
                    <h3 className={styles.debuggingTitle}>Debugging</h3>
                    <span className={styles.debuggingBadge}>Developer mode</span>
                  </div>
                  <RecordSection
                    title="Container record"
                    records={info.containerRecords?.[0] || info.container}
                  />
                  <RecordSection
                    title="Current deployed image"
                    records={info.deployedImage}
                    icon={Package}
                  />
                  <RecordSection
                    title="All deployed images for this image and tag"
                    records={info.allDeployedImages}
                    icon={Package}
                  />
                  <RecordSection
                    title="Registry image version"
                    records={info.registryImageVersion}
                  />
                  <RecordSection
                    title="All registry versions of this image"
                    records={info.allRegistryImageVersions}
                  />
                  <RecordSection
                    title="Containers with the same name"
                    records={info.allContainersWithSameName}
                    icon={AlertCircle}
                  />
                </>
              )}
            </div>
            <p className={styles.footerNote}>
              Shows the last 20 upgrades
              {developerModeEnabled ? " and up to 100 records in each section" : ""}.
            </p>
          </>
        )}
      </div>
    </article>
  );
}

ContainerDetails.propTypes = {
  container: PropTypes.object.isRequired,
  view: PropTypes.string,
  developerModeEnabled: PropTypes.bool,
  busy: PropTypes.bool,
  blockedMessage: PropTypes.string,
  onRepull: PropTypes.func,
  upgrades: PropTypes.arrayOf(PropTypes.object),
  onDismissUpgrade: PropTypes.func,
  onNavigateToLogs: PropTypes.func,
  onStarted: PropTypes.func,
};
