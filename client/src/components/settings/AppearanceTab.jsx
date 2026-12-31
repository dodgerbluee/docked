import React from "react";
import PropTypes from "prop-types";
import { Monitor, Moon, Sun } from "lucide-react";
import { COLOR_SCHEMES } from "../../constants/settings";
import { SettingRow, SettingRows, SettingSection } from "../ui/Settings";
import ToggleButton from "../ui/ToggleButton";

const THEMES = [
  { value: COLOR_SCHEMES.LIGHT, label: "Light", icon: Sun },
  { value: COLOR_SCHEMES.DARK, label: "Dark", icon: Moon },
  { value: COLOR_SCHEMES.SYSTEM, label: "System", icon: Monitor },
];

export default function AppearanceTab({ colorScheme, onColorSchemeChange }) {
  return (
    <SettingSection title="Appearance">
      <SettingRows>
        <SettingRow title="Theme" detail="System follows this device. Kept on this device only.">
          <ToggleButton
            label="Theme"
            options={THEMES}
            value={colorScheme}
            onChange={onColorSchemeChange}
          />
        </SettingRow>
      </SettingRows>
    </SettingSection>
  );
}

AppearanceTab.propTypes = {
  colorScheme: PropTypes.string.isRequired,
  onColorSchemeChange: PropTypes.func.isRequired,
};
