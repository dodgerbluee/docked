import React from "react";
import PropTypes from "prop-types";
import FormModal from "../../ui/FormModal";
import Input from "../../ui/Input";
import { useFormValues } from "../../../hooks/useFormValues";
import { validateUsername } from "../../../utils/validation";

/** Name, username and email. The last two are ways in, so they need the password. */
export default function ProfileModal({ account, onSave, onClose }) {
  const { values, bind, isDirty } = useFormValues({
    name: account.name || "",
    username: account.username,
    email: account.email || "",
    currentPassword: "",
  });
  const username = values.username.trim();
  const needsPassword =
    account.hasPassword &&
    (username !== account.username || values.email.trim() !== (account.email || ""));

  const save = async () => {
    const problem = username !== account.username && validateUsername(username);
    if (problem) throw new Error(problem);
    await onSave({
      name: values.name.trim(),
      username,
      email: values.email.trim(),
      ...(needsPassword && { currentPassword: values.currentPassword }),
    });
  };

  return (
    <FormModal title="Edit profile" size="sm" isDirty={isDirty} onClose={onClose} onSubmit={save}>
      <Input label="Name" autoComplete="name" {...bind("name")} />
      <Input label="Username" autoComplete="username" required {...bind("username")} />
      <Input label="Email" type="email" autoComplete="email" {...bind("email")} />
      {needsPassword && (
        <Input
          label="Current password"
          type="password"
          autoComplete="current-password"
          required
          helperText="Needed to change your username or email."
          {...bind("currentPassword")}
        />
      )}
    </FormModal>
  );
}

ProfileModal.propTypes = {
  account: PropTypes.object.isRequired,
  onSave: PropTypes.func.isRequired,
  onClose: PropTypes.func.isRequired,
};
