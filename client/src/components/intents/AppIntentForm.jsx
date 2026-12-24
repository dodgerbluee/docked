import React, { useState, useEffect } from "react";
import PropTypes from "prop-types";
import { graphqlClient } from "../../graphql/client";
import { PREVIEW_APP_INTENT_QUERY, RUNNERS_QUERY } from "../../graphql/queries";
import Button from "../ui/Button";
import styles from "./AppIntent.module.css";

const defaults = {
  action: "upgrade",
  updatesOnly: true,
  scope: "all",
  runnerIds: [],
  apps: [],
  exclude: [],
};
const schedules = {
  "0 3 * * *": "Daily at 3 am",
  "0 3 * * 0": "Sunday at 3 am",
  "0 * * * *": "Hourly",
};
const keyOf = (a) => a.runnerId + "/" + a.name;
const has = (refs, item) => refs.some((a) => keyOf(a) === keyOf(item));

export function AppResults({ items }) {
  return (
    <div className={styles.list}>
      {items.map((item) => (
        <div className={styles.result} key={keyOf(item)}>
          <strong>{item.name || item.runner}</strong>
          <span data-status={item.status}>{item.status.replace("_", " ")}</span>
          <small>
            {[item.name && item.runner, item.label || item.operation, item.version, item.reason]
              .filter(Boolean)
              .join(" · ")}
          </small>
        </div>
      ))}
    </div>
  );
}
AppResults.propTypes = { items: PropTypes.array.isRequired };

export default function AppIntentForm({ initialData, onSubmit, onCancel, isSubmitting }) {
  const [policy, setPolicy] = useState({ ...defaults, ...initialData?.appPolicy });
  const [name, setName] = useState(initialData?.name || "");
  const [dryRun, setDry] = useState(initialData?.dryRun ?? true);
  const [scheduleType, setSchedule] = useState(initialData?.scheduleType || "SCHEDULED");
  const [cron, setCron] = useState(initialData?.scheduleCron || "0 3 * * *");
  const [custom, setCustom] = useState(!Object.hasOwn(schedules, cron));
  const [zone, setZone] = useState(
    initialData?.scheduleTimezone || Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC"
  );
  const [hosts, setHosts] = useState([]);
  const [error, setError] = useState("");
  const [review, setReview] = useState(false);
  const [refresh, setRefresh] = useState(0);
  const [snapshot, setSnapshot] = useState(null);
  const { action, runnerIds, scope, updatesOnly } = policy;
  const selected = scope === "selected";
  const field = selected ? "apps" : "exclude";
  const refs = policy[field] || [];
  const change = (patch) => setPolicy({ ...policy, ...patch });
  useEffect(() => {
    let active = true;
    graphqlClient
      .query(RUNNERS_QUERY)
      .toPromise()
      .then(({ data, error }) => {
        if (!active) return;
        if (error) setError(error.message);
        else
          setHosts(data.runners.filter((r) => r.enabled).map((r) => ({ ...r, id: Number(r.id) })));
      });
    return () => {
      active = false;
    };
  }, []);
  const query = JSON.stringify({ ...defaults, action, updatesOnly, runnerIds });
  useEffect(() => {
    if (!JSON.parse(query).runnerIds.length) return undefined;
    let active = true;
    const timer = setTimeout(async () => {
      const { data, error } = await graphqlClient
        .query(PREVIEW_APP_INTENT_QUERY, { policy: JSON.parse(query) })
        .toPromise();
      if (active)
        setSnapshot({
          query,
          refresh,
          error: error?.message,
          items: data?.previewAppIntent?.items || [],
        });
    }, 180);
    return () => {
      active = false;
      clearTimeout(timer);
    };
  }, [query, refresh]);
  const ready = snapshot?.query === query && snapshot.refresh === refresh;
  const items = ready ? [...snapshot.items] : [];
  for (const ref of refs) {
    if (!has(items, ref))
      items.push({
        ...ref,
        runner: hosts.find((r) => r.id === ref.runnerId)?.name || "Runner " + ref.runnerId,
        status: "skipped",
        reason: "App unavailable",
      });
  }
  const results = items
    .filter((a) => !selected || !a.name || has(refs, a))
    .map((a) => (!selected && has(refs, a) ? { ...a, status: "skipped", reason: "Excluded" } : a));
  const eligible = results.filter((a) => a.status === "eligible").length;
  const valid =
    ready &&
    !snapshot.error &&
    name.trim() &&
    runnerIds.length &&
    (!selected || refs.length) &&
    runnerIds.every((id) => hosts.some((r) => r.id === id)) &&
    (scheduleType === "IMMEDIATE" || cron.trim().split(/\s+/).length === 5) &&
    zone.trim();
  const toggleHost = (id) => {
    const ids = runnerIds.includes(id) ? runnerIds.filter((n) => n !== id) : [...runnerIds, id];
    change({ runnerIds: ids, [field]: refs.filter((a) => ids.includes(a.runnerId)) });
  };
  const save = async () => {
    try {
      const result = await onSubmit({
        name: name.trim(),
        appPolicy: policy,
        dryRun,
        scheduleType,
        scheduleCron: scheduleType === "SCHEDULED" ? cron.trim() : "",
        scheduleTimezone: zone.trim(),
      });
      if (!result?.success) setError(result?.error || "Unable to save intent");
    } catch (e) {
      setError(e.message);
    }
  };
  return (
    <div className={styles.editor}>
      <div className={styles.layout}>
        {review ? (
          <section className={styles.fields}>
            <h3>Review {name}</h3>
            <strong>
              {dryRun ? "Dry run only" : "Live execution"} · {action}
            </strong>
            <p>
              {selected
                ? refs.length + " selected apps"
                : "All matching apps, including future apps"}{" "}
              on{" "}
              {hosts
                .filter((r) => runnerIds.includes(r.id))
                .map((r) => r.name)
                .join(", ")}
              {updatesOnly ? " with pending updates" : ""}.
            </p>
            {!selected && refs.length > 0 && (
              <p>Excluded apps · {refs.map((a) => a.name).join(", ")}</p>
            )}
            <p>
              {scheduleType === "IMMEDIATE"
                ? "When an app scan finds a new version"
                : (schedules[cron] || cron) + " · " + zone}
            </p>
            <p>
              {dryRun
                ? "Runs will record matches without starting operations."
                : "This intent can start operations automatically. Services may briefly go offline."}
            </p>
          </section>
        ) : (
          <section className={styles.fields}>
            <label>
              Intent name
              <input
                value={name}
                placeholder="Nightly app upgrades"
                onChange={(e) => setName(e.target.value)}
              />
            </label>
            <div className={styles.segment}>
              {["upgrade", "restart", "backup"].map((value) => (
                <button
                  key={value}
                  aria-pressed={action === value}
                  onClick={() => {
                    if (value === action) return;
                    if (value !== "upgrade") setSchedule("SCHEDULED");
                    change({ action: value, updatesOnly: value === "upgrade" });
                  }}
                >
                  {value}
                </button>
              ))}
            </div>
            <strong>Runners</strong>
            <div className={styles.choices}>
              {[
                ...hosts,
                ...runnerIds
                  .filter((id) => !hosts.some((r) => r.id === id))
                  .map((id) => ({ id, name: "Unavailable runner " + id })),
              ].map((r) => (
                <label key={r.id}>
                  <input
                    type="checkbox"
                    checked={runnerIds.includes(r.id)}
                    onChange={() => toggleHost(r.id)}
                  />
                  {r.name}
                </label>
              ))}
              {!hosts.length && <small>No enabled runners loaded</small>}
            </div>
            <label>
              Target apps
              <select
                value={scope}
                onChange={(e) => change({ scope: e.target.value, apps: [], exclude: [] })}
              >
                <option value="all">All matching apps, including future apps</option>
                <option value="selected">Only selected apps</option>
              </select>
            </label>
            {runnerIds.length > 0 && (
              <>
                <strong>{selected ? "Include apps" : "Exclude apps (optional)"}</strong>
                <div className={styles.choices}>
                  {items
                    .filter((a) => a.name)
                    .map((a) => (
                      <label key={keyOf(a)}>
                        <input
                          type="checkbox"
                          checked={has(refs, a)}
                          onChange={() =>
                            change({
                              [field]: has(refs, a)
                                ? refs.filter((b) => keyOf(a) !== keyOf(b))
                                : [...refs, { runnerId: a.runnerId, name: a.name }],
                            })
                          }
                        />
                        {a.name} · {a.runner}
                      </label>
                    ))}
                </div>
              </>
            )}
            <label>
              <input
                type="checkbox"
                checked={updatesOnly}
                disabled={action === "upgrade"}
                onChange={(e) => change({ updatesOnly: e.target.checked })}
              />
              Only apps with pending updates
            </label>
            <label>
              Run
              <select value={scheduleType} onChange={(e) => setSchedule(e.target.value)}>
                <option value="SCHEDULED">On a schedule</option>
                {action === "upgrade" && (
                  <option value="IMMEDIATE">When a scan finds a new update</option>
                )}
              </select>
            </label>
            {scheduleType === "SCHEDULED" && (
              <>
                <label>
                  Frequency
                  <select
                    value={custom ? "custom" : cron}
                    onChange={(e) => {
                      const value = e.target.value;
                      setCustom(value === "custom");
                      if (value !== "custom") setCron(value);
                    }}
                  >
                    {Object.entries(schedules).map(([value, label]) => (
                      <option key={value} value={value}>
                        {label}
                      </option>
                    ))}
                    <option value="custom">Custom cron</option>
                  </select>
                </label>
                {custom && (
                  <label>
                    Cron schedule
                    <input value={cron} onChange={(e) => setCron(e.target.value)} />
                    <small>Minute, hour, day of month, month, day of week</small>
                  </label>
                )}
                <label>
                  Time zone
                  <input value={zone} onChange={(e) => setZone(e.target.value)} />
                </label>
              </>
            )}
            <label>
              <input type="checkbox" checked={dryRun} onChange={(e) => setDry(e.target.checked)} />
              Dry run mode
            </label>
          </section>
        )}
        <aside className={styles.preview} aria-live="polite">
          <strong>Execution preview</strong>
          {!runnerIds.length ? (
            <p>Select runners to see matching apps.</p>
          ) : !ready ? (
            <p>Checking runners…</p>
          ) : snapshot.error ? (
            <p role="alert">{snapshot.error}</p>
          ) : (
            <>
              <p>
                {eligible} eligible · {results.length - eligible} skipped or unavailable
              </p>
              <AppResults items={results} />
              {refresh > 0 && <small>Dry run preview refreshed. No actions started.</small>}
            </>
          )}
        </aside>
      </div>
      {error && <p role="alert">{error}</p>}
      <div className={styles.buttons}>
        <Button
          disabled={isSubmitting}
          variant="outline"
          onClick={() => (review ? setReview(false) : onCancel())}
        >
          {review ? "Back" : "Cancel"}
        </Button>
        {!review && (
          <Button
            variant="outline"
            disabled={!runnerIds.length}
            onClick={() => setRefresh(refresh + 1)}
          >
            Test dry run
          </Button>
        )}
        <Button
          disabled={!valid || isSubmitting}
          onClick={() => (review ? save() : setReview(true))}
        >
          {review
            ? (initialData?.id ? "Save" : "Create") + (dryRun ? " dry-run intent" : " live intent")
            : "Review intent"}
        </Button>
      </div>
    </div>
  );
}
AppIntentForm.propTypes = {
  initialData: PropTypes.object,
  onSubmit: PropTypes.func.isRequired,
  onCancel: PropTypes.func.isRequired,
  isSubmitting: PropTypes.bool,
};
