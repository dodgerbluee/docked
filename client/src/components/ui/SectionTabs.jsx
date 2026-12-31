import React, { useEffect, useRef } from "react";
import PropTypes from "prop-types";
import { Link } from "react-router-dom";
import styles from "./SectionTabs.module.css";

/** Tabs of a section. Each is a link, so a tab can be reloaded and shared. */
export default function SectionTabs({ label, tabs, active }) {
  const activeRef = useRef(null);

  // On a phone the row scrolls sideways; keep the open tab in view.
  useEffect(() => {
    const tab = activeRef.current;
    const row = tab?.parentElement;
    if (row) row.scrollLeft = tab.offsetLeft - (row.clientWidth - tab.offsetWidth) / 2;
  }, [active]);

  return (
    <nav className={styles.tabs} aria-label={label}>
      {tabs.map((tab) => (
        <Link
          key={tab.id}
          ref={tab.id === active ? activeRef : undefined}
          to={tab.path}
          className={`${styles.tab} ${tab.id === active ? styles.active : ""}`}
          aria-current={tab.id === active ? "page" : undefined}
        >
          {tab.label}
        </Link>
      ))}
    </nav>
  );
}

SectionTabs.propTypes = {
  label: PropTypes.string.isRequired,
  tabs: PropTypes.arrayOf(
    PropTypes.shape({
      id: PropTypes.string.isRequired,
      label: PropTypes.string.isRequired,
      path: PropTypes.string.isRequired,
    })
  ).isRequired,
  active: PropTypes.string.isRequired,
};
