import React from "react";
import PropTypes from "prop-types";
import FormModal from "../../ui/FormModal";
import Input from "../../ui/Input";
import { useFormValues } from "../../../hooks/useFormValues";

/** A connected identity can sign in, so adding one takes the password. */
export default function ConnectModal({ name, onConnect, onClose }) {
  const { values, bind, isDirty } = useFormValues({ password: "" });
  return (
    <FormModal
      title={`Connect ${name}`}
      description={`You go to ${name} to sign in and come back here.`}
      size="sm"
      isDirty={isDirty}
      onClose={onClose}
      onSubmit={() => onConnect(values.password)}
      submitLabel="Connect"
      busyLabel="Connecting…"
    >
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

ConnectModal.propTypes = {
  name: PropTypes.string.isRequired,
  onConnect: PropTypes.func.isRequired,
  onClose: PropTypes.func.isRequired,
};
