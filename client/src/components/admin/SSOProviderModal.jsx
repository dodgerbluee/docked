import React, { useEffect, useRef, useState } from "react";
import PropTypes from "prop-types";
import { useFormValues } from "../../hooks/useFormValues";
import Button from "../ui/Button";
import Checkbox from "../ui/Checkbox";
import FormModal from "../ui/FormModal";
import Input from "../ui/Input";
import Select from "../ui/Select";
import styles from "./SSOProviderModal.module.css";

const TYPES = [
  { value: "authentik", label: "Authentik" },
  { value: "generic_oidc", label: "Other OpenID Connect provider" },
];
// The names the provider table stores.
const ROLES = [
  { value: "Member", label: "Member" },
  { value: "Administrator", label: "Administrator" },
];

const MOVES = [
  { value: "", label: "Choose…" },
  { value: "same", label: "Same provider, new address" },
  { value: "different", label: "Different provider" },
];
const MOVE_NOTES = {
  "": "Accounts are connected to the provider that was here before.",
  same: "Connected accounts keep working. Only choose this if the people and their IDs are the same.",
  different:
    "Connected accounts are not carried over. Their owners sign in with a password and connect again; anyone without a password needs one from an admin first.",
};

// As the server compares them: neither spelling is another provider.
const plainIssuer = (address) =>
  address
    .trim()
    .replace(/\/+$/, "")
    .replace(/\/\.well-known\/openid-configuration$/, "")
    .replace(/\/+$/, "");

/**
 * The client secret is sent to whatever address is entered here, so a changed
 * address needs the secret again; the server insists on it too.
 */
export default function SSOProviderModal({ provider, onSave, onTest, onClose }) {
  const { values, setValue, bind, isDirty } = useFormValues({
    name: provider?.name || "",
    displayName: provider?.displayName || "",
    providerType: provider?.providerType || "authentik",
    issuerUrl: provider?.issuerUrl || "",
    clientId: provider?.clientId || "",
    clientSecret: "",
    scopes: provider?.scopes || "openid,profile,email",
    defaultRole: provider?.defaultRole === "Administrator" ? "Administrator" : "Member",
    autoRegister: provider?.autoRegister ?? false,
    enabled: provider?.enabled ?? true,
    move: "",
    currentPassword: "",
  });
  const [test, setTest] = useState(null); // { busy } | { ok } | { error }
  const issuer = values.issuerUrl.trim();
  const moved = Boolean(provider) && issuer !== provider.issuerUrl;
  // For a new provider only the server knows that accounts are connected to an
  // earlier one with its short name.
  const [earlier, setEarlier] = useState(false);
  const asks = provider
    ? moved && plainIssuer(issuer) !== plainIssuer(provider.issuerUrl || "")
    : earlier;

  // As the server decides it: a session alone must not choose who vouches for
  // people at sign-in. A new name or turning it off needs nothing.
  const needsOwnPassword =
    !provider ||
    moved ||
    values.providerType !== provider.providerType ||
    values.clientId.trim() !== provider.clientId ||
    Boolean(values.clientSecret.trim()) ||
    values.defaultRole !== provider.defaultRole ||
    (values.enabled && !provider.enabled);

  // A result belongs to the address it was asked for; editing the field
  // retires both a shown result and one still on its way.
  const issuerRef = useRef(issuer);
  useEffect(() => {
    issuerRef.current = issuer;
    setTest(null);
  }, [issuer]);

  const runTest = async () => {
    setTest({ busy: true });
    let result;
    try {
      const { valid, error } = await onTest(issuer);
      result = valid ? { ok: true } : { error: error || "The provider did not answer." };
    } catch (err) {
      result = { error: err.message };
    }
    if (issuerRef.current === issuer) setTest(result);
  };

  const save = async () => {
    try {
      await onSave({
        ...(!provider && { name: values.name.trim() }),
        displayName: values.displayName.trim(),
        providerType: values.providerType,
        issuerUrl: issuer,
        clientId: values.clientId.trim(),
        ...(values.clientSecret.trim() && { clientSecret: values.clientSecret.trim() }),
        scopes: values.scopes.trim(),
        defaultRole: values.defaultRole,
        autoRegister: values.autoRegister,
        enabled: values.enabled,
        ...(asks && { sameProvider: values.move === "same" }),
        ...(needsOwnPassword && { currentPassword: values.currentPassword }),
      });
    } catch (err) {
      if (err.code === "SAME_PROVIDER") setEarlier(true);
      throw err;
    }
  };

  return (
    <FormModal
      title={provider ? `Edit ${provider.displayName}` : "Add provider"}
      isDirty={isDirty}
      onClose={onClose}
      onSubmit={save}
      submitLabel={provider ? "Save" : "Add provider"}
    >
      <Input
        label="Name"
        required
        helperText="Shown on the sign-in button."
        {...bind("displayName")}
      />
      {!provider && (
        <Input
          label="Short name"
          required
          pattern="[a-z0-9][a-z0-9_\-]*"
          helperText="Lower-case letters, numbers, - and _. It cannot change later."
          {...bind("name")}
        />
      )}
      <Select label="Type" options={TYPES} {...bind("providerType")} />
      <Input
        label="Issuer address"
        type="url"
        required
        placeholder="https://auth.example.com/application/o/docked/"
        {...bind("issuerUrl")}
      />
      <div className={styles.test}>
        <Button variant="outline" size="sm" disabled={!issuer || test?.busy} onClick={runTest}>
          {test?.busy ? "Testing…" : "Test"}
        </Button>
        <span role="status" className={test?.error ? styles.bad : styles.good}>
          {test?.ok && "The provider answered."}
          {test?.error}
        </span>
      </div>
      {asks && (
        <Select
          label={provider ? "What is at the new address?" : "What is this provider?"}
          required
          options={MOVES}
          helperText={MOVE_NOTES[values.move]}
          {...bind("move")}
        />
      )}
      <Input label="Client ID" required autoComplete="off" {...bind("clientId")} />
      <Input
        label="Client secret"
        type="password"
        autoComplete="off"
        required={!provider || moved}
        helperText={
          provider &&
          (moved
            ? "Enter the secret again to use a new address."
            : "Saved. Leave blank to keep it.")
        }
        {...bind("clientSecret")}
      />
      <Input label="Scopes" helperText="Separated by commas." {...bind("scopes")} />
      <Checkbox
        label="Create accounts for new people"
        helperText="Anyone the provider lets in gets an account here. Off, only people who connected their account can use it."
        checked={values.autoRegister}
        onChange={(checked) => setValue("autoRegister", checked)}
      />
      {values.autoRegister && (
        <Select label="Role of new accounts" options={ROLES} {...bind("defaultRole")} />
      )}
      <Checkbox
        label="Show on the sign-in page"
        checked={values.enabled}
        onChange={(checked) => setValue("enabled", checked)}
      />
      {needsOwnPassword && (
        <Input
          label="Your current password"
          type="password"
          autoComplete="current-password"
          required
          helperText="Your own, to confirm that this change comes from you."
          {...bind("currentPassword")}
        />
      )}
    </FormModal>
  );
}

SSOProviderModal.propTypes = {
  provider: PropTypes.object,
  onSave: PropTypes.func.isRequired,
  onTest: PropTypes.func.isRequired,
  onClose: PropTypes.func.isRequired,
};
