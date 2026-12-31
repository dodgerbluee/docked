import React, { useState } from "react";
import PropTypes from "prop-types";
import { uninstallRunner } from "../../../graphql/runnerOps";
import { graphqlClient } from "../../../graphql/client";
import { DELETE_RUNNER_MUTATION } from "../../../graphql/queries";
import Checkbox from "../../ui/Checkbox";
import ConfirmDialog from "../../ui/ConfirmDialog";

export default function RunnerDeleteDialog({ runner, onDeleted, onClose }) {
  const [uninstall, setUninstall] = useState(false);

  const remove = async () => {
    if (uninstall) {
      try {
        await uninstallRunner(runner.id);
      } catch (err) {
        throw new Error(err.response?.data?.error || err.message, { cause: err });
      }
    } else {
      const { data, error } = await graphqlClient
        .mutation(DELETE_RUNNER_MUTATION, { id: runner.id })
        .toPromise();
      if (error || !data?.deleteRunner?.success) {
        throw new Error(
          error?.message || data?.deleteRunner?.message || "The source could not be deleted."
        );
      }
    }
    onDeleted();
  };

  return (
    <ConfirmDialog
      isOpen
      onClose={onClose}
      onConfirm={remove}
      title={`Delete ${runner.name}?`}
      message="Docked forgets this source and stops watching it. Its containers keep running."
      confirmText={uninstall ? "Uninstall and delete" : "Delete source"}
      busyText={uninstall ? "Uninstalling…" : "Deleting…"}
    >
      <Checkbox
        label="Also uninstall dockhand there"
        helperText="Stops the runner and removes its files from that machine."
        checked={uninstall}
        onChange={setUninstall}
      />
    </ConfirmDialog>
  );
}

RunnerDeleteDialog.propTypes = {
  runner: PropTypes.object.isRequired,
  onDeleted: PropTypes.func.isRequired,
  onClose: PropTypes.func.isRequired,
};
