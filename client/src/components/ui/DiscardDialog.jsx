import React from "react";
import PropTypes from "prop-types";
import ConfirmDialog from "./ConfirmDialog";

/** The one question every form asks before it drops what was typed. */
export default function DiscardDialog({ isOpen, onKeepEditing, onDiscard }) {
  return (
    <ConfirmDialog
      isOpen={isOpen}
      onClose={onKeepEditing}
      onConfirm={onDiscard}
      title="Discard changes?"
      message="What you changed here has not been saved."
      confirmText="Discard changes"
      cancelText="Keep editing"
      closeOnConfirm={false}
    />
  );
}

DiscardDialog.propTypes = {
  isOpen: PropTypes.bool.isRequired,
  onKeepEditing: PropTypes.func.isRequired,
  onDiscard: PropTypes.func.isRequired,
};
