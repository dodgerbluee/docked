import React, { useCallback, useEffect, useState } from "react";
import PropTypes from "prop-types";
import axios from "axios";
import { API_BASE_URL } from "../../../constants/api";
import CopyField from "../../ui/CopyField";
import LoadError from "../../ui/LoadError";
import LoadingSpinner from "../../ui/LoadingSpinner";
import Modal from "../../ui/Modal";
import ModalActions from "../../ui/ModalActions";
import ToggleButton from "../../ui/ToggleButton";
import styles from "./EnrollmentModal.module.css";

const POLL_MS = 3000;
const WAYS = [
  { value: "linux", label: "Linux" },
  { value: "docker", label: "Docker" },
  { value: "compose", label: "Compose" },
];
const STEPS = {
  linux:
    "Run this on the machine you want to add. It installs dockhand, which then registers here.",
  docker: "Run this on a machine with Docker to start dockhand as a container.",
  compose: "Add this to a compose.yaml on that machine, then run docker compose up -d.",
};

/** Shows a one-time install command and waits for the new runner to report in. */
export default function EnrollmentModal({ onEnrolled, onClose }) {
  const [enrollment, setEnrollment] = useState(null);
  const [error, setError] = useState("");
  const [way, setWay] = useState("linux");

  const generate = useCallback(async () => {
    setError("");
    try {
      const { data } = await axios.post(`${API_BASE_URL}/api/runners/enrollment`);
      if (!data.success) throw new Error(data.error || "The server refused.");
      setEnrollment(data);
    } catch (err) {
      setError(err.response?.data?.error || err.message);
    }
  }, []);

  useEffect(() => {
    generate();
  }, [generate]);

  useEffect(() => {
    if (!enrollment) return undefined;
    let current = true;
    const timer = setInterval(async () => {
      try {
        const { data } = await axios.get(`${API_BASE_URL}/api/runners/enrollment-status`, {
          params: { token: enrollment.token },
        });
        // The modal may have closed (or the session changed) in the meantime.
        if (!current || !data.success || data.status !== "registered" || !data.runner) return;
        clearInterval(timer);
        onEnrolled(data.runner);
      } catch {
        // The next poll tries again.
      }
    }, POLL_MS);
    return () => {
      current = false;
      clearInterval(timer);
    };
  }, [enrollment, onEnrolled]);

  return (
    <Modal isOpen onClose={onClose} title="Add a source">
      {error && <LoadError onRetry={generate}>No install command could be made: {error}</LoadError>}
      {!enrollment && !error && <LoadingSpinner size="sm" message="Making an install command…" />}
      {enrollment && (
        <>
          <ToggleButton label="How to install" options={WAYS} value={way} onChange={setWay} />
          <p className={styles.step}>{STEPS[way]}</p>
          <CopyField label="Install command" value={enrollment.installCommands?.[way] || ""} />
          <p className={styles.waiting} role="status">
            Waiting for the runner to report in. The command works for 10 minutes.
          </p>
        </>
      )}
      <ModalActions cancelLabel="Close" />
    </Modal>
  );
}

EnrollmentModal.propTypes = {
  onEnrolled: PropTypes.func.isRequired,
  onClose: PropTypes.func.isRequired,
};
