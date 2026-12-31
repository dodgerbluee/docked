import React, { useEffect, useState } from "react";
import PropTypes from "prop-types";
import Modal from "./Modal";
import ModalActions from "./ModalActions";
import styles from "./ConfirmDialog.module.css";

/**
 * ConfirmDialog Component
 * Reusable confirmation dialog to replace window.confirm
 *
 * If `onConfirm` returns a promise, the dialog waits for it and only closes
 * when it settles successfully. Closing first discarded the dialog along with
 * whatever the user was about to destroy, so a rejected delete looked like it
 * had happened.
 */
const ConfirmDialog = React.memo(function ConfirmDialog({
  isOpen,
  onClose,
  onConfirm,
  title,
  message,
  confirmText = "Confirm",
  cancelText = "Cancel",
  variant = "danger", // "danger" | "primary"
  busyText = "Working…",
  confirmDisabled = false,
  closeOnConfirm = true,
  children,
  ...props
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  // A reopened dialog must not still be showing the previous attempt's failure.
  useEffect(() => {
    if (isOpen) {
      setBusy(false);
      setError("");
    }
  }, [isOpen]);

  const handleConfirm = async () => {
    setError("");
    setBusy(true);
    let failed = false;
    try {
      const result = onConfirm();
      if (result && typeof result.then === "function") await result;
    } catch (err) {
      failed = true;
      setError(err?.message || "The action could not be completed");
    } finally {
      setBusy(false);
    }
    // Synchronous callers resolve immediately and close exactly as before.
    if (!failed && closeOnConfirm) onClose();
  };

  return (
    <Modal
      isOpen={isOpen}
      onClose={onClose}
      title={title}
      isBusy={busy}
      size="sm"
      zIndex={4000}
      {...props}
    >
      <p className={styles.message}>{message}</p>
      {children}
      <ModalActions
        error={error}
        submitLabel={confirmText}
        busyLabel={busyText}
        cancelLabel={cancelText}
        submitDisabled={confirmDisabled}
        onSubmit={handleConfirm}
        danger={variant === "danger"}
      />
    </Modal>
  );
});

ConfirmDialog.propTypes = {
  isOpen: PropTypes.bool.isRequired,
  onClose: PropTypes.func.isRequired,
  onConfirm: PropTypes.func.isRequired,
  title: PropTypes.string.isRequired,
  message: PropTypes.node.isRequired,
  confirmText: PropTypes.string,
  cancelText: PropTypes.string,
  variant: PropTypes.oneOf(["primary", "danger"]),
  busyText: PropTypes.string,
  confirmDisabled: PropTypes.bool,
  closeOnConfirm: PropTypes.bool,
  children: PropTypes.node,
};

export default ConfirmDialog;
