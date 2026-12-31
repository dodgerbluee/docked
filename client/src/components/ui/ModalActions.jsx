import React from "react";
import PropTypes from "prop-types";
import Button from "./Button";
import { useModal } from "../../contexts/ModalContext";
import styles from "./ModalActions.module.css";

/**
 * The bottom of every form modal: what went wrong, then Cancel and the main
 * action. A delete sits before Cancel and always leads to a confirmation.
 */
export default function ModalActions({
  error,
  submitLabel,
  busyLabel = "Saving…",
  submitDisabled = false,
  onSubmit,
  danger = false,
  cancelLabel = "Cancel",
  deleteLabel,
  onDelete,
  extra,
}) {
  const { requestClose, isBusy } = useModal();
  return (
    <div className={styles.footer}>
      {error && (
        <p className={styles.error} role="alert">
          {error}
        </p>
      )}
      <div className={styles.actions}>
        {onDelete && (
          <Button variant="ghost" className={styles.delete} onClick={onDelete} disabled={isBusy}>
            {deleteLabel}
          </Button>
        )}
        {extra}
        <Button variant="outline" onClick={requestClose} disabled={isBusy}>
          {cancelLabel}
        </Button>
        {submitLabel && (
          <Button
            type={onSubmit ? "button" : "submit"}
            variant={danger ? "danger" : "primary"}
            onClick={onSubmit}
            disabled={isBusy || submitDisabled}
          >
            {isBusy ? busyLabel : submitLabel}
          </Button>
        )}
      </div>
    </div>
  );
}

ModalActions.propTypes = {
  error: PropTypes.string,
  submitLabel: PropTypes.string,
  busyLabel: PropTypes.string,
  submitDisabled: PropTypes.bool,
  onSubmit: PropTypes.func,
  danger: PropTypes.bool,
  cancelLabel: PropTypes.string,
  deleteLabel: PropTypes.string,
  onDelete: PropTypes.func,
  /** Further buttons of a form with steps, such as Back. */
  extra: PropTypes.node,
};
