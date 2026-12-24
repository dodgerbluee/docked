import React, { useState } from "react";
import PropTypes from "prop-types";
import CreateIntentModal from "../intents/CreateIntentModal";
import { graphqlClient } from "../../graphql/client";
import { CREATE_INTENT_MUTATION } from "../../graphql/queries";
import AppCard from "./AppCard";
import Button from "../ui/Button";
import Modal from "../ui/Modal";
import styles from "../../pages/AppsPage.module.css";

const actions = { upgrade: "Upgrade", restart: "Restart", backup: "Backup" };

function resolveCard({ app, runner }, action, runningKeys, excluded) {
  const key = JSON.stringify([runner.id, app.name]);
  const ops = app.operations || [];
  const matches = ops.filter((op) => op.bulkAction === action);
  const busy = ops.some(
    (op) => op.active || runningKeys.has(`${runner.id}:${app.name}:${op.name}`)
  );
  let reason = "";
  if (busy) reason = "Already running";
  else if (!matches.length) reason = `No ${actions[action]} action`;
  else if (matches.length > 1) reason = `Multiple ${actions[action]} actions`;
  return {
    key,
    app,
    runner,
    op: reason ? null : matches[0],
    reason,
    selected: !reason && !excluded.has(key),
  };
}

// Do not silently change a reviewed batch if a background refresh finishes
// while the confirmation dialog is open.
function signature(rows) {
  return JSON.stringify(
    rows.map(({ key, op }) => [key, op.name, op.label, op.command, op.lastRun?.id])
  );
}

export default function BulkAppGrid({ items, runningKeys, onRun, refreshing }) {
  const [action, setAction] = useState("upgrade");
  const [excluded, setExcluded] = useState(new Set());
  const [draft, setDraft] = useState(null);
  const [saved, setSaved] = useState("");
  const [review, setReview] = useState(null);
  const rows = items.map((item) => resolveCard(item, action, runningKeys, excluded));
  const eligible = rows.filter((row) => !row.reason);
  const selected = rows.filter((row) => row.selected);
  const count = selected.length;
  const stale = review && signature(selected) !== signature(review.selected);
  const label = actions[action];

  function toggle(keys, checked) {
    setExcluded((prev) => {
      const next = new Set(prev);
      for (const key of keys) {
        if (checked) next.delete(key);
        else next.add(key);
      }
      return next;
    });
  }

  return (
    <>
      <div className={styles.bulkBar} role="group" aria-label="Bulk actions">
        <select
          aria-label="Bulk action"
          value={action}
          onChange={(e) => {
            setAction(e.target.value);
            setExcluded(new Set());
          }}
        >
          {Object.entries(actions).map(([value, name]) => (
            <option key={value} value={value}>
              {name}
            </option>
          ))}
        </select>
        <label>
          <input
            type="checkbox"
            checked={count > 0 && count === eligible.length}
            disabled={!eligible.length}
            ref={(node) => {
              if (node) node.indeterminate = count > 0 && count < eligible.length;
            }}
            onChange={(e) =>
              toggle(
                eligible.map((row) => row.key),
                e.target.checked
              )
            }
          />
          Select all eligible
        </label>
        <span aria-live="polite">
          <b>{count} selected</b> · {rows.length} in view · {rows.length - eligible.length}{" "}
          unavailable
        </span>
        <Button
          size="sm"
          variant="outline"
          disabled={!count || refreshing || count > 500}
          onClick={() => {
            const apps = selected.map(({ runner, app }) => ({
              runnerId: Number(runner.id),
              name: app.name,
            }));
            setSaved("");
            setDraft({
              appPolicy: {
                action,
                scope: "selected",
                apps,
                runnerIds: [...new Set(apps.map((a) => a.runnerId))],
                exclude: [],
                updatesOnly: action === "upgrade",
              },
            });
          }}
        >
          Create intent
        </Button>
        <Button
          size="sm"
          disabled={!count || refreshing || count > 500}
          onClick={() => setReview({ selected, skipped: rows.filter((row) => !row.selected) })}
        >
          Review {count} {count === 1 ? "app" : "apps"} →
        </Button>
        {count > 500 && <span role="alert">Select up to 500 apps at a time.</span>}
      </div>
      {saved && <p role="status">Created {saved} in Intents.</p>}
      {draft && (
        <CreateIntentModal
          isOpen
          initialData={draft}
          onClose={() => setDraft(null)}
          onSubmit={async (input) => {
            const { error, data } = await graphqlClient
              .mutation(CREATE_INTENT_MUTATION, { input })
              .toPromise();
            if (error || !data?.createIntent)
              return { success: false, error: error?.message || "Unable to save intent" };
            setSaved(input.name);
            return { success: true };
          }}
        />
      )}
      {!rows.length && (
        <p className={styles.emptyStateText}>No apps with pending updates match these filters.</p>
      )}
      <div className={styles.grid}>
        {rows.map((row) => (
          <AppCard
            key={row.key}
            runner={row.runner}
            app={row.app}
            runningKeys={runningKeys}
            bulk={row}
            onSelect={(checked) => toggle([row.key], checked)}
          />
        ))}
      </div>
      {review && (
        <Modal
          isOpen
          onClose={() => setReview(null)}
          title={`${label} ${review.selected.length} ${review.selected.length === 1 ? "app" : "apps"}?`}
        >
          <div className={styles.bulkReview}>
            <p>
              Check the operation assigned to each app.{" "}
              {action !== "backup" && "Services may briefly go offline."}
            </p>
            <small>
              Up to four operations run at once. You can close the progress window, but stay on Apps
              until the batch finishes.
            </small>
            {review.selected.map(({ key, app, runner, op }) => (
              <div key={key} className={styles.reviewItem}>
                <div>
                  <strong>{app.name}</strong>
                  <small>{runner.name}</small>
                </div>
                <div>
                  {op.label || op.name}
                  {op.label && op.label !== op.name && <small>{op.name}</small>}
                </div>
                {op.command && (
                  <details>
                    <summary>Command</summary>
                    <pre>{op.command}</pre>
                  </details>
                )}
              </div>
            ))}
            {!!review.skipped.length && (
              <div className={styles.confirmMeta}>
                <strong>Skipped ({review.skipped.length})</strong>
                {review.skipped.map(({ key, runner, app, reason }) => (
                  <div key={key}>
                    {app.name} · {runner.name} · {reason || "Deselected"}
                  </div>
                ))}
              </div>
            )}
            {stale && (
              <p role="alert">
                The available operations changed. Go back and review the selection again.
              </p>
            )}
            <div className={styles.confirmFooter}>
              <Button variant="outline" onClick={() => setReview(null)}>
                Back
              </Button>
              <Button disabled={stale || refreshing} onClick={() => onRun(review.selected, action)}>
                Run {label} ({review.selected.length})
              </Button>
            </div>
          </div>
        </Modal>
      )}
    </>
  );
}

BulkAppGrid.propTypes = {
  items: PropTypes.array.isRequired,
  runningKeys: PropTypes.instanceOf(Set).isRequired,
  onRun: PropTypes.func.isRequired,
  refreshing: PropTypes.bool,
};
