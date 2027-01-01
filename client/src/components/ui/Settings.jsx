import React, { useId } from "react";
import PropTypes from "prop-types";
import StatusBadge from "./StatusBadge";
import styles from "./Settings.module.css";

/** A titled group of settings, with at most one main action at the top right. */
export function SettingSection({ title, description, action, children }) {
  const titleId = useId();
  return (
    <section className={styles.section} aria-labelledby={titleId}>
      <div className={styles.sectionHeader}>
        <div className={styles.sectionText}>
          <h3 id={titleId} className={styles.sectionTitle}>
            {title}
          </h3>
          {description && <p className={styles.sectionDescription}>{description}</p>}
        </div>
        {action}
      </div>
      {children}
    </section>
  );
}

SettingSection.propTypes = {
  title: PropTypes.string.isRequired,
  description: PropTypes.node,
  action: PropTypes.node,
  children: PropTypes.node,
};

/** Rows in one card. */
export function SettingRows({ children }) {
  return <div className={styles.rows}>{children}</div>;
}

SettingRows.propTypes = { children: PropTypes.node };

/** What a setting is and its state on the left, the control on the right. */
export function SettingRow({ title, icon, badge, badgeTone, detail, children }) {
  return (
    <div className={styles.row}>
      {icon && <div className={styles.icon}>{icon}</div>}
      <div className={styles.rowText}>
        {title && (
          <div className={styles.rowTitle}>
            <span>{title}</span>
            {badge && <StatusBadge tone={badgeTone}>{badge}</StatusBadge>}
          </div>
        )}
        {detail && <div className={styles.rowDetail}>{detail}</div>}
      </div>
      {children && <div className={styles.control}>{children}</div>}
    </div>
  );
}

SettingRow.propTypes = {
  title: PropTypes.node,
  icon: PropTypes.node,
  badge: PropTypes.string,
  badgeTone: PropTypes.oneOf(["neutral", "good", "bad"]),
  detail: PropTypes.node,
  children: PropTypes.node,
};
