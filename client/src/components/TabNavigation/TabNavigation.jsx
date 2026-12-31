import React, { memo } from "react";
import { LayoutDashboard, MonitorSmartphone, BarChart3, Layers, Cpu } from "lucide-react";
import PropTypes from "prop-types";
import { Link } from "react-router-dom";
import { containerShape } from "../../utils/propTypes";
import { TAB_NAMES } from "../../constants/apiConstants";
import { PAGE_PATHS } from "../../constants/routes";
import "./TabNavigation.css";

/**
 * TabNavigation component
 * Displays main navigation tabs for the application
 */
const TabNavigation = ({
  activeTab,
  onTabChange,
  containersWithUpdates = [],
  trackedAppsBehind = 0,
  appsWithUpdates = 0,
}) => {
  return (
    <nav className="tabs-container" aria-label="Main navigation">
      <div className="tabs">
        <Link
          to={PAGE_PATHS[TAB_NAMES.SUMMARY]}
          className={`tab ${activeTab === TAB_NAMES.SUMMARY ? "active" : ""}`}
          onClick={() => onTabChange(TAB_NAMES.SUMMARY)}
          aria-current={activeTab === TAB_NAMES.SUMMARY ? "page" : undefined}
        >
          <LayoutDashboard size={18} />
          Summary
        </Link>
        <Link
          to={PAGE_PATHS[TAB_NAMES.CONTAINERS]}
          className={`tab ${activeTab === TAB_NAMES.CONTAINERS ? "active" : ""}`}
          onClick={() => onTabChange(TAB_NAMES.CONTAINERS)}
          aria-current={activeTab === TAB_NAMES.CONTAINERS ? "page" : undefined}
        >
          <Layers size={18} />
          Containers
          {containersWithUpdates.length > 0 && (
            <span className="tab-badge">
              {containersWithUpdates.length}
              <span className="sr-only"> updates</span>
            </span>
          )}
        </Link>
        <Link
          to={PAGE_PATHS[TAB_NAMES.APPS]}
          className={`tab ${activeTab === TAB_NAMES.APPS ? "active" : ""}`}
          onClick={() => onTabChange(TAB_NAMES.APPS)}
          aria-current={activeTab === TAB_NAMES.APPS ? "page" : undefined}
        >
          <Cpu size={18} />
          Apps
          {appsWithUpdates > 0 && (
            <span className="tab-badge">
              {appsWithUpdates}
              <span className="sr-only"> updates</span>
            </span>
          )}
        </Link>
        <Link
          to={PAGE_PATHS[TAB_NAMES.TRACKED_APPS]}
          className={`tab ${activeTab === TAB_NAMES.TRACKED_APPS ? "active" : ""}`}
          onClick={() => onTabChange(TAB_NAMES.TRACKED_APPS)}
          aria-current={activeTab === TAB_NAMES.TRACKED_APPS ? "page" : undefined}
        >
          <MonitorSmartphone size={18} />
          Repos
          {trackedAppsBehind > 0 && (
            <span className="tab-badge">
              {trackedAppsBehind}
              <span className="sr-only"> behind</span>
            </span>
          )}
        </Link>
        <Link
          to={PAGE_PATHS[TAB_NAMES.ANALYTICS]}
          className={`tab ${activeTab === TAB_NAMES.ANALYTICS ? "active" : ""}`}
          onClick={() => onTabChange(TAB_NAMES.ANALYTICS)}
          aria-current={activeTab === TAB_NAMES.ANALYTICS ? "page" : undefined}
        >
          <BarChart3 size={18} />
          Analytics
        </Link>
      </div>
    </nav>
  );
};

TabNavigation.propTypes = {
  activeTab: PropTypes.string.isRequired,
  onTabChange: PropTypes.func.isRequired,
  containersWithUpdates: PropTypes.arrayOf(containerShape),
  trackedAppsBehind: PropTypes.number,
  appsWithUpdates: PropTypes.number,
};

export default memo(TabNavigation);
