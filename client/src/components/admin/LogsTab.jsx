import React, { useState, useEffect, useLayoutEffect, useMemo, useRef, useCallback } from "react";
import { ChevronDown, ChevronRight, Pause, Play } from "lucide-react";
import { graphqlClient } from "../../graphql/client";
import { LOGS_QUERY } from "../../graphql/queries";
import Button from "../ui/Button";
import LoadError from "../ui/LoadError";
import LoadingSpinner from "../ui/LoadingSpinner";
import { SettingSection } from "../ui/Settings";
import ToggleButton from "../ui/ToggleButton";
import styles from "./LogsTab.module.css";

const DEFAULT_TAIL_LINES = 500;
const MAX_TAIL_LINES = 5000;
const REFRESH_MS = 2000;

/** What each view leaves in; null leaves everything. */
const VIEWS = [
  { value: "all", label: "Everything", none: "The log is empty.", levels: null },
  {
    value: "warnings",
    label: "Warnings",
    none: "No warnings or errors",
    levels: ["warn", "error"],
  },
  { value: "errors", label: "Errors", none: "No errors", levels: ["error"] },
];

function normalizeLevel(level) {
  if (!level || typeof level !== "string") return "other";
  const lower = level.toLowerCase();
  if (lower === "info") return "info";
  if (lower === "warn" || lower === "warning") return "warn";
  if (lower === "error" || lower === "err" || lower === "critical") return "error";
  if (lower === "debug") return "debug";
  return "other";
}

function getLevelFromLine(line) {
  try {
    const parsed = JSON.parse(line);
    if (parsed && typeof parsed === "object" && parsed.level) {
      return normalizeLevel(parsed.level);
    }
  } catch {
    // not JSON
  }
  const bracketMatch = line.match(/(\[)(info|warn|warning|error|err|debug)(\])/i);
  if (bracketMatch) {
    return normalizeLevel(bracketMatch[2]);
  }
  return "other";
}

/**
 * LogsTab Component
 * The server log, newest line first, with the level of each line in colour.
 *
 * Uses byte-offset streaming so the log file is never fully read into memory —
 * safe for deployments that run for months with large log files.
 */
function LogsTab() {
  const [logLines, setLogLines] = useState([]); // array of raw log line strings
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(null);
  const [autoRefresh, setAutoRefresh] = useState(true);
  const [expandedLogs, setExpandedLogs] = useState(new Set());
  const hasTail = useRef(false);
  const [view, setView] = useState("all");
  const [tailLines, setTailLines] = useState(DEFAULT_TAIL_LINES);
  const [tailLinesInput, setTailLinesInput] = useState(String(DEFAULT_TAIL_LINES));

  // Byte offset tracking — replaces line-count tracking
  const lastFileSizeRef = useRef(0);

  /**
   * Apply a rolling window: keep only the newest `max` lines.
   * Prevents unbounded memory growth when streaming long-running deployments.
   */
  const applyRollingWindow = useCallback(
    (lines, max) => (lines.length > max ? lines.slice(lines.length - max) : lines),
    []
  );

  // Reads are serialized through one queue and tagged with the tail generation
  // they were issued for. Two overlapping incremental reads would both start
  // from the same byte offset and append the same chunk twice, and a slow
  // response can land after a newer one and rewind the tail. A full re-tail
  // (a new tail size, or a rotation) bumps the generation, which retires
  // anything still queued or in flight for the previous tail.
  const logsGenerationRef = useRef(0);
  const logsQueueRef = useRef(Promise.resolve());
  const fetchLogsRef = useRef(null);

  const runFetchLogs = useCallback(
    async (incremental, generation) => {
      try {
        setError(null);
        if (!incremental) setLoading(true);

        const vars = incremental ? { offset: lastFileSizeRef.current } : { lines: tailLines };

        const result = await graphqlClient.query(LOGS_QUERY, vars).toPromise();
        if (generation !== logsGenerationRef.current) return;
        if (result.error) {
          setError(result.error.message || "Failed to fetch logs");
          return;
        }

        const { logs: rawLogs, fileSize, rotated } = result.data?.logs || {};

        // If the log file was rotated (fileSize shrank), do a fresh tail load
        if (rotated) {
          lastFileSizeRef.current = 0;
          fetchLogsRef.current(false);
          return;
        }

        lastFileSizeRef.current = fileSize ?? 0;

        const incoming =
          rawLogs && rawLogs.trim() ? rawLogs.split("\n").filter((l) => l.trim()) : [];

        if (incremental) {
          if (incoming.length > 0) {
            setLogLines((prev) => applyRollingWindow([...prev, ...incoming], tailLines));
          }
        } else {
          // A full tail always replaces, including with nothing: a log file
          // truncated or rotated down to empty kept showing the lines from
          // before it was emptied, because an empty response was skipped.
          setLogLines(applyRollingWindow(incoming, tailLines));
        }

        hasTail.current = true;
      } catch (err) {
        console.error("Error fetching logs:", err);
        if (generation === logsGenerationRef.current) {
          setError(err.response?.data?.error || err.message || "Failed to fetch logs");
        }
      } finally {
        if (generation === logsGenerationRef.current) setLoading(false);
      }
    },
    [tailLines, applyRollingWindow]
  );

  const fetchLogs = useCallback(
    (incremental = false) => {
      if (!incremental) logsGenerationRef.current += 1;
      const generation = logsGenerationRef.current;
      logsQueueRef.current = logsQueueRef.current
        .then(
          () => generation === logsGenerationRef.current && runFetchLogs(incremental, generation)
        )
        .catch(() => {});
      return logsQueueRef.current;
    },
    [runFetchLogs]
  );
  useLayoutEffect(() => {
    fetchLogsRef.current = fetchLogs;
  }, [fetchLogs]);

  // A new line limit needs a fresh tail. Retire pending reads on unmount.
  useEffect(() => {
    hasTail.current = false;
    fetchLogs(false);
    return () => {
      logsGenerationRef.current += 1;
    };
  }, [fetchLogs]);

  // Wait for the previous read before scheduling another. Retry the full
  // tail after an initial error so a slow connection never queues a backlog.
  useEffect(() => {
    if (!autoRefresh) return;
    let cancelled = false;
    let timer;
    const schedule = () => {
      if (cancelled) return;
      timer = setTimeout(() => fetchLogs(hasTail.current).then(schedule), REFRESH_MS);
    };
    logsQueueRef.current.then(schedule);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [autoRefresh, fetchLogs]);

  // Re-tail when the user changes tailLines (full reload with new line count)
  const handleTailLinesChange = useCallback((e) => {
    setTailLinesInput(e.target.value);
  }, []);

  const handleTailLinesBlur = useCallback(() => {
    const parsed = parseInt(tailLinesInput, 10);
    if (isNaN(parsed) || parsed <= 0) {
      setTailLinesInput(String(tailLines));
      return;
    }
    const clamped = Math.min(parsed, MAX_TAIL_LINES);
    setTailLinesInput(String(clamped));
    if (clamped === tailLines) return;
    // The tailLines effect below performs the full re-tail. Marking this an
    // initial load would make that effect skip the fetch (and pause the
    // auto-refresh interval), leaving the viewer blank with nothing left to
    // refill it.
    lastFileSizeRef.current = 0;
    setLogLines([]);
    setTailLines(clamped);
  }, [tailLinesInput, tailLines]);

  const handleTailLinesKeyDown = useCallback((e) => {
    if (e.key === "Enter") {
      e.target.blur();
    }
  }, []);

  const toggleLogExpansion = (logIndex) => {
    setExpandedLogs((prev) => {
      const next = new Set(prev);
      if (next.has(logIndex)) next.delete(logIndex);
      else next.add(logIndex);
      return next;
    });
  };

  const formattedLogs = useMemo(() => {
    if (!logLines.length) return null;

    const withLevel = logLines.map((line, index) => ({
      line,
      index,
      level: getLevelFromLine(line),
    }));
    const { levels } = VIEWS.find(({ value }) => value === view);
    const filtered = levels ? withLevel.filter(({ level }) => levels.includes(level)) : withLevel;
    if (filtered.length === 0) return null;

    return filtered.reverse().map(({ line, index }) => {
      let logEntry = null;
      try {
        logEntry = JSON.parse(line);
      } catch {
        // Not JSON, treat as plain text
      }

      if (logEntry && typeof logEntry === "object") {
        const {
          time,
          timestamp = time,
          level,
          msg,
          message = msg,
          module,
          service,
          requestId,
          userId,
          jobId,
          batchId,
          ...metadata
        } = logEntry;

        let levelClass = styles.logDefault;
        const levelLower = (level || "").toLowerCase();
        if (levelLower === "info") levelClass = styles.logInfo;
        else if (levelLower === "warn" || levelLower === "warning") levelClass = styles.logWarn;
        else if (levelLower === "error" || levelLower === "err" || levelLower === "critical")
          levelClass = styles.logError;
        else if (levelLower === "debug") levelClass = styles.logDebug;

        const contextParts = [];
        if (module) contextParts.push(`[${module}]`);
        if (service) contextParts.push(`[${service}]`);
        if (requestId) contextParts.push(`[req:${String(requestId).substring(0, 8)}]`);
        if (userId) contextParts.push(`[user:${userId}]`);
        if (jobId) contextParts.push(`[job:${jobId}]`);
        if (batchId) contextParts.push(`[batch:${batchId}]`);
        const contextStr = contextParts.length > 0 ? contextParts.join(" ") + " " : "";

        let shortTimestamp = "";
        if (timestamp) {
          try {
            const d = new Date(timestamp);
            shortTimestamp = d.toLocaleTimeString([], {
              hour: "2-digit",
              minute: "2-digit",
              second: "2-digit",
            });
          } catch {
            shortTimestamp = timestamp;
          }
        }

        // Every request has the same message, so say which one it was.
        const { method, path, status, operation } = metadata;
        const summary =
          message === "request" && method && path
            ? [method, path, operation, status].filter(Boolean).join(" ")
            : message || "";

        const metaKeys = Object.keys(metadata).filter((key) => {
          const value = metadata[key];
          return (
            value !== null &&
            value !== undefined &&
            value !== "" &&
            ![
              "timestamp",
              "level",
              "message",
              "module",
              "service",
              "requestId",
              "userId",
              "jobId",
              "batchId",
              "stack",
            ].includes(key)
          );
        });

        const hasExpandableContent = metaKeys.length > 0 || metadata.stack;
        const isExpanded = expandedLogs.has(index);

        return (
          <div key={index} className={styles.logEntry}>
            <div
              className={`${styles.logLine} ${hasExpandableContent ? styles.logLineClickable : ""}`}
              onClick={hasExpandableContent ? () => toggleLogExpansion(index) : undefined}
              role={hasExpandableContent ? "button" : undefined}
              tabIndex={hasExpandableContent ? 0 : undefined}
              onKeyDown={
                hasExpandableContent
                  ? (e) => {
                      if (e.key === "Enter" || e.key === " ") {
                        e.preventDefault();
                        toggleLogExpansion(index);
                      }
                    }
                  : undefined
              }
            >
              <span className={styles.logMeta}>
                <span className={styles.expandIcon}>
                  {hasExpandableContent ? (
                    isExpanded ? (
                      <ChevronDown size={14} />
                    ) : (
                      <ChevronRight size={14} />
                    )
                  ) : (
                    <span style={{ width: "14px", display: "inline-block" }}></span>
                  )}
                </span>
                <span
                  className={styles.logTimestamp}
                  data-full={timestamp || ""}
                  data-short={shortTimestamp}
                >
                  {timestamp || ""}
                </span>
                <span className={styles.logDefault}> </span>
                <span className={styles.logBracket}>[</span>
                <span className={levelClass}>{level?.toUpperCase() || "UNKNOWN"}</span>
                <span className={styles.logBracket}>]</span>
              </span>
              {contextStr && <span className={styles.logContext}>{contextStr}</span>}
              <span className={styles.logMessage}>{summary}</span>
            </div>
            {isExpanded && metaKeys.length > 0 && (
              <div className={styles.logMetadata}>
                <div className={styles.metadataHeader}>Metadata</div>
                <pre className={styles.logMetadataContent}>
                  {JSON.stringify(
                    Object.fromEntries(metaKeys.map((k) => [k, metadata[k]])),
                    null,
                    2
                  )}
                </pre>
              </div>
            )}
            {isExpanded && metadata.stack && (
              <div className={styles.logStack}>
                <div className={styles.stackHeader}>Stack trace</div>
                <pre className={styles.logStackContent}>{metadata.stack}</pre>
              </div>
            )}
          </div>
        );
      }

      // Plain text log line
      const bracketMatch = line.match(/(\[)(info|warn|warning|error|err|debug)(\])/i);
      if (bracketMatch) {
        const matchIndex = bracketMatch.index;
        const beforeMatch = line.substring(0, matchIndex);
        const [, openBracket, levelText, closeBracket] = bracketMatch;
        const afterMatch = line.substring(matchIndex + bracketMatch[0].length);

        let levelClass = styles.logDefault;
        const lowerLevel = levelText.toLowerCase();
        if (lowerLevel === "info") levelClass = styles.logInfo;
        else if (lowerLevel === "warn" || lowerLevel === "warning") levelClass = styles.logWarn;
        else if (lowerLevel === "error" || lowerLevel === "err") levelClass = styles.logError;
        else if (lowerLevel === "debug") levelClass = styles.logDebug;

        return (
          <div key={index} className={styles.logEntry}>
            <div className={styles.logLine}>
              <span className={styles.expandIcon}>
                <span style={{ width: "14px", display: "inline-block" }}></span>
              </span>
              <span className={styles.logDefault}>{beforeMatch}</span>
              <span className={styles.logDefault}>{openBracket}</span>
              <span className={levelClass}>{levelText.toUpperCase()}</span>
              <span className={styles.logDefault}>{closeBracket}</span>
              <span className={styles.logDefault}>{afterMatch}</span>
            </div>
          </div>
        );
      }

      return (
        <div key={index} className={styles.logEntry}>
          <div className={styles.logLine}>
            <span className={styles.expandIcon}>
              <span style={{ width: "14px", display: "inline-block" }}></span>
            </span>
            <span className={styles.logDefault}>{line}</span>
          </div>
        </div>
      );
    });
  }, [logLines, expandedLogs, view]);

  const shownView = VIEWS.find(({ value }) => value === view);

  if (loading) return <LoadingSpinner size="md" message="Loading the log…" />;

  return (
    <SettingSection title="Server log" description="Newest first.">
      <div className={styles.toolbar}>
        <ToggleButton label="Show" options={VIEWS} value={view} onChange={setView} />
        <div className={styles.actions}>
          <label className={styles.tailLinesLabel} htmlFor="tail-lines-input">
            Lines
          </label>
          <input
            id="tail-lines-input"
            type="number"
            min="1"
            max={MAX_TAIL_LINES}
            value={tailLinesInput}
            onChange={handleTailLinesChange}
            onBlur={handleTailLinesBlur}
            onKeyDown={handleTailLinesKeyDown}
            className={styles.tailLinesInput}
          />
          <Button
            variant="outline"
            size="sm"
            icon={autoRefresh ? Pause : Play}
            onClick={() => setAutoRefresh(!autoRefresh)}
          >
            {autoRefresh ? "Pause" : "Resume"}
          </Button>
        </div>
      </div>
      {error && (
        <LoadError onRetry={() => fetchLogs(logLines.length > 0)}>
          The log could not be loaded: {error}
        </LoadError>
      )}
      {/* A scrolling area has to be reachable by keyboard. */}
      {/* eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex */}
      <div className={styles.content} tabIndex={0} role="region" aria-label="Log lines">
        {formattedLogs ? (
          <div className={styles.logContent}>{formattedLogs}</div>
        ) : (
          <div className={styles.empty}>
            {shownView.levels
              ? `${shownView.none} in the last ${tailLines} lines.`
              : shownView.none}
          </div>
        )}
      </div>
    </SettingSection>
  );
}

export default LogsTab;
