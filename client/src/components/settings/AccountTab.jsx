import React, { useCallback, useEffect, useState } from "react";
import PropTypes from "prop-types";
import axios from "axios";
import { useLocation, useNavigate } from "react-router-dom";
import { API_BASE_URL } from "../../utils/api";
import { toast } from "../../utils/toast";
import { useAccountActions } from "../../hooks/useAccountActions";
import { SettingRow, SettingRows, SettingSection } from "../ui/Settings";
import Button from "../ui/Button";
import ConnectionsTable from "../ui/ConnectionsTable";
import LoadError from "../ui/LoadError";
import LoadingSpinner from "../ui/LoadingSpinner";
import ConnectModal from "./account/ConnectModal";
import DisconnectModal from "./account/DisconnectModal";
import ProfileModal from "./account/ProfileModal";
import PasswordModal from "./account/PasswordModal";
import ProfilePicture from "./account/ProfilePicture";

/** Who you are, how you sign in, and this device. */
export default function AccountTab({
  account,
  accountError,
  refreshAccount,
  avatar,
  onAvatarChange,
  onRecentAvatarsChange,
  onAvatarUploaded,
  onUsernameUpdate,
  onPasswordUpdateSuccess,
  onSignOut,
}) {
  const { pathname, search } = useLocation();
  const navigate = useNavigate();
  const [dialog, setDialog] = useState(null);
  const [providers, setProviders] = useState([]);
  const [providersFailed, setProvidersFailed] = useState(false);
  const [passwordSignIn, setPasswordSignIn] = useState(true);
  const [expiresAt, setExpiresAt] = useState(null);
  const [connecting, setConnecting] = useState(null);
  const [disconnecting, setDisconnecting] = useState(null);
  const actions = useAccountActions({
    refreshAccount,
    onUsernameUpdate,
    onPasswordUpdateSuccess,
    onSignOut,
  });

  const loadProviders = useCallback(
    () =>
      axios
        .get(`${API_BASE_URL}/api/auth/oauth/providers`)
        .then(({ data }) => {
          setProviders(data?.providers || []);
          setPasswordSignIn(data?.allowLocalLogin !== false);
          setProvidersFailed(false);
        })
        .catch(() => setProvidersFailed(true)),
    []
  );

  useEffect(() => {
    let current = true;
    loadProviders();
    axios
      .get(`${API_BASE_URL}/api/auth/verify`)
      .then(({ data }) => current && setExpiresAt(data?.expiresAt || null))
      .catch(() => {});
    return () => {
      current = false;
    };
  }, [loadProviders]);

  // The provider sends the browser back here with the outcome in the address.
  useEffect(() => {
    const params = new URLSearchParams(search);
    const failure = params.get("ssoError");
    if (failure) toast.error(failure);
    else if (params.get("sso") === "connected") toast.success("Single sign-on connected.");
    else return;
    navigate(pathname, { replace: true });
  }, [search, pathname, navigate]);

  if (accountError) {
    return (
      <LoadError onRetry={refreshAccount}>
        Your account could not be loaded: {accountError}
      </LoadError>
    );
  }
  if (!account) return <LoadingSpinner size="md" message="Loading your account…" />;

  const close = () => setDialog(null);
  const connections = account.ssoConnections || [];
  const others = providers.filter((p) => !connections.some((c) => c.provider === p.name));
  // With password sign-in off, only instance admins can use theirs.
  const canDisconnect = account.hasPassword && (passwordSignIn || account.instanceAdmin);

  return (
    <>
      <SettingSection title="Profile">
        <SettingRows>
          <SettingRow
            title={account.name || account.username}
            detail={[account.username, account.email || "No email address"].join(" · ")}
          >
            <Button variant="outline" size="sm" onClick={() => setDialog("profile")}>
              Edit profile
            </Button>
          </SettingRow>
          <ProfilePicture
            name={account.name || account.username}
            avatar={avatar}
            onAvatarChange={onAvatarChange}
            onRecentAvatarsChange={onRecentAvatarsChange}
            onAvatarUploaded={onAvatarUploaded}
          />
        </SettingRows>
      </SettingSection>

      <SettingSection title="Ways to sign in">
        <SettingRows>
          <SettingRow
            title="Password"
            badge={account.hasPassword ? "Set" : "Not set"}
            badgeTone={account.hasPassword ? "good" : "neutral"}
            detail={
              account.hasPassword
                ? "Changing it signs out your other devices."
                : "You sign in with single sign-on. An admin can set a password for you."
            }
          >
            {account.hasPassword && (
              <Button variant="outline" size="sm" onClick={() => setDialog("password")}>
                Change password
              </Button>
            )}
          </SettingRow>
        </SettingRows>
      </SettingSection>

      {(connections.length > 0 || others.length > 0 || providersFailed) && (
        <SettingSection
          title="Single sign-on"
          description="Sign in with these instead of your password."
        >
          {providersFailed && (
            <LoadError onRetry={loadProviders}>
              The providers you can connect could not be loaded.
            </LoadError>
          )}
          <SettingRows>
            {connections.length > 0 ? (
              <ConnectionsTable
                connections={connections}
                disabled={!canDisconnect}
                onDisconnect={setDisconnecting}
              />
            ) : (
              <SettingRow detail="You have not connected any yet." />
            )}
            {others.map((provider) => (
              <SettingRow
                key={provider.name}
                title={provider.displayName}
                detail={!account.hasPassword && "Ask an admin to set a password for you first."}
              >
                <Button
                  variant="outline"
                  size="sm"
                  disabled={!account.hasPassword}
                  aria-label={`Connect ${provider.displayName}`}
                  onClick={() => setConnecting(provider)}
                >
                  Connect
                </Button>
              </SettingRow>
            ))}
            {connections.length > 0 && !canDisconnect && (
              <SettingRow
                detail={
                  account.hasPassword
                    ? "Signing in with a password is turned off, so you can’t disconnect these."
                    : "You have no password, so you can’t disconnect these."
                }
              />
            )}
          </SettingRows>
        </SettingSection>
      )}

      <SettingSection title="This device">
        <SettingRows>
          <SettingRow
            title="Signed in"
            detail={
              expiresAt
                ? `Until ${new Date(expiresAt).toLocaleString([], { dateStyle: "medium", timeStyle: "short" })} if you do not use Docked. Every visit extends it, up to 7 days after you signed in.`
                : "On this browser."
            }
          >
            <Button variant="outline" size="sm" onClick={onSignOut}>
              Sign out
            </Button>
          </SettingRow>
        </SettingRows>
      </SettingSection>

      {dialog === "profile" && (
        <ProfileModal
          account={account}
          onClose={close}
          onSave={async (input) => {
            await actions.updateProfile(input);
            toast.success("Profile saved.");
          }}
        />
      )}
      {dialog === "password" && (
        <PasswordModal
          onClose={close}
          onSave={async (current, next) => {
            await actions.updatePassword(current, next);
            toast.success("Password changed.");
          }}
        />
      )}
      {connecting && (
        <ConnectModal
          name={connecting.displayName}
          onClose={() => setConnecting(null)}
          onConnect={(password) => actions.connectSSO(connecting.name, password)}
        />
      )}
      {disconnecting && (
        <DisconnectModal
          name={disconnecting.displayName}
          onClose={() => setDisconnecting(null)}
          onDisconnect={async (password) => {
            await actions.disconnectSSO(disconnecting.provider, password);
            toast.success(`${disconnecting.displayName} disconnected.`);
          }}
        />
      )}
    </>
  );
}

AccountTab.propTypes = {
  account: PropTypes.object,
  accountError: PropTypes.string,
  refreshAccount: PropTypes.func.isRequired,
  avatar: PropTypes.string,
  onAvatarChange: PropTypes.func.isRequired,
  onRecentAvatarsChange: PropTypes.func,
  onAvatarUploaded: PropTypes.func,
  onUsernameUpdate: PropTypes.func.isRequired,
  onPasswordUpdateSuccess: PropTypes.func.isRequired,
  onSignOut: PropTypes.func.isRequired,
};
