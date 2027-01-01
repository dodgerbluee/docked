import React from "react";
import PropTypes from "prop-types";
import FormModal from "../../ui/FormModal";
import Input from "../../ui/Input";
import { useFormValues } from "../../../hooks/useFormValues";

/** Takes the password, so a session alone cannot do it. */
export default function DisconnectModal({ name, onDisconnect, onClose }) {
  const { values, bind, isDirty } = useFormValues({ password: "" });
  return (
    <FormModal
      title={`Disconnect ${name}?`}
      description="You will sign in with your password or another provider."
      size="sm"
      isDirty={isDirty}
      onClose={onClose}
      onSubmit={() => onDisconnect(values.password)}
      submitLabel="Disconnect"
      busyLabel="Disconnecting…"
      danger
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

DisconnectModal.propTypes = {
  name: PropTypes.string.isRequired,
  onDisconnect: PropTypes.func.isRequired,
  onClose: PropTypes.func.isRequired,
};
