import React, { useState } from "react";
import PropTypes from "prop-types";
import Modal from "./Modal";
import ModalActions from "./ModalActions";
import styles from "./FormModal.module.css";

/**
 * A form in a modal. `onSubmit` returns a promise: the form waits for it with
 * its controls disabled, closes when it resolves, and stays open with the
 * message above the actions when it rejects.
 */
export default function FormModal({
  title,
  description,
  size = "md",
  isDirty,
  onClose,
  onSubmit,
  submitLabel = "Save",
  busyLabel,
  submitDisabled,
  danger,
  deleteLabel,
  onDelete,
  extra,
  children,
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const handleSubmit = async (event) => {
    event.preventDefault();
    if (busy) return;
    setError("");
    setBusy(true);
    try {
      await onSubmit();
    } catch (err) {
      setError(err?.message || "This could not be saved. Try again.");
      setBusy(false);
      return;
    }
    onClose();
  };

  return (
    <Modal
      isOpen
      onClose={onClose}
      title={title}
      description={description}
      size={size}
      isDirty={isDirty}
      isBusy={busy}
    >
      <form onSubmit={handleSubmit}>
        <fieldset className={styles.fields} disabled={busy}>
          {children}
        </fieldset>
        <ModalActions
          error={error}
          submitLabel={submitLabel}
          busyLabel={busyLabel}
          submitDisabled={submitDisabled}
          danger={danger}
          deleteLabel={deleteLabel}
          onDelete={onDelete}
          extra={extra}
        />
      </form>
    </Modal>
  );
}

FormModal.propTypes = {
  title: PropTypes.string.isRequired,
  description: PropTypes.node,
  size: PropTypes.oneOf(["sm", "md", "lg", "xl"]),
  isDirty: PropTypes.bool,
  onClose: PropTypes.func.isRequired,
  onSubmit: PropTypes.func.isRequired,
  submitLabel: PropTypes.string,
  busyLabel: PropTypes.string,
  submitDisabled: PropTypes.bool,
  danger: PropTypes.bool,
  deleteLabel: PropTypes.string,
  onDelete: PropTypes.func,
  /** Goes before Cancel in the action row, such as a Test button. */
  extra: PropTypes.node,
  children: PropTypes.node,
};
