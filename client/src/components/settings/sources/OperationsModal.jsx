import React, { useCallback, useEffect, useState } from "react";
import PropTypes from "prop-types";
import axios from "axios";
import { API_BASE_URL } from "../../../constants/api";
import Button from "../../ui/Button";
import LoadError from "../../ui/LoadError";
import LoadingSpinner from "../../ui/LoadingSpinner";
import Modal from "../../ui/Modal";
import ModalActions from "../../ui/ModalActions";
import { SettingRow, SettingRows } from "../../ui/Settings";

function age(time) {
  const minutes = Math.floor((Date.now() - new Date(time).getTime()) / 60000);
  if (minutes < 1) return "just now";
  if (minutes < 60) return `${minutes} min ago`;
  if (minutes < 1440) return `${Math.floor(minutes / 60)} h ago`;
  return `${Math.floor(minutes / 1440)} d ago`;
}

/** The commands a runner offers, with how the last run of each went. */
export default function OperationsModal({ runner, onRun, onClose }) {
  const [apps, setApps] = useState(null);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    setError("");
    try {
      const { data } = await axios.get(`${API_BASE_URL}/api/runners/${runner.id}/apps`);
      setApps(data.apps || []);
    } catch (err) {
      setError(err.response?.data?.error || err.message);
    }
  }, [runner.id]);

  useEffect(() => {
    load();
  }, [load]);

  const operations = (apps || []).flatMap((app) =>
    (app.operations || []).map((operation) => ({ app, operation }))
  );

  return (
    <Modal isOpen onClose={onClose} title={`Operations on ${runner.name}`}>
      {error && <LoadError onRetry={load}>The operations could not be loaded: {error}</LoadError>}
      {!apps && !error && <LoadingSpinner size="sm" message="Loading operations…" />}
      {apps && operations.length === 0 && <p>This runner offers no operations.</p>}
      {operations.length > 0 && (
        <SettingRows>
          {operations.map(({ app, operation }) => {
            const last = operation.lastRun;
            const label = operation.label || operation.name;
            return (
              <SettingRow
                key={`${app.name}:${operation.name}`}
                title={label}
                badge={last ? (last.exitCode === 0 ? "Worked" : "Failed") : undefined}
                badgeTone={last?.exitCode === 0 ? "good" : "bad"}
                detail={[app.name, last && `Last run ${age(last.startedAt)}`]
                  .filter(Boolean)
                  .join(" · ")}
              >
                <Button
                  variant="outline"
                  size="sm"
                  aria-label={`Run ${label}`}
                  onClick={() => onRun(app.name, operation.name)}
                >
                  Run
                </Button>
              </SettingRow>
            );
          })}
        </SettingRows>
      )}
      <ModalActions cancelLabel="Close" />
    </Modal>
  );
}

OperationsModal.propTypes = {
  runner: PropTypes.object.isRequired,
  onRun: PropTypes.func.isRequired,
  onClose: PropTypes.func.isRequired,
};
