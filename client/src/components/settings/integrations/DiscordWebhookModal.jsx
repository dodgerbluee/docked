/**
 * Discord Webhook Modal
 * Popup form to add or edit Discord webhook configurations
 */

import React, { useState, useEffect } from "react";
import PropTypes from "prop-types";
import { graphqlClient } from "../../../graphql/client";
import { getSessionGeneration, isSessionStale } from "../../../utils/cacheRegistry";
import {
  CREATE_DISCORD_WEBHOOK_MUTATION,
  UPDATE_DISCORD_WEBHOOK_MUTATION,
  TEST_DISCORD_WEBHOOK_MUTATION,
  TEST_DISCORD_WEBHOOK_URL_MUTATION,
  DISCORD_WEBHOOK_INFO_QUERY,
} from "../../../graphql/queries";
import Modal from "../../ui/Modal";
import Input from "../../ui/Input";
import Button from "../../ui/Button";
import Checkbox from "../../ui/Checkbox";
import ModalActions from "../../ui/ModalActions";
import { toast } from "../../../utils/toast";

function DiscordWebhookModal({ isOpen, onClose, onSuccess, existingWebhook = null }) {
  const [formData, setFormData] = useState({
    webhookUrl: "",
    serverName: "",
    enabled: true,
  });
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [testingWebhook, setTestingWebhook] = useState(false);

  // The DiscordWebhook type has no "hasWebhook" flag: the row itself is the
  // evidence that a webhook is stored (its URL stays masked). Testing an
  // existing webhook is done by id.
  const hasStoredWebhook = Boolean(existingWebhook?.id);

  // Clear form and error when modal opens/closes
  useEffect(() => {
    if (isOpen) {
      if (existingWebhook) {
        // Edit mode - populate with existing data (but not webhook URL for security)
        setFormData({
          webhookUrl: "", // User needs to re-enter if they want to change it
          serverName: existingWebhook.serverName || "",
          enabled: existingWebhook.enabled !== undefined ? existingWebhook.enabled : true,
        });
      } else {
        // Create mode - clear form
        setFormData({
          webhookUrl: "",
          serverName: "",
          enabled: true,
        });
      }
      setError("");
    }
  }, [isOpen, existingWebhook]);

  const handleChange = (e) => {
    const { name, value, type, checked } = e.target;
    setFormData((prev) => ({
      ...prev,
      [name]: type === "checkbox" ? checked : value,
    }));
    // Clear error when user starts typing
    if (error) setError("");
  };

  const handleTestWebhook = async () => {
    setTestingWebhook(true);
    setError("");

    try {
      let webhookUrl = formData.webhookUrl.trim();

      // If editing and no URL provided, test the existing webhook by ID
      if (!webhookUrl && hasStoredWebhook) {
        const result = await graphqlClient
          .mutation(TEST_DISCORD_WEBHOOK_MUTATION, { id: existingWebhook.id })
          .toPromise();

        if (result.error || !result.data?.testDiscordWebhook?.success) {
          throw new Error(
            result.error?.message ||
              result.data?.testDiscordWebhook?.message ||
              "Webhook test failed"
          );
        }
      } else if (webhookUrl) {
        // Test with provided URL
        const result = await graphqlClient
          .mutation(TEST_DISCORD_WEBHOOK_URL_MUTATION, { webhookUrl })
          .toPromise();

        if (result.error || !result.data?.testDiscordWebhookUrl?.success) {
          throw new Error(
            result.error?.message ||
              result.data?.testDiscordWebhookUrl?.message ||
              "Webhook test failed"
          );
        }
      } else {
        setError("Enter a webhook address to test.");
        return;
      }
      toast.success("Test message sent. Look for it in Discord.");
    } catch (err) {
      setError(err.message || "Failed to test webhook");
    } finally {
      setTestingWebhook(false);
    }
  };

  const handleSubmit = async (e) => {
    e.preventDefault();
    setError("");
    setLoading(true);

    try {
      // The webhook-info lookup below is an await, and the create/update
      // mutation that follows runs on the CURRENT client (it re-reads the
      // token at call time). Capture the generation up front so a
      // logout/login in the middle cannot write this form into the new
      // account.
      const generation = getSessionGeneration();

      let webhookUrl = formData.webhookUrl.trim();
      // Preserve serverName if it's a non-empty string after trim, otherwise use null
      let serverName =
        formData.serverName && formData.serverName.trim() ? formData.serverName.trim() : null;

      // If webhook URL is provided and server name is missing, try to fetch webhook info
      if (webhookUrl && !serverName) {
        try {
          const infoResult = await graphqlClient
            .query(DISCORD_WEBHOOK_INFO_QUERY, { webhookUrl })
            .toPromise();
          const info = infoResult.data?.discordWebhookInfo;
          if (!infoResult.error && info) {
            // Use webhook name as server name if not provided
            if (!serverName && info.name) {
              serverName = info.name;
            }
            // Note: Discord doesn't provide channel/server names via webhook API
            // Users need to enter these manually
          }
        } catch (infoError) {
          // If fetching info fails, continue anyway - it's optional
          console.debug("Could not fetch webhook info:", infoError);
        }
      }

      // Session ended while the info lookup was in flight: the mutation
      // below would run with the new session's token.
      if (isSessionStale(generation)) return;

      if (existingWebhook) {
        // For editing, webhook URL is optional (preserve existing if not provided)
        // Update existing webhook
        // Only send webhookUrl if user provided a new one
        const updateData = {
          serverName: serverName,
          enabled: formData.enabled,
        };

        // Only include webhookUrl if user provided a new one
        if (webhookUrl) {
          updateData.webhookUrl = webhookUrl;
        }

        const result = await graphqlClient
          .mutation(UPDATE_DISCORD_WEBHOOK_MUTATION, { id: existingWebhook.id, input: updateData })
          .toPromise();

        if (isSessionStale(generation)) return; // dead session: don't call onSuccess/onClose

        if (!result.error && result.data?.updateDiscordWebhook) {
          // Clear form
          setFormData({
            webhookUrl: "",
            serverName: "",
            enabled: true,
          });
          // Call success callback
          if (onSuccess) {
            onSuccess();
          }
          // Close modal
          onClose();
        } else {
          setError(result.error?.message || "Failed to update webhook");
        }
      } else {
        // Create new webhook - webhook URL is required
        if (!webhookUrl) {
          setError("Webhook URL is required");
          setLoading(false);
          return;
        }

        const result = await graphqlClient
          .mutation(CREATE_DISCORD_WEBHOOK_MUTATION, {
            input: {
              webhookUrl: webhookUrl,
              serverName: serverName,
              enabled: formData.enabled,
            },
          })
          .toPromise();

        if (isSessionStale(generation)) return; // dead session: don't call onSuccess/onClose

        if (!result.error && result.data?.createDiscordWebhook) {
          // Clear form
          setFormData({
            webhookUrl: "",
            serverName: "",
            enabled: true,
          });
          // Call success callback
          if (onSuccess) {
            onSuccess();
          }
          // Close modal
          onClose();
        } else {
          setError(result.error?.message || "Failed to create webhook");
        }
      }
    } catch (err) {
      setError(err.message || "Failed to save webhook. Please try again.");
    } finally {
      setLoading(false);
    }
  };

  const isFormValid = () => {
    if (existingWebhook) {
      // For editing, webhook URL is optional
      return true;
    }
    // For creating, webhook URL is required
    return !!formData.webhookUrl.trim();
  };

  const isDirty =
    formData.webhookUrl !== "" ||
    formData.serverName !== (existingWebhook?.serverName || "") ||
    formData.enabled !== (existingWebhook?.enabled ?? true);

  return (
    <Modal
      isOpen={isOpen}
      onClose={onClose}
      title={existingWebhook ? "Edit Discord webhook" : "Add Discord webhook"}
      description="In Discord: Server Settings, Integrations, Webhooks, New Webhook, Copy Webhook URL."
      size="md"
      isDirty={isDirty}
      isBusy={loading}
    >
      <form onSubmit={handleSubmit}>
        <Input
          id="discordWebhookUrl"
          label="Webhook address"
          name="webhookUrl"
          type="password"
          autoComplete="off"
          value={formData.webhookUrl}
          onChange={handleChange}
          required={!existingWebhook}
          disabled={loading}
          helperText={hasStoredWebhook ? "Saved. Leave blank to keep it." : undefined}
        />
        <Input
          label="Name"
          name="serverName"
          value={formData.serverName}
          onChange={handleChange}
          disabled={loading}
          helperText="Shown only here. Left blank, the name from Discord is used."
        />
        <Checkbox
          name="enabled"
          label="Send notifications to this webhook"
          checked={formData.enabled}
          onChange={(_, event) => handleChange(event)}
          disabled={loading}
        />
        <Button
          variant="outline"
          size="sm"
          onClick={handleTestWebhook}
          disabled={loading || testingWebhook || (!formData.webhookUrl.trim() && !hasStoredWebhook)}
        >
          {testingWebhook ? "Testing…" : "Test"}
        </Button>
        <ModalActions
          error={error}
          submitLabel={existingWebhook ? "Save" : "Add webhook"}
          submitDisabled={!isFormValid()}
        />
      </form>
    </Modal>
  );
}

DiscordWebhookModal.propTypes = {
  isOpen: PropTypes.bool.isRequired,
  onClose: PropTypes.func.isRequired,
  onSuccess: PropTypes.func.isRequired,
  existingWebhook: PropTypes.object,
};

export default DiscordWebhookModal;
