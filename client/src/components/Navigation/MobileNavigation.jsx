import React, { memo } from "react";
import { MonitorSmartphone, BarChart3, Home, Layers, Cpu } from "lucide-react";
import PropTypes from "prop-types";
import { Link } from "react-router-dom";
import { containerShape } from "../../utils/propTypes";
import { TAB_NAMES } from "../../constants/apiConstants";
import { PAGE_PATHS } from "../../constants/routes";
import styles from "./MobileNavigation.module.css";

/**
 * MobileNavigation component
 * Bottom navigation bar for mobile devices
 */
const MobileNavigation = ({
  activeTab,
  onTabChange,
  containersWithUpdates = [],
  trackedAppsBehind = 0,
  appsWithUpdates = 0,
}) => {
  return (
    <nav className={styles.mobileNav} aria-label="Main navigation">
      <Link
        to={PAGE_PATHS[TAB_NAMES.SUMMARY]}
        className={`${styles.navItem} ${activeTab === TAB_NAMES.SUMMARY ? styles.active : ""}`}
        onClick={() => onTabChange(TAB_NAMES.SUMMARY)}
        aria-current={activeTab === TAB_NAMES.SUMMARY ? "page" : undefined}
      >
        <Home size={20} aria-hidden="true" />
        <span className={styles.navLabel}>Summary</span>
      </Link>

      <Link
        to={PAGE_PATHS[TAB_NAMES.CONTAINERS]}
        className={`${styles.navItem} ${activeTab === TAB_NAMES.CONTAINERS ? styles.active : ""}`}
        onClick={() => onTabChange(TAB_NAMES.CONTAINERS)}
        aria-current={activeTab === TAB_NAMES.CONTAINERS ? "page" : undefined}
      >
        <Layers size={20} aria-hidden="true" />
        <span className={styles.navLabel}>Containers</span>
        {containersWithUpdates.length > 0 && (
          <span className={styles.navBadge}>
            {containersWithUpdates.length}
            <span className="sr-only"> updates</span>
          </span>
        )}
      </Link>

      <Link
        to={PAGE_PATHS[TAB_NAMES.APPS]}
        className={`${styles.navItem} ${activeTab === TAB_NAMES.APPS ? styles.active : ""}`}
        onClick={() => onTabChange(TAB_NAMES.APPS)}
        aria-current={activeTab === TAB_NAMES.APPS ? "page" : undefined}
      >
        <Cpu size={20} aria-hidden="true" />
        <span className={styles.navLabel}>Apps</span>
        {appsWithUpdates > 0 && (
          <span className={styles.navBadge}>
            {appsWithUpdates}
            <span className="sr-only"> updates</span>
          </span>
        )}
      </Link>

      <Link
        to={PAGE_PATHS[TAB_NAMES.TRACKED_APPS]}
        className={`${styles.navItem} ${activeTab === TAB_NAMES.TRACKED_APPS ? styles.active : ""}`}
        onClick={() => onTabChange(TAB_NAMES.TRACKED_APPS)}
        aria-current={activeTab === TAB_NAMES.TRACKED_APPS ? "page" : undefined}
      >
        <MonitorSmartphone size={20} aria-hidden="true" />
        <span className={styles.navLabel}>Repos</span>
        {trackedAppsBehind > 0 && (
          <span className={styles.navBadge}>
            {trackedAppsBehind}
            <span className="sr-only"> behind</span>
          </span>
        )}
      </Link>

      <Link
        to={PAGE_PATHS[TAB_NAMES.ANALYTICS]}
        className={`${styles.navItem} ${activeTab === TAB_NAMES.ANALYTICS ? styles.active : ""}`}
        onClick={() => onTabChange(TAB_NAMES.ANALYTICS)}
        aria-current={activeTab === TAB_NAMES.ANALYTICS ? "page" : undefined}
      >
        <BarChart3 size={20} aria-hidden="true" />
        <span className={styles.navLabel}>Analytics</span>
      </Link>
    </nav>
  );
};

MobileNavigation.propTypes = {
  activeTab: PropTypes.oneOf([
    TAB_NAMES.SUMMARY,
    TAB_NAMES.CONTAINERS,
    TAB_NAMES.APPS,
    TAB_NAMES.TRACKED_APPS,
    TAB_NAMES.ANALYTICS,
    TAB_NAMES.SETTINGS,
    TAB_NAMES.ADMIN,
  ]).isRequired,
  onTabChange: PropTypes.func.isRequired,
  containersWithUpdates: PropTypes.arrayOf(containerShape),
  trackedAppsBehind: PropTypes.number,
  appsWithUpdates: PropTypes.number,
};

export default memo(MobileNavigation);
