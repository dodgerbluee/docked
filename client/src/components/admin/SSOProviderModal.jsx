import React, { useEffect, useRef, useState } from "react";
import PropTypes from "prop-types";
import { useFormValues } from "../../hooks/useFormValues";
import Button from "../ui/Button";
import FormModal from "../ui/FormModal";
import Input from "../ui/Input";
import Select from "../ui/Select";
import { SettingRow } from "../ui/Settings";
import StatusBadge from "../ui/StatusBadge";
import Switch from "../ui/Switch";
import CallbackAddress from "./CallbackAddress";
import styles from "./SSOProviderModal.module.css";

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

function StepHead({ number, title, children }) {
  return (
    <div className={styles.stepHead}>
      <span className={styles.number} aria-hidden="true">
        {number}
      </span>
      <div>
        <h3>{title}</h3>
        {children && <p>{children}</p>}
      </div>
    </div>
  );
}

StepHead.propTypes = {
  number: PropTypes.number.isRequired,
  title: PropTypes.string.isRequired,
  children: PropTypes.node,
};

/**
 * The client secret is sent to whatever address is entered here, so a changed
 * address needs the secret again; the server insists on it too.
 */
export default function SSOProviderModal({ provider, callback, onSave, onTest, onClose }) {
  const { values, setValue, bind, isDirty } = useFormValues({
    displayName: provider?.displayName || "",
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
  const [test, setTest] = useState(null); // { busy } | { works, reason }
  const issuer = values.issuerUrl.trim();
  const clientId = values.clientId.trim();
  const clientSecret = values.clientSecret.trim();
  const moved = Boolean(provider) && issuer !== provider.issuerUrl;
  // For a new provider only the server knows that accounts are connected under the
  // name it would get. The answer is about that name, whatever the button says by
  // then.
  const [earlier, setEarlier] = useState(null);
  const asks = provider
    ? moved && plainIssuer(issuer) !== plainIssuer(provider.issuerUrl || "")
    : Boolean(earlier);

  const unreadable = provider?.hasClientSecret === false;

  // As the server decides it: a session alone must not choose who vouches for
  // people at sign-in. A new name or turning it off needs nothing.
  const changesClient =
    !provider || moved || clientId !== provider.clientId || Boolean(clientSecret);
  const turnsOn = Boolean(provider) && values.enabled && !provider.enabled;
  const changesRole = Boolean(provider) && values.defaultRole !== provider.defaultRole;
  const needsOwnPassword = changesClient || turnsOn || changesRole;
  // Asked for next to what needs it.
  const underSwitches = needsOwnPassword && !changesClient;
  let purpose = "change the role of new accounts";
  if (!provider) purpose = "add a provider";
  else if (changesClient) purpose = "change where people sign in";
  else if (turnsOn) purpose = "turn a provider on";

  // A result belongs to the settings it was asked for; editing them retires both
  // a shown result and one still on its way.
  const tried = JSON.stringify([issuer, clientId, clientSecret]);
  const triedRef = useRef(tried);
  useEffect(() => {
    triedRef.current = tried;
    setTest(null);
  }, [tried]);

  const runTest = async () => {
    setTest({ busy: true });
    let result;
    try {
      result = await onTest({
        ...(provider && { id: provider.id }),
        issuerUrl: issuer,
        clientId,
        ...(clientSecret && { clientSecret }),
      });
    } catch (err) {
      result = { works: false, reason: err.message };
    }
    if (triedRef.current === tried) setTest(result);
  };

  const save = async () => {
    try {
      await onSave({
        ...(earlier && { name: earlier }),
        displayName: values.displayName.trim(),
        issuerUrl: issuer,
        clientId,
        ...(clientSecret && { clientSecret }),
        scopes: values.scopes.trim(),
        defaultRole: values.defaultRole,
        autoRegister: values.autoRegister,
        enabled: values.enabled,
        ...(asks && { sameProvider: values.move === "same" }),
        ...(needsOwnPassword && { currentPassword: values.currentPassword }),
      });
    } catch (err) {
      if (err.code === "SAME_PROVIDER") setEarlier(err.providerName);
      throw err;
    }
  };

  const ownPassword = needsOwnPassword && (
    <Input
      label="Your current password"
      type="password"
      autoComplete="current-password"
      required
      helperText={`Needed to ${purpose}`}
      {...bind("currentPassword")}
    />
  );

  return (
    <FormModal
      title={provider ? `Edit ${provider.displayName}` : "Add provider"}
      description="A sign-in service that speaks OpenID Connect."
      size="lg"
      isDirty={isDirty}
      onClose={onClose}
      onSubmit={save}
      submitLabel={provider ? "Save provider" : "Add provider"}
      extra={
        <div className={styles.test}>
          <Button variant="outline" disabled={!issuer || test?.busy} onClick={runTest}>
            Test
          </Button>
          <span role="status" className={test?.works === false ? styles.bad : undefined}>
            {!test && "Tries these settings without saving"}
            {test?.busy && "Testing…"}
            {test?.works ? <StatusBadge tone="good">It works</StatusBadge> : test?.reason}
          </span>
        </div>
      }
    >
      <div className={styles.steps}>
        <section className={`${styles.step} ${styles.filled}`}>
          <StepHead number={1} title="Set up at your provider">
            {provider
              ? "The app there needs this address"
              : "Create an app there with this address"}
          </StepHead>
          <CallbackAddress address={callback} />
          <Input label="Scopes" helperText="Separated by commas" {...bind("scopes")} />
        </section>
        <section className={styles.step}>
          <StepHead number={2} title="Bring back from your provider">
            It shows these once the app exists
          </StepHead>
          <Input
            label="Address"
            type="url"
            required
            placeholder="https://auth.example.com/application/o/docked/"
            helperText={
              provider
                ? "The issuer URL. A new one needs the client secret again."
                : "The issuer URL from your provider"
            }
            {...bind("issuerUrl")}
          />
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
            autoComplete="new-password"
            required={!provider || moved || unreadable}
            helperText={
              provider &&
              (unreadable
                ? "The saved one can’t be read any more. Enter it again."
                : "Saved. Leave blank to keep it.")
            }
            {...bind("clientSecret")}
          />
        </section>
      </div>
      <section className={`${styles.step} ${styles.last}`}>
        <StepHead number={3} title="Finish here" />
        <div className={styles.columns}>
          <Input
            label="Name on the button"
            required
            placeholder="Home login"
            {...bind("displayName")}
          />
          {!underSwitches && ownPassword}
        </div>
        <div className={`${styles.columns} ${styles.switches}`}>
          <div>
            <SettingRow
              title="Create accounts"
              detail="Anyone your provider lets in gets an account"
            >
              <Switch
                label="Create accounts"
                checked={values.autoRegister}
                onChange={(checked) => setValue("autoRegister", checked)}
              />
            </SettingRow>
            {values.autoRegister && (
              <Select label="Role of new accounts" options={ROLES} {...bind("defaultRole")} />
            )}
          </div>
          <div>
            <SettingRow title="On" detail="Show it on the sign-in page">
              <Switch
                label="On"
                checked={values.enabled}
                onChange={(checked) => setValue("enabled", checked)}
              />
            </SettingRow>
          </div>
        </div>
        {underSwitches && ownPassword}
      </section>
    </FormModal>
  );
}

SSOProviderModal.propTypes = {
  provider: PropTypes.object,
  /** Where the provider sends people back to. */
  callback: PropTypes.string.isRequired,
  onSave: PropTypes.func.isRequired,
  onTest: PropTypes.func.isRequired,
  onClose: PropTypes.func.isRequired,
};
