import React, { useState } from "react";
import { Copy } from "lucide-react";
import { API_BASE_URL } from "../../utils/api";
import { useSSOProviders } from "../../hooks/useSSOProviders";
import { toast } from "../../utils/toast";
import Button from "../ui/Button";
import ConfirmDialog from "../ui/ConfirmDialog";
import LoadError from "../ui/LoadError";
import LoadingSpinner from "../ui/LoadingSpinner";
import { SettingRow, SettingRows, SettingSection } from "../ui/Settings";
import Switch from "../ui/Switch";
import SSOProviderModal from "./SSOProviderModal";

const CALLBACK_PATH = "/api/auth/oauth/callback";

const stateOf = ({ enabled, hasClientSecret }) => {
  if (hasClientSecret === false) return { badge: "Error", badgeTone: "bad" };
  return enabled ? { badge: "On", badgeTone: "good" } : { badge: "Off", badgeTone: "neutral" };
};

const aboutProvider = ({ autoRegister, hasClientSecret }) => {
  if (hasClientSecret === false)
    return "Its client secret can’t be read any more. Press Edit and enter it again.";
  return autoRegister
    ? "New people get an account the first time they sign in"
    : "New people need an account first";
};

const aboutRemoval = ({ connectedCount: n = 0, strandedCount: stranded = 0, ...provider }) => {
  if (n === 0) return "Nobody is connected to it. To pause it, turn it off in Edit.";
  const text =
    n === 1
      ? "1 person is connected. Their connection is deleted, and they sign in with their password or another provider. Their account stays. To pause it, turn it off in Edit."
      : `${n} people are connected. Their connections are deleted, and they sign in with their password or another provider. Their accounts stay. To pause it, turn it off in Edit.`;
  if (stranded === 0) return text;
  const who = `${stranded} of them ${stranded === 1 ? "has" : "have"} no other way to sign in.`;
  const first =
    provider.passwordsWorkWithoutIt === false
      ? "Turn password sign-in on first, and set a password for anyone without one in Users."
      : "Set a password for them in Users first.";
  return (
    <>
      {text}
      <br />
      <br />
      <strong>
        {who} {first}
      </strong>
    </>
  );
};

/** Who can get in, and how. */
export default function SignInTab() {
  const sso = useSSOProviders();
  const [dialog, setDialog] = useState(null); // { kind, provider }
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(null);
  const close = () => setDialog(null);
  const callback = `${API_BASE_URL || window.location.origin}${CALLBACK_PATH}`;

  if (sso.loading) return <LoadingSpinner size="md" message="Loading sign-in settings…" />;

  const change = async (settings) => {
    setSaving(true);
    try {
      const result = await sso.updateSettings(settings);
      if (!result.success) throw new Error(result.error);
    } catch (err) {
      toast.error(err.message);
    } finally {
      setSaving(false);
    }
  };

  const test = async (provider) => {
    setTesting(provider.id);
    try {
      const { works, reason } = await sso.testConnection({ id: provider.id });
      if (works) toast.success(`${provider.displayName} works`);
      else if (works === null) toast.info(`${provider.displayName}: ${reason}`);
      else toast.error(`${provider.displayName}: ${reason}`);
    } catch (err) {
      toast.error(`${provider.displayName}: ${err.message}`);
    } finally {
      setTesting(null);
    }
  };

  const copyCallback = async () => {
    try {
      await navigator.clipboard.writeText(callback);
      toast.success("Callback address copied");
    } catch {
      // Browsers only offer the clipboard on https and localhost.
      toast.error("Could not copy. Select the address and copy it yourself.");
    }
  };

  const locked = saving || Boolean(sso.settingsError);

  return (
    <>
      <SettingSection title="Ways to sign in">
        {sso.settingsError && (
          <LoadError onRetry={sso.refreshProviders}>
            These settings could not be loaded, so they cannot be changed: {sso.settingsError}
          </LoadError>
        )}
        <SettingRows>
          <SettingRow
            title="Password"
            detail="Off, everyone uses single sign-on. Instance admins can always use a password, so a provider that is down locks nobody out."
          >
            <Switch
              label="Sign in with a password"
              checked={sso.settings.allowLocalLogin}
              disabled={locked}
              onChange={(allowLocalLogin) =>
                allowLocalLogin ? change({ allowLocalLogin }) : setDialog({ kind: "password" })
              }
            />
          </SettingRow>
          <SettingRow
            title="Open sign-up"
            detail="On, anyone who can open Docked can create an account. Off, only an admin adds people."
          >
            <Switch
              label="Open sign-up"
              checked={Boolean(sso.settings.allowRegistration)}
              disabled={locked}
              onChange={(allowRegistration) => change({ allowRegistration })}
            />
          </SettingRow>
        </SettingRows>
      </SettingSection>

      <SettingSection
        title="Single sign-on"
        action={
          <Button size="sm" onClick={() => setDialog({ kind: "edit" })}>
            Add provider
          </Button>
        }
      >
        {sso.error && (
          <LoadError onRetry={sso.refreshProviders}>
            The providers could not be loaded: {sso.error}
          </LoadError>
        )}
        <SettingRows>
          {sso.providers.length === 0 && !sso.error && (
            <SettingRow detail="Add an OpenID Connect provider, such as Authentik, Keycloak or Okta, so people can sign in with it." />
          )}
          {sso.providers.map((provider) => (
            <SettingRow
              key={provider.id}
              title={provider.displayName}
              {...stateOf(provider)}
              detail={
                <>
                  {provider.issuerUrl}
                  <br />
                  {aboutProvider(provider)}
                </>
              }
            >
              <Button
                variant="outline"
                size="sm"
                disabled={testing === provider.id}
                onClick={() => test(provider)}
              >
                {testing === provider.id ? "Testing…" : "Test"}
              </Button>
              <Button
                variant="outline"
                size="sm"
                onClick={() => setDialog({ kind: "edit", provider })}
              >
                Edit
              </Button>
              <Button
                variant="ghost"
                size="sm"
                onClick={() => setDialog({ kind: "remove", provider })}
              >
                Remove
              </Button>
            </SettingRow>
          ))}
          <SettingRow
            title="Callback address"
            detail={
              <>
                Enter it at your provider: <code>{callback}</code>
              </>
            }
          >
            <Button variant="outline" size="sm" icon={Copy} onClick={copyCallback}>
              Copy
            </Button>
          </SettingRow>
        </SettingRows>
      </SettingSection>

      {dialog?.kind === "edit" && (
        <SSOProviderModal
          provider={dialog.provider}
          callback={callback}
          onTest={sso.testConnection}
          onClose={close}
          onSave={async (input) => {
            if (dialog.provider) await sso.updateProvider(dialog.provider.id, input);
            else await sso.createProvider(input);
            toast.success("Provider saved.");
          }}
        />
      )}
      <ConfirmDialog
        isOpen={dialog?.kind === "password"}
        onClose={close}
        onConfirm={async () => {
          const result = await sso.updateSettings({ allowLocalLogin: false });
          if (!result.success) throw new Error(result.error);
        }}
        title="Turn off password sign-in?"
        message={
          sso.providers.some((provider) => provider.enabled)
            ? "Everyone except instance admins needs a connected single sign-on account to sign in. People who are signed in now stay signed in."
            : "No provider is on here, so unless one is set in the environment, only instance admins can still sign in. People who are signed in now stay signed in."
        }
        confirmText="Turn off"
        busyText="Turning off…"
      />
      <ConfirmDialog
        isOpen={dialog?.kind === "remove"}
        onClose={close}
        onConfirm={() => sso.deleteProvider(dialog.provider.id)}
        title={`Remove ${dialog?.provider?.displayName}?`}
        message={aboutRemoval(dialog?.provider || {})}
        confirmText="Remove provider"
        busyText="Removing…"
      />
    </>
  );
}
