import React, { useState } from "react";
import { useRepositoryAccessTokens } from "../../../hooks/useRepositoryAccessTokens";
import { getProviderIcon, getProviderLabel } from "../../../utils/providerHelpers";
import { toast } from "../../../utils/toast";
import { SettingRow, SettingRows, SettingSection } from "../../ui/Settings";
import Button from "../../ui/Button";
import ConfirmDialog from "../../ui/ConfirmDialog";
import LoadError from "../../ui/LoadError";
import AssociateImagesModal from "./AssociateImagesModal";
import RegistryTokenModal from "./RegistryTokenModal";

const PROVIDERS = ["github", "gitlab"];

const orThrow = async (request) => {
  const result = await request;
  if (!result.success) throw new Error(result.error);
};

/** Tokens for private registries: one row per provider. */
export default function RegistryTokens() {
  const { tokens, loaded, error, fetchTokens, createOrUpdateToken, deleteToken } =
    useRepositoryAccessTokens();
  const [dialog, setDialog] = useState(null); // { kind, token }
  const close = () => setDialog(null);
  const missing = PROVIDERS.filter((provider) => !tokens.some((t) => t.provider === provider));
  const label = getProviderLabel(dialog?.token?.provider);

  return (
    <SettingSection
      title="Registry access"
      description="Lets Docked check private images on GitHub and GitLab for new versions."
      action={
        loaded &&
        missing.length > 0 && (
          <Button size="sm" onClick={() => setDialog({ kind: "token" })}>
            Add token
          </Button>
        )
      }
    >
      {error && <LoadError onRetry={fetchTokens}>Registry access: {error}</LoadError>}
      {loaded && (
        <SettingRows>
          {tokens.length === 0 && !error && (
            <SettingRow title="No tokens" detail="Public images need none." />
          )}
          {tokens.map((token) => {
            const Icon = getProviderIcon(token.provider);
            return (
              <SettingRow
                key={token.id}
                icon={<Icon size={24} />}
                title={getProviderLabel(token.provider)}
                badge="Token saved"
                badgeTone="good"
                detail="Used for the images you choose."
              >
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => setDialog({ kind: "images", token })}
                >
                  Choose images
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => setDialog({ kind: "token", token })}
                >
                  Replace
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => setDialog({ kind: "remove", token })}
                >
                  Remove
                </Button>
              </SettingRow>
            );
          })}
        </SettingRows>
      )}

      {dialog?.kind === "token" && (
        <RegistryTokenModal
          existing={dialog.token}
          available={missing}
          onClose={close}
          onSave={async (provider, token) => {
            await orThrow(createOrUpdateToken(provider, token));
            toast.success(`${getProviderLabel(provider)} token saved.`);
          }}
        />
      )}
      <AssociateImagesModal
        isOpen={dialog?.kind === "images"}
        onClose={close}
        token={dialog?.kind === "images" ? dialog.token : null}
      />
      <ConfirmDialog
        isOpen={dialog?.kind === "remove"}
        onClose={close}
        onConfirm={() => orThrow(deleteToken(dialog.token.id))}
        title={`Remove the ${label} token?`}
        message={`Private ${label} images can no longer be checked for new versions. Your containers are not touched.`}
        confirmText="Remove token"
        busyText="Removing…"
      />
    </SettingSection>
  );
}
