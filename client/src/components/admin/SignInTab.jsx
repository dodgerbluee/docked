import React, { useState } from "react";
import { API_BASE_URL } from "../../utils/api";
import { useSSOProviders } from "../../hooks/useSSOProviders";
import { toast } from "../../utils/toast";
import Button from "../ui/Button";
import ConfirmDialog from "../ui/ConfirmDialog";
import CopyField from "../ui/CopyField";
import LoadError from "../ui/LoadError";
import LoadingSpinner from "../ui/LoadingSpinner";
import { SettingRow, SettingRows, SettingSection } from "../ui/Settings";
import Switch from "../ui/Switch";
import SSOProviderModal from "./SSOProviderModal";

const CALLBACK_PATH = "/api/auth/oauth/callback";

/** Who can get in, and how. */
export default function SignInTab() {
  const sso = useSSOProviders();
  const [dialog, setDialog] = useState(null); // { kind, provider }
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(null);
  const close = () => setDialog(null);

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
      const result = await sso.testConnection(provider.issuerUrl);
      if (!result.valid) throw new Error(result.error || "The provider did not answer.");
      toast.success(`${provider.displayName} answered.`);
    } catch (err) {
      toast.error(`${provider.displayName}: ${err.message}`);
    } finally {
      setTesting(null);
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
        description="OpenID Connect providers. While none is saved here, one set in the environment is used."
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
            <SettingRow title="No providers" detail="People sign in with a password." />
          )}
          {sso.providers.map((provider) => (
            <SettingRow
              key={provider.id}
              title={provider.displayName}
              badge={provider.enabled ? "On" : "Off"}
              badgeTone={provider.enabled ? "good" : "neutral"}
              detail={provider.issuerUrl}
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
                Allow this address at the provider.
                <CopyField
                  label="Callback address"
                  value={`${API_BASE_URL || window.location.origin}${CALLBACK_PATH}`}
                />
              </>
            }
          />
        </SettingRows>
      </SettingSection>

      {dialog?.kind === "edit" && (
        <SSOProviderModal
          provider={dialog.provider}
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
        message="Nobody can sign in with it any more. Accounts that have no password need one from an admin."
        confirmText="Remove provider"
        busyText="Removing…"
      />
    </>
  );
}
