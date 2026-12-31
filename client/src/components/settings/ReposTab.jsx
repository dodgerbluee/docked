import React, { useState } from "react";
import PropTypes from "prop-types";
import { toast } from "../../utils/toast";
import { SettingRow, SettingRows, SettingSection } from "../ui/Settings";
import Button from "../ui/Button";
import ConfirmDialog from "../ui/ConfirmDialog";

export default function ReposTab({ onClearVersions }) {
  const [confirming, setConfirming] = useState(false);
  return (
    <SettingSection title="Repos">
      <SettingRows>
        <SettingRow
          title="Latest versions"
          detail="Forget what the last scans found, so the next scan reads every repo again."
        >
          <Button variant="danger" size="sm" onClick={() => setConfirming(true)}>
            Clear versions
          </Button>
        </SettingRow>
      </SettingRows>
      <ConfirmDialog
        isOpen={confirming}
        onClose={() => setConfirming(false)}
        onConfirm={async () => {
          await onClearVersions();
          toast.success("Latest versions cleared.");
        }}
        title="Clear the latest versions?"
        message="Every repo shows no latest version until the next scan. The repos you follow stay."
        confirmText="Clear versions"
        busyText="Clearing…"
      />
    </SettingSection>
  );
}

ReposTab.propTypes = { onClearVersions: PropTypes.func.isRequired };
