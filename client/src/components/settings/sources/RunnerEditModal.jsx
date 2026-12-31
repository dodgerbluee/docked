import React from "react";
import PropTypes from "prop-types";
import { useFormValues } from "../../../hooks/useFormValues";
import Checkbox from "../../ui/Checkbox";
import FormModal from "../../ui/FormModal";
import Input from "../../ui/Input";

/** The key goes wherever the address points, so a new address needs it again. */
export default function RunnerEditModal({ runner, onSave, onClose }) {
  const { values, setValue, bind, isDirty } = useFormValues({
    name: runner.name,
    url: runner.url,
    apiKey: "",
    enabled: Boolean(runner.enabled),
  });
  const moved = values.url.trim() !== runner.url;

  const save = async () => {
    const result = await onSave({
      name: values.name.trim(),
      url: values.url.trim(),
      enabled: values.enabled,
      ...(values.apiKey.trim() && { apiKey: values.apiKey.trim() }),
    });
    if (!result.success) throw new Error(result.error);
  };

  return (
    <FormModal title={`Edit ${runner.name}`} isDirty={isDirty} onClose={onClose} onSubmit={save}>
      <Input label="Name" required {...bind("name")} />
      <Input
        label="Address"
        type="url"
        required
        placeholder="http://my-server:7777"
        {...bind("url")}
      />
      <Input
        label="API key"
        type="password"
        autoComplete="off"
        required={moved}
        helperText={
          moved ? "Enter the key again to use a new address." : "Saved. Leave blank to keep it."
        }
        {...bind("apiKey")}
      />
      <Checkbox
        label="Use this source"
        helperText="Off, Docked neither reads it nor upgrades its containers."
        checked={values.enabled}
        onChange={(checked) => setValue("enabled", checked)}
      />
    </FormModal>
  );
}

RunnerEditModal.propTypes = {
  runner: PropTypes.object.isRequired,
  onSave: PropTypes.func.isRequired,
  onClose: PropTypes.func.isRequired,
};
