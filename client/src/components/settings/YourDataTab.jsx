import React, { useState } from "react";
import PropTypes from "prop-types";
import { useExport } from "../../hooks/useExport";
import { useDeveloperMode } from "../../hooks/useDeveloperMode";
import { useAccountActions } from "../../hooks/useAccountActions";
import { toast } from "../../utils/toast";
import { SettingRow, SettingRows, SettingSection } from "../ui/Settings";
import Alert from "../ui/Alert";
import Button from "../ui/Button";
import LoadError from "../ui/LoadError";
import Switch from "../ui/Switch";
import DataTab from "./DataTab";
import DeleteAccountModal from "./account/DeleteAccountModal";
import ImportSettingsModal from "./ImportSettingsModal";

/** What Docked keeps for this account: take it out, look at it, delete it. */
export default function YourDataTab({ account, refreshAccount, onSignOut }) {
  const [deleting, setDeleting] = useState(false);
  const [importing, setImporting] = useState(false);
  const { exporting, exportError, handleExport } = useExport();
  const developer = useDeveloperMode();
  const { deleteAccount } = useAccountActions({ refreshAccount, onSignOut });

  const toggleDeveloperMode = async (enabled) => {
    try {
      await developer.save(enabled);
    } catch (err) {
      toast.error(err.message);
    }
  };

  return (
    <>
      <SettingSection title="Your data">
        {exportError && <Alert variant="error">{exportError}</Alert>}
        <SettingRows>
          <SettingRow
            title="Settings export"
            detail="A JSON file with your webhooks, repos and preferences. Tokens and webhook addresses are left out."
          >
            <Button
              variant="outline"
              size="sm"
              disabled={exporting}
              onClick={() => handleExport("/api/user/export-config", "docked-config-export")}
            >
              {exporting ? "Exporting…" : "Export settings"}
            </Button>
          </SettingRow>
          <SettingRow
            title="Settings import"
            detail="Adds the repos, batch schedule and preferences from an export to your account."
          >
            <Button variant="outline" size="sm" onClick={() => setImporting(true)}>
              Import settings
            </Button>
          </SettingRow>
          {account?.hasPassword && (
            <SettingRow
              title="Delete your account"
              detail="Removes you and everything you added to Docked."
            >
              <Button variant="danger" size="sm" onClick={() => setDeleting(true)}>
                Delete account
              </Button>
            </SettingRow>
          )}
        </SettingRows>
      </SettingSection>

      <SettingSection title="Developer mode">
        {developer.error && (
          <LoadError onRetry={developer.load}>
            Your preferences could not be loaded: {developer.error}
          </LoadError>
        )}
        <SettingRows>
          <SettingRow
            title="Show raw data and test controls"
            detail="Shows the stored source data below, and lets you upgrade containers that are already current."
          >
            <Switch
              label="Show raw data and test controls"
              checked={Boolean(developer.enabled)}
              disabled={developer.enabled === null || Boolean(developer.error)}
              onChange={toggleDeveloperMode}
            />
          </SettingRow>
        </SettingRows>
      </SettingSection>

      {developer.enabled && <DataTab />}

      {importing && <ImportSettingsModal onClose={() => setImporting(false)} />}

      {deleting && (
        <DeleteAccountModal
          username={account.username}
          onDelete={deleteAccount}
          onClose={() => setDeleting(false)}
        />
      )}
    </>
  );
}

YourDataTab.propTypes = {
  account: PropTypes.object,
  refreshAccount: PropTypes.func.isRequired,
  onSignOut: PropTypes.func.isRequired,
};
