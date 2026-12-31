import React from "react";
import PropTypes from "prop-types";
import FormModal from "../../ui/FormModal";
import Input from "../../ui/Input";
import { useFormValues } from "../../../hooks/useFormValues";

/** Everything the account holds goes, so the username has to be typed. */
export default function DeleteAccountModal({ username, onDelete, onClose }) {
  const { values, bind } = useFormValues({ username: "", password: "" });
  return (
    <FormModal
      title={`Delete ${username}?`}
      description="Your sources, repos, tokens, webhooks and history are deleted for good. The containers themselves keep running."
      size="sm"
      onClose={onClose}
      onSubmit={() => onDelete(values.password)}
      submitLabel="Delete account"
      busyLabel="Deleting…"
      submitDisabled={values.username !== username}
      danger
    >
      <Input label={`Type ${username} to confirm`} autoComplete="off" {...bind("username")} />
      <Input
        label="Current password"
        type="password"
        autoComplete="current-password"
        required
        {...bind("password")}
      />
    </FormModal>
  );
}

DeleteAccountModal.propTypes = {
  username: PropTypes.string.isRequired,
  onDelete: PropTypes.func.isRequired,
  onClose: PropTypes.func.isRequired,
};
