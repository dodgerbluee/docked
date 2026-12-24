import React, { useEffect, useState } from "react";
import PropTypes from "prop-types";
import Button from "../ui/Button";
import Modal from "../ui/Modal";
import { AppResults } from "./AppIntentForm";
import card from "./IntentCard.module.css";
import styles from "./AppIntent.module.css";

export default function AppIntentCard({
  intent,
  onToggle,
  onEdit,
  onDelete,
  onExecute,
  onDryRun,
  fetchExecutions,
}) {
  const [dialog, setDialog] = useState("");
  const [busy, setBusy] = useState(false);
  const [history, setHistory] = useState(null);
  const { id, name, appPolicy: p, enabled, dryRun } = intent;
  useEffect(() => {
    if (dialog !== "history") return undefined;
    let active = true,
      timer;
    const load = async () => {
      const result = await fetchExecutions(id);
      if (!active) return;
      setHistory(result);
      if (result.executions?.some((row) => ["pending", "running"].includes(row.status)))
        timer = setTimeout(load, 2500);
    };
    load();
    return () => {
      active = false;
      clearTimeout(timer);
    };
  }, [dialog, id, fetchExecutions]);
  const run = async (test) => {
    setBusy(true);
    try {
      const result = await (test ? onDryRun : onExecute)(id);
      if (result.success) {
        setHistory(null);
        setDialog("history");
      }
    } finally {
      setBusy(false);
    }
  };
  return (
    <article className={card.card}>
      <div className={card.cardHeader}>
        <h3 className={card.name}>{name}</h3>
        <Button size="sm" variant="outline" onClick={() => onToggle(id)}>
          {enabled ? "Pause" : "Enable"}
        </Button>
      </div>
      <strong>
        Apps · {p.action} · {dryRun ? "Dry run" : "Live"}
        {!enabled && " · Paused"}
      </strong>
      <span>
        {p.scope === "selected" ? p.apps?.length + " selected apps" : "All matching apps"} ·{" "}
        {p.runnerIds?.length} runners{p.updatesOnly && " · Updates only"}
      </span>
      <small>
        {intent.scheduleType === "IMMEDIATE"
          ? "On new app update"
          : intent.scheduleCron + " · " + intent.scheduleTimezone}
      </small>
      <div className={styles.buttons}>
        <Button size="sm" variant="outline" onClick={() => onEdit(intent)}>
          Edit
        </Button>
        <Button
          size="sm"
          variant="outline"
          onClick={() => {
            setHistory(null);
            setDialog("history");
          }}
        >
          History
        </Button>
        <Button size="sm" variant="outline" onClick={() => onDelete(id, name).catch(() => {})}>
          Delete
        </Button>
        <Button size="sm" disabled={busy} variant="outline" onClick={() => run(true)}>
          Dry run
        </Button>
        {!dryRun && (
          <Button size="sm" disabled={busy} onClick={() => setDialog("confirm")}>
            Run now
          </Button>
        )}
      </div>
      {dialog && (
        <Modal
          isOpen
          onClose={() => setDialog("")}
          title={dialog === "confirm" ? "Run " + name + "?" : "History · " + name}
        >
          {dialog === "confirm" ? (
            <>
              <p>
                This will run {p.action} on all currently eligible apps in this intent. Services may
                briefly go offline.
              </p>
              <div className={styles.buttons}>
                <Button variant="outline" onClick={() => setDialog("")}>
                  Cancel
                </Button>
                <Button disabled={busy} onClick={() => run(false)}>
                  Run {p.action}
                </Button>
              </div>
            </>
          ) : !history ? (
            "Loading…"
          ) : (
            history.error ||
            (!history.executions.length
              ? "No executions yet."
              : history.executions.map((row, i) => (
                  <details key={row.id} open={i === 0}>
                    <summary>
                      {new Date(row.startedAt).toLocaleString()} · {row.appReport?.action}{" "}
                      {row.appReport?.dryRun && "· Dry run"} · {row.status}
                    </summary>
                    <p>
                      {row.triggerType?.replaceAll("_", " ")} {row.errorMessage}
                    </p>
                    <AppResults items={row.appReport?.items || []} />
                  </details>
                )))
          )}
        </Modal>
      )}
    </article>
  );
}
AppIntentCard.propTypes = {
  intent: PropTypes.object.isRequired,
  onEdit: PropTypes.func.isRequired,
  onDelete: PropTypes.func.isRequired,
  onToggle: PropTypes.func.isRequired,
  onExecute: PropTypes.func.isRequired,
  onDryRun: PropTypes.func.isRequired,
  fetchExecutions: PropTypes.func.isRequired,
};
