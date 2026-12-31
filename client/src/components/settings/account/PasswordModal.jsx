import React from "react";
import PropTypes from "prop-types";
import FormModal from "../../ui/FormModal";
import Input from "../../ui/Input";
import { useFormValues } from "../../../hooks/useFormValues";
import { PASSWORD_HINT, validatePassword } from "../../../utils/validation";

export default function PasswordModal({ onSave, onClose }) {
  const { values, bind, isDirty } = useFormValues({ current: "", next: "", confirm: "" });

  const save = async () => {
    const problem = validatePassword(values.next);
    if (problem) throw new Error(problem);
    if (values.next !== values.confirm) throw new Error("The new passwords do not match.");
    await onSave(values.current, values.next);
  };

  return (
    <FormModal
      title="Change password"
      description="Your other devices are signed out."
      size="sm"
      isDirty={isDirty}
      onClose={onClose}
      onSubmit={save}
      submitLabel="Change password"
    >
      <Input
        label="Current password"
        type="password"
        autoComplete="current-password"
        required
        {...bind("current")}
      />
      <Input
        label="New password"
        type="password"
        autoComplete="new-password"
        required
        helperText={PASSWORD_HINT}
        {...bind("next")}
      />
      <Input
        label="Confirm new password"
        type="password"
        autoComplete="new-password"
        required
        {...bind("confirm")}
      />
    </FormModal>
  );
}

PasswordModal.propTypes = { onSave: PropTypes.func.isRequired, onClose: PropTypes.func.isRequired };
