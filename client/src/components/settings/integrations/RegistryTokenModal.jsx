import React from "react";
import PropTypes from "prop-types";
import FormModal from "../../ui/FormModal";
import Input from "../../ui/Input";
import Select from "../../ui/Select";
import { useFormValues } from "../../../hooks/useFormValues";
import { getProviderLabel } from "../../../utils/providerHelpers";

/**
 * Add or replace a registry token. The server keeps one token per provider and
 * replaces it whole, so the field is required even when a token is saved.
 */
export default function RegistryTokenModal({ existing, available, onSave, onClose }) {
  const { values, bind, isDirty } = useFormValues({
    provider: existing?.provider || available[0],
    token: "",
  });
  const label = getProviderLabel(values.provider);

  return (
    <FormModal
      title={existing ? `Replace the ${label} token` : "Add registry token"}
      size="sm"
      isDirty={isDirty}
      onClose={onClose}
      onSubmit={() => onSave(values.provider, values.token.trim())}
      submitLabel={existing ? "Replace token" : "Add token"}
      submitDisabled={!values.token.trim()}
    >
      {!existing && (
        <Select
          label="Provider"
          options={available.map((value) => ({ value, label: getProviderLabel(value) }))}
          {...bind("provider")}
        />
      )}
      <Input
        label="Access token"
        type="password"
        autoComplete="off"
        required
        helperText={
          existing
            ? "The saved token is never shown. This one takes its place."
            : `A personal access token from your ${label} account that may read packages.`
        }
        {...bind("token")}
      />
    </FormModal>
  );
}

RegistryTokenModal.propTypes = {
  existing: PropTypes.object,
  available: PropTypes.arrayOf(PropTypes.string).isRequired,
  onSave: PropTypes.func.isRequired,
  onClose: PropTypes.func.isRequired,
};
