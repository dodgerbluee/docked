import React from "react";
import PropTypes from "prop-types";
import { settingsPath } from "../constants/routes";
import { SETTINGS_TABS, SETTINGS_TAB_LABELS } from "../constants/settings";
import BatchSchedules from "../components/batch/BatchSchedules";
import HistoryTab from "../components/batch/HistoryTab";
import AccountTab from "../components/settings/AccountTab";
import AppearanceTab from "../components/settings/AppearanceTab";
import DiscordWebhooks from "../components/settings/integrations/DiscordWebhooks";
import RegistryTokens from "../components/settings/integrations/RegistryTokens";
import ReposTab from "../components/settings/ReposTab";
import SourcesTab from "../components/settings/SourcesTab";
import YourDataTab from "../components/settings/YourDataTab";
import SectionPage from "./SectionPage";

const TABS = Object.values(SETTINGS_TABS).map((id) => ({
  id,
  label: SETTINGS_TAB_LABELS[id],
  path: settingsPath(id),
}));

function SettingsPage(props) {
  const renderTab = (tab) => {
    switch (tab) {
      case SETTINGS_TABS.SOURCES:
        return (
          <SourcesTab
            containers={props.containers}
            sourceInstancesProp={props.sourceInstances}
            onClearSourceData={props.onClearSourceData}
          />
        );
      case SETTINGS_TABS.REPOS:
        return <ReposTab onClearVersions={props.onClearTrackedAppData} />;
      case SETTINGS_TABS.BATCH:
        return (
          <>
            <BatchSchedules onSaved={props.onBatchConfigUpdate} />
            <HistoryTab
              onTriggerBatch={props.onTriggerBatch}
              onTriggerTrackedAppsBatch={props.onTriggerTrackedAppsBatch}
            />
          </>
        );
      case SETTINGS_TABS.INTEGRATIONS:
        return (
          <>
            <RegistryTokens />
            <DiscordWebhooks />
          </>
        );
      case SETTINGS_TABS.APPEARANCE:
        return (
          <AppearanceTab
            colorScheme={props.colorScheme}
            onColorSchemeChange={props.onColorSchemeChange}
          />
        );
      case SETTINGS_TABS.ACCOUNT:
        return (
          <AccountTab
            account={props.account}
            accountError={props.accountError}
            refreshAccount={props.refreshAccount}
            avatar={props.avatar}
            onAvatarChange={props.onAvatarChange}
            onRecentAvatarsChange={props.onRecentAvatarsChange}
            onAvatarUploaded={props.onAvatarUploaded}
            onUsernameUpdate={props.onUsernameUpdate}
            onPasswordUpdateSuccess={props.onPasswordUpdateSuccess}
            onSignOut={props.onLogout}
          />
        );
      default:
        return (
          <YourDataTab
            account={props.account}
            refreshAccount={props.refreshAccount}
            onSignOut={props.onLogout}
          />
        );
    }
  };

  return (
    <SectionPage title="Settings" tabs={TABS}>
      {renderTab}
    </SectionPage>
  );
}

SettingsPage.propTypes = {
  account: PropTypes.object,
  accountError: PropTypes.string,
  refreshAccount: PropTypes.func.isRequired,
  avatar: PropTypes.string,
  containers: PropTypes.array.isRequired,
  sourceInstances: PropTypes.array.isRequired,
  colorScheme: PropTypes.string.isRequired,
  onColorSchemeChange: PropTypes.func.isRequired,
  onUsernameUpdate: PropTypes.func.isRequired,
  onPasswordUpdateSuccess: PropTypes.func.isRequired,
  onLogout: PropTypes.func.isRequired,
  onAvatarChange: PropTypes.func.isRequired,
  onRecentAvatarsChange: PropTypes.func,
  onAvatarUploaded: PropTypes.func,
  onBatchConfigUpdate: PropTypes.func,
  onTriggerBatch: PropTypes.func,
  onTriggerTrackedAppsBatch: PropTypes.func,
  onClearSourceData: PropTypes.func.isRequired,
  onClearTrackedAppData: PropTypes.func.isRequired,
};

export default SettingsPage;
