import React from "react";
import { GITHUB_REPO } from "../../constants/api";
import { useServerSettings } from "../../hooks/useServerSettings";
import { useUpdateCheck } from "../../hooks/useUpdateCheck";
import { toast } from "../../utils/toast";
import LoadError from "../ui/LoadError";
import { SettingRow, SettingRows, SettingSection } from "../ui/Settings";
import Switch from "../ui/Switch";
import ToggleButton from "../ui/ToggleButton";

const LEVELS = [
  { value: "info", label: "Info" },
  { value: "debug", label: "Debug" },
];

function updateState({ released, latest, hasUpdate, error }) {
  if (!released)
    return { detail: "This is not a released version, so there is nothing to compare." };
  if (error)
    return { badge: "Not checked", detail: "GitHub could not be asked for the newest version." };
  if (!latest) return { detail: "Checking for a newer version…" };
  if (hasUpdate)
    return { badge: "Update available", badgeTone: "bad", detail: `${latest} is out.` };
  return { badge: "Up to date", badgeTone: "good" };
}

/** Settings of the server that are rarely touched. Each saves when pressed. */
export default function AdvancedTab() {
  const server = useServerSettings();
  const update = useUpdateCheck();
  const { badge, badgeTone, detail } = updateState(update);

  const save = (request) => request.catch((err) => toast.error(err.message));

  return (
    <SettingSection title="Advanced">
      {server.error && (
        <LoadError onRetry={server.load}>
          Some settings could not be loaded, so they cannot be changed: {server.error}
        </LoadError>
      )}
      <SettingRows>
        <SettingRow
          title={`Docked ${update.version || ""}`}
          badge={badge}
          badgeTone={badgeTone}
          detail={detail}
        >
          {update.hasUpdate && (
            <a
              href={`${GITHUB_REPO}/releases/tag/${update.latest}`}
              target="_blank"
              rel="noopener noreferrer"
            >
              See what is new
            </a>
          )}
        </SettingRow>
        <SettingRow
          title="Log level"
          detail="Debug also writes how schedules and versions are worked out."
        >
          {server.logLevel && (
            <ToggleButton
              label="Log level"
              options={LEVELS}
              value={server.logLevel}
              onChange={(level) => save(server.saveLogLevel(level))}
            />
          )}
        </SettingRow>
        <SettingRow
          title="Debug endpoints"
          detail="Opens /api/debug to instance admins: server health, database queries and caches. Keep it off unless you are looking for a fault."
        >
          <Switch
            label="Debug endpoints"
            checked={Boolean(server.debugEndpoints)}
            disabled={server.debugEndpoints === null}
            onChange={(enabled) => save(server.saveDebugEndpoints(enabled))}
          />
        </SettingRow>
      </SettingRows>
    </SettingSection>
  );
}
