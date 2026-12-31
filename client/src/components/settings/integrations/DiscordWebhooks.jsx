import React, { useState } from "react";
import { graphqlClient } from "../../../graphql/client";
import { TEST_DISCORD_WEBHOOK_MUTATION } from "../../../graphql/queries";
import { useDiscordSettings } from "../../../hooks/useDiscordSettings";
import { toast } from "../../../utils/toast";
import DiscordIcon from "../../icons/DiscordIcon";
import { SettingRow, SettingRows, SettingSection } from "../../ui/Settings";
import Button from "../../ui/Button";
import ConfirmDialog from "../../ui/ConfirmDialog";
import LoadError from "../../ui/LoadError";
import DiscordWebhookModal from "./DiscordWebhookModal";

const MAX_WEBHOOKS = 3;
const nameOf = (webhook) => webhook?.serverName || "Discord webhook";

/** Where new-version notifications go: one row per webhook. */
export default function DiscordWebhooks() {
  const { discordWebhooks, loaded, discordError, fetchDiscordWebhooks, deleteDiscordWebhook } =
    useDiscordSettings();
  const [dialog, setDialog] = useState(null); // { kind, webhook }
  const [testing, setTesting] = useState(null);
  const close = () => setDialog(null);
  const full = discordWebhooks.length >= MAX_WEBHOOKS;

  const test = async (webhook) => {
    setTesting(webhook.id);
    const { data, error } = await graphqlClient
      .mutation(TEST_DISCORD_WEBHOOK_MUTATION, { id: webhook.id })
      .toPromise();
    setTesting(null);
    if (error || !data?.testDiscordWebhook?.success) {
      toast.error(
        error?.message || data?.testDiscordWebhook?.message || "Discord did not take the message."
      );
    } else {
      toast.success("Test message sent. Look for it in Discord.");
    }
  };

  return (
    <SettingSection
      title="Discord"
      description={`Sends a message when a new version is out.${full ? ` ${MAX_WEBHOOKS} webhooks is the most you can have.` : ""}`}
      action={
        loaded &&
        !full && (
          <Button size="sm" onClick={() => setDialog({ kind: "edit" })}>
            Add webhook
          </Button>
        )
      }
    >
      {discordError && (
        <LoadError onRetry={fetchDiscordWebhooks}>
          The webhooks could not be loaded: {discordError}
        </LoadError>
      )}
      {loaded && (
        <SettingRows>
          {discordWebhooks.length === 0 && !discordError && (
            <SettingRow title="No webhooks" detail="Nothing is sent to Discord." />
          )}
          {discordWebhooks.map((webhook) => (
            <SettingRow
              key={webhook.id}
              icon={<DiscordIcon size={24} />}
              title={nameOf(webhook)}
              badge={webhook.enabled ? "On" : "Off"}
              badgeTone={webhook.enabled ? "good" : "neutral"}
              detail={webhook.channelName ? `Channel: ${webhook.channelName}` : "Address saved."}
            >
              <Button
                variant="outline"
                size="sm"
                disabled={testing === webhook.id}
                onClick={() => test(webhook)}
              >
                {testing === webhook.id ? "Testing…" : "Test"}
              </Button>
              <Button
                variant="outline"
                size="sm"
                onClick={() => setDialog({ kind: "edit", webhook })}
              >
                Edit
              </Button>
              <Button
                variant="ghost"
                size="sm"
                onClick={() => setDialog({ kind: "remove", webhook })}
              >
                Remove
              </Button>
            </SettingRow>
          ))}
        </SettingRows>
      )}

      <DiscordWebhookModal
        isOpen={dialog?.kind === "edit"}
        onClose={close}
        onSuccess={() => {
          toast.success("Webhook saved.");
          fetchDiscordWebhooks();
        }}
        existingWebhook={dialog?.webhook}
      />
      <ConfirmDialog
        isOpen={dialog?.kind === "remove"}
        onClose={close}
        onConfirm={() => deleteDiscordWebhook(dialog.webhook.id)}
        title={`Remove ${nameOf(dialog?.webhook)}?`}
        message="Docked stops sending messages there. The webhook itself stays in Discord."
        confirmText="Remove webhook"
        busyText="Removing…"
      />
    </SettingSection>
  );
}
